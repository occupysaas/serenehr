<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { fieldLabel } from '../people/fields'
import type { Choice } from '../ui/search'
import { useTabs } from '../ui/tabs'

// Adds or changes a role: who has it, and what it gives access to. Each tab is for
// other employees, such as those below the person.
type Role = Schemas['Role']
type Scope = Schemas['Grant']['scope']
const props = defineProps<{ role?: Role; fields: Schemas['RoleField'][]; permissions: Schemas['Permission'][]; fileCategories: Schemas['RoleFileCategory'][] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const scopes: Scope[] = ['self', 'reports', 'below', 'department', 'everyone']
const name = ref('')
const permissions = ref<Record<string, boolean>>({})
const members = ref<Schemas['RoleMember'][]>([])
const levels = ref<Record<string, Record<string, string>>>({})
const before = ref('')
// Groups that were opened for one role are closed again for the next.
const opened = ref(0)
const error = ref('')
const busy = ref(false)
const failed = ref(false)
const tab = ref<string>('self')
useTabs(() => scopes.map((key) => ({ key, label: t(`scope.${key}`) })), tab)
const state = () => JSON.stringify([name.value, permissions.value, members.value.map((m) => m.id), levels.value])
const dirty = computed(() => state() !== before.value)
const custom = computed(() => !props.role || props.role.kind === 'custom')
watch(open, (shown) => {
  if (!shown) return
  opened.value++
  name.value = props.role?.name ?? ''
  permissions.value = Object.fromEntries(props.permissions.map((p) => [p, !!props.role?.permissions.includes(p)]))
  members.value = [...(props.role?.members ?? [])]
  const fileKeys = props.fileCategories.map((c) => `fileCategory:${c.id}`)
  levels.value = Object.fromEntries(scopes.map((scope) => {
    const given = Object.fromEntries((props.role?.access ?? []).filter((g) => g.scope === scope).map((g) => [g.field, g.level]))
    return [scope, Object.fromEntries(['*', ...props.fields.map((f) => f.name), ...fileKeys].map((f) => [f, given[f] ?? '']))]
  }))
  // The first tab that says something.
  tab.value = scopes.find((s) => props.role?.access.some((g) => g.scope === s)) ?? 'self'
  error.value = ''
  failed.value = false
  before.value = state()
  void findUsers()
}, { immediate: true })

const users = ref<Schemas['RoleMember'][]>([])
async function findUsers() {
  const reply = await api.GET('/api/v1/meta/users', { params: { query: { status: 'enabled' } } }).catch(() => undefined)
  users.value = Object.values(reply?.data ?? {}).map((u) => ({ id: String(u.id), name: `${u.firstName} ${u.lastName}`.trim(), email: u.email ?? '' }))
}
const choices = computed<Choice[]>(() => users.value.filter((u) => !members.value.some((m) => m.id === u.id)).map((u) => ({ value: u.id, label: `${u.name} (${u.email})` })))
const adding = ref('')
function add(option: Choice) {
  const user = users.value.find((u) => u.id === option.value)
  if (user) members.value.push(user)
  queueMicrotask(() => (adding.value = ''))
}

const groups = computed(() => [...new Set(props.fields.map((f) => f.group))].map((key) => {
  const list = props.fields.filter((f) => f.group === key)
  const customTitle = list.find((f) => f.groupLabel)?.groupLabel
  return { key, title: customTitle ?? t(['jobInfo', 'compensation', 'employmentStatus', 'workWeek'].includes(key) ? `table.${key}` : `group.${key}`), fields: list }
}))
// People can only ask to change their own record.
const options = (editable = true, askable = false) => [{ value: '', label: t('level.none') }, { value: 'view', label: t('level.view') }, ...(askable ? [{ value: 'ask', label: t('level.ask') }] : []), ...(editable ? [{ value: 'edit', label: t('level.edit') }] : [])]
// What all fields of a group have, or - if they differ.
const ofGroup = (scope: string, fields: Schemas['RoleField'][]) => {
  const all = new Set(fields.filter((f) => f.editable).map((f) => levels.value[scope]![f.name]))
  return all.size === 1 ? [...all][0]! : '-'
}
function setGroup(scope: string, fields: Schemas['RoleField'][], level: string) {
  for (const f of fields) levels.value[scope]![f.name] = (level === 'edit' && !f.editable) || (level === 'ask' && !f.askable) ? 'view' : level
}

async function save() {
  if (busy.value) return
  error.value = name.value.trim() ? '' : t('wrong.required')
  if (error.value) return focusError(`#${form}`)
  busy.value = true
  failed.value = false
  const body: Schemas['RoleChange'] = {
    name: name.value.trim(),
    permissions: props.permissions.filter((p) => permissions.value[p]),
    members: members.value.map((m) => m.id),
    access: scopes.flatMap((scope) => Object.entries(levels.value[scope]!).filter(([, level]) => level).map(([field, level]) => ({ scope, field, level: level as 'view' }))),
  }
  const reply = await (props.role
    ? api.PUT('/api/serenehr/1/roles/{id}', { params: { path: { id: props.role.id } }, body })
    : api.POST('/api/serenehr/1/roles', { body })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else if (reply?.error?.error.fields?.name) {
    error.value = t('roles.taken')
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="role ? role.name : t('roles.add')" :dirty="dirty" large>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow class="max-w-3xl">
        <FormField :label="t('roles.name')" :error="error"><TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
        <FormField v-if="custom" :label="t('roles.addMember')"><SearchInput v-model="adding" :options="choices" @choose="add" /></FormField>
      </FormRow>
      <p v-if="!custom" class="mb-4 text-muted">{{ t(`roles.${role!.kind}`) }}</p>
      <ul v-else-if="members.length" class="mb-4 flex flex-wrap gap-2" :aria-label="t('roles.members')">
        <li v-for="m in members" :key="m.id" class="flex min-w-0 items-center rounded bg-tag ps-3">
          <span class="min-w-0 wrap-anywhere"><bdi>{{ m.name }}</bdi></span>
          <IconButton icon="close" :label="t('roles.removeMember', { name: m.name })" @click="members = members.filter((x) => x.id !== m.id)" />
        </li>
      </ul>
      <CheckBox v-for="p in props.permissions" :key="p" v-model="permissions[p]!" :label="t(`permission.${p}`)" />
      <h3 class="mt-6 mb-2 text-lg font-bold">{{ t('roles.access') }}</h3>
      <TabList :label="t('roles.access')" />
      <TabPanel v-for="scope in scopes" :key="scope" :tab="scope" class="pt-4">
        <p class="mb-4 max-w-prose text-muted">{{ t(`scope.${scope}Text`) }}</p>
        <FormRow class="max-w-3xl">
          <FormField :label="t('roles.everything')" :hint="t('roles.everythingHint')"><SelectInput v-model="levels[scope]!['*']" :options="options()" /></FormField>
        </FormRow>
        <details v-for="g in groups" :key="`${g.key}-${opened}`" class="border-t border-hair py-2">
          <summary class="min-h-8 cursor-pointer py-1 font-bold">{{ g.title }}</summary>
          <FormRow class="pt-3">
            <FormField :label="t('roles.wholeGroup')">
              <SelectInput :model-value="ofGroup(scope, g.fields)" :options="[...(ofGroup(scope, g.fields) === '-' ? [{ value: '-', label: t('roles.mixed'), disabled: true }] : []), ...options(true, scope === 'self' && g.fields.some((f) => f.askable))]" @update:model-value="setGroup(scope, g.fields, $event)" />
            </FormField>
            <FormField v-for="f in g.fields" :key="f.name" :label="fieldLabel(t, f)"><SelectInput v-model="levels[scope]![f.name]" :options="options(f.editable, scope === 'self' && f.askable)" /></FormField>
          </FormRow>
        </details>
        <details v-if="fileCategories.length" :key="`files-${opened}`" class="border-t border-hair py-2">
          <summary class="min-h-8 cursor-pointer py-1 font-bold">{{ t('files.title') }}</summary>
          <p class="pt-2 text-sm text-muted">{{ t('files.roleMedicalHint') }}</p>
          <FormRow class="pt-3">
            <FormField v-for="c in fileCategories" :key="c.id" :label="c.isMedical ? `${c.name} (${t('files.medicalBadge')})` : c.name">
              <SelectInput v-model="levels[scope]![`fileCategory:${c.id}`]" :options="options(true, false)" />
            </FormField>
          </FormRow>
        </details>
      </TabPanel>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
