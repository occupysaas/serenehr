<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import FieldsDialog from './FieldsDialog.vue'
import ProfileDialog from './ProfileDialog.vue'
import { choiceName, type ProfileField } from './fields'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const name = ref('')
const status = ref('active')
type Person = Schemas['GetEmployeesEmployeeResponse']
const list = useCursorList<Person>(async (after) => {
  const { data } = await api.GET('/api/v1/employees', {
    params: { query: { fields: ['displayName', 'departmentName'], sort: 'displayName', page: { limit: 50, after }, filter: { ...(name.value.trim() && { displayName: name.value.trim() }), ...(status.value && { status: status.value as 'active' }) } } },
  })
  const next = data?.meta.page.nextCursor
  return data && { results: data.data, _links: next ? { next: `/?cursor=${encodeURIComponent(next)}` } : {} }
})
let timer: ReturnType<typeof setTimeout> | undefined
watch(name, () => {
  clearTimeout(timer)
  timer = setTimeout(list.restart, 250)
})
onBeforeUnmount(() => clearTimeout(timer))
watch(status, list.restart, { immediate: true })

// The open profile is in the address, so it can be linked to and Back closes it.
const employee = computed(() => (typeof route.query.employee === 'string' ? route.query.employee : ''))
const show = (id?: string) => router.push({ query: id ? { employee: id } : {} })
const profileOpen = computed({ get: () => !!employee.value, set: (open) => void (open || show()) })

const adding = ref(false)
const newFields: ProfileField[] = (['firstName', 'lastName', 'workEmail', 'hireDate'] as const).map((name) => ({
  name, group: '', asks: false, type: name === 'workEmail' ? 'email' : name === 'hireDate' ? 'date' : 'text', value: null, editable: true, required: name === 'firstName' || name === 'lastName', options: [],
}))
function added(id: string) {
  void list.restart()
  void show(id)
}
</script>

<template>
  <PageHeader :title="t('people.title')">
    <template v-if="session.can('employees.add')">
      <AppButton to="/people/import">{{ t('imports.open') }}</AppButton>
      <AppButton variant="primary" @click="adding = true">{{ t('people.add') }}</AppButton>
    </template>
  </PageHeader>
  <form role="search" class="max-w-3xl" @submit.prevent="list.restart()">
    <FormRow>
      <FormField :label="t('people.search')"><TextInput v-model="name" type="search" autocomplete="off" /></FormField>
      <FormField :label="t('field.status')"><SelectInput v-model="status" :options="[{ value: 'active', label: t('choice.Active') }, { value: 'inactive', label: t('choice.Inactive') }, { value: '', label: t('people.everyone') }]" /></FormField>
    </FormRow>
  </form>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('people.none')" :text="t('people.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="p in list.items" :key="p.employeeId">
      <button type="button" class="flex min-h-14 w-full cursor-pointer flex-wrap items-center gap-x-4 px-2 py-2 text-start hover:bg-tag focus-visible:-outline-offset-3" @click="show(p.employeeId)">
        <span class="min-w-48 grow font-bold wrap-anywhere"><bdi>{{ p.displayName ?? t('people.employee') }}</bdi></span>
        <span class="text-muted wrap-anywhere"><bdi>{{ [p.jobTitleName, p.departmentName].filter(Boolean).join(' · ') }}</bdi></span>
        <span v-if="p.status === 'Inactive'" class="rounded bg-tag px-2 py-0.5 text-sm">{{ choiceName(t, p.status) }}</span>
      </button>
    </li>
  </ul>
  <ListPager :list="list" />
  <FieldsDialog v-model:open="adding" :title="t('people.add')" :fields="newFields" @saved="added" />
  <ProfileDialog v-if="employee" v-model:open="profileOpen" :employee="employee" @changed="list.reload()" />
</template>
