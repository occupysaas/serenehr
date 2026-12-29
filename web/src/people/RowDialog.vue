<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SearchInput from '../ui/SearchInput.vue'
import TextInput from '../ui/TextInput.vue'
import { choiceName } from './fields'
import { findPeople } from './search'
import WeekInput from './WeekInput.vue'
import { usualWeek, validWeek } from './week'

// Adds a row, or with `row` corrects one. A new row starts with what is true now.
const props = defineProps<{ employee: string; table: Schemas['HistoryTable']; row?: Schemas['HistoryRow'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const date = ref('')
const values = ref<Record<string, string>>({})
const before = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref(false)
// These are about one change, so the next row doesn't start with them.
const once = ['comment', 'reason', 'terminationType', 'terminationReason']
const from = computed(() => props.row ?? props.table.rows.find((r) => r.state === 'current'))
const today = () => new Intl.DateTimeFormat('sv').format(new Date())
watch(open, (shown) => {
  if (!shown) return
  date.value = props.row?.date ?? today()
  values.value = Object.fromEntries(props.table.columns.map((c) => [c.name, (!props.row && once.includes(c.name) ? null : c.type === 'person' ? from.value?.managerId : from.value?.values[c.name]) ?? (c.type === 'week' ? usualWeek : '')]))
  before.value = JSON.stringify([date.value, values.value])
  errors.value = {}
  failed.value = false
}, { immediate: true })
const dirty = computed(() => before.value !== JSON.stringify([date.value, values.value]))
type Column = Schemas['HistoryColumn']
const weeks = computed(() => props.table.columns.filter((c) => c.editable && c.type === 'week'))
// An option that was archived stays where it is.
const options = (c: Column) => [...new Set([...c.options, ...(props.row?.values[c.name] ? [props.row.values[c.name]!] : [])])].map((value) => ({ value, label: choiceName(t, value) }))
const person = computed(() => (from.value?.managerId ? [{ value: from.value.managerId, label: from.value.values.reportsTo ?? '' }] : []))

async function refuse(problems: Record<string, string>) {
  errors.value = problems
  await focusError(`#${form}`)
}
async function save() {
  if (busy.value) return
  const missing = Object.fromEntries(props.table.columns.filter((c) => c.required && !values.value[c.name]?.trim()).map((c) => [c.name, t('wrong.required')]))
  for (const c of weeks.value) if (!validWeek(values.value[c.name]!)) missing[c.name] = t('wrong.week')
  if (!date.value) missing.date = t('wrong.date')
  if (Object.keys(missing).length) return refuse(missing)
  busy.value = true
  failed.value = false
  const body = { date: date.value, ...Object.fromEntries(props.table.columns.filter((c) => c.editable).map((c) => [c.name, values.value[c.name] || null])) } as Record<string, string>
  const path = { id: props.employee, table: props.table.name }
  const reply = await (props.row
    ? api.POST('/api/v1_1/employees/{id}/tables/{table}/{rowId}', { params: { path: { ...path, rowId: props.row.id } }, body })
    : api.POST('/api/v1_1/employees/{id}/tables/{table}', { params: { path }, body })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
    return
  }
  const wrong = Object.keys((reply?.error as Schemas['Error'] | undefined)?.error.fields ?? {})
  if (wrong.length) await refuse(Object.fromEntries(wrong.map((name) => [name, t(name === 'rate' ? 'wrong.money' : name === 'reportsTo' ? 'wrong.manager' : name === 'date' ? 'wrong.date' : 'wrong.other')])))
  else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(row ? 'history.correctTitle' : 'history.addTo', { table: t(`table.${table.name}`) })" :dirty="dirty" wide>
    <p class="mb-4 max-w-prose text-muted">{{ t(row ? 'history.correctHint' : 'history.addHint') }}</p>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow>
        <FormField :label="t('history.date')" :error="errors.date"><TextInput v-model="date" type="date" /></FormField>
        <FormField v-for="c in table.columns.filter((c) => c.editable && c.type !== 'week')" :key="c.name" :label="t(`field.${c.field}`)" :error="errors[c.name]" :hint="c.type === 'money' ? t('history.moneyHint') : undefined">
          <SearchInput v-if="c.type === 'list'" v-model="values[c.name]!" :options="options(c)" :clearable="!c.required" />
          <SearchInput v-else-if="c.type === 'person'" v-model="values[c.name]!" :options="person" :search="findPeople" people clearable />
          <TextInput v-else v-model="values[c.name]!" autocomplete="off" />
        </FormField>
      </FormRow>
      <WeekInput v-for="c in weeks" :key="c.name" v-model="values[c.name]!" :label="t('week.each')" :error="errors[c.name]" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
