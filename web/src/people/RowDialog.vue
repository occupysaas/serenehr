<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { choiceName, fieldLabel, tableLabel } from './fields'
import { findPeople } from './search'
import WeekInput from './WeekInput.vue'
import { usualWeek, validWeek } from './week'

// Adds a row, or with `row` corrects one. A new history row starts with what is true now;
// a new grid row starts blank.
const props = defineProps<{ employee: string; table: Schemas['HistoryTable']; row?: Schemas['HistoryRow'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const date = ref('')
const values = ref<Record<string, string>>({})
const multiValues = ref<Record<string, string[]>>({})
const before = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref('')
// These are about one change, so the next row doesn't start with them.
const once = ['comment', 'reason', 'terminationType', 'terminationReason']
const isGrid = computed(() => props.table.kind === 'grid')
const from = computed(() => props.row ?? (isGrid.value ? undefined : props.table.rows.find((r) => r.state === 'current')))
const today = () => new Intl.DateTimeFormat('sv').format(new Date())
watch(open, (shown) => {
  if (!shown) return
  date.value = isGrid.value ? '' : (props.row?.date ?? today())
  values.value = Object.fromEntries(
    props.table.columns.map((c) => {
      if (c.type === 'multilist') return [c.name, '']
      if (!props.row && once.includes(c.name)) return [c.name, c.type === 'week' ? usualWeek : '']
      if (c.type === 'person') return [c.name, from.value?.managerId ?? '']
      if (c.type === 'employee') return [c.name, from.value?.employeeIds?.[c.name] ?? from.value?.values[c.name] ?? '']
      return [c.name, from.value?.values[c.name] ?? (c.type === 'week' ? usualWeek : '')]
    }),
  )
  multiValues.value = Object.fromEntries(
    props.table.columns.filter((c) => c.type === 'multilist').map((c) => [c.name, [...(from.value?.selected?.[c.name] ?? [])]]),
  )
  before.value = JSON.stringify([date.value, values.value, multiValues.value])
  errors.value = {}
  failed.value = ''
}, { immediate: true })
const dirty = computed(() => before.value !== JSON.stringify([date.value, values.value, multiValues.value]))
type Column = Schemas['HistoryColumn']
const weeks = computed(() => props.table.columns.filter((c) => c.editable && c.type === 'week'))
// An option that was archived stays where it is; never comma-split single-list choices.
const options = (c: Column) => {
  const archived =
    c.type === 'multilist'
      ? (props.row?.selected?.[c.name] ?? [])
      : props.row?.values[c.name]
        ? [props.row.values[c.name]!]
        : []
  return [...new Set([...c.options, ...archived])].map((value) => ({ value, label: choiceName(t, value) }))
}
const personOptions = (c: Column) => {
  if (c.type === 'person') {
    return from.value?.managerId ? [{ value: from.value.managerId, label: from.value.values.reportsTo ?? '' }] : []
  }
  const initialId = from.value?.employeeIds?.[c.name]
  if (initialId && values.value[c.name] === initialId) {
    return [{ value: initialId, label: from.value?.values[c.name] ?? initialId }]
  }
  return values.value[c.name] ? [{ value: values.value[c.name]!, label: values.value[c.name]! }] : []
}
const boolOptions = (c: Column) => [...(c.required ? [] : [{ value: '', label: t('people.noValue') }]), { value: 'true', label: t('customFields.yes') }, { value: 'false', label: t('customFields.no') }]
const colLabel = (c: Column) => fieldLabel(t, { name: c.field, label: c.label })

async function refuse(problems: Record<string, string>) {
  errors.value = problems
  await focusError(`#${form}`)
}
async function save() {
  if (busy.value) return
  const missing = Object.fromEntries(
    props.table.columns
      .filter((c) => c.required && (c.type === 'multilist' ? !(multiValues.value[c.name]?.length) : !String(values.value[c.name] ?? '').trim()))
      .map((c) => [c.name, t('wrong.required')]),
  )
  for (const c of weeks.value) if (!validWeek(values.value[c.name]!)) missing[c.name] = t('wrong.week')
  if (!isGrid.value && !date.value) missing.date = t('wrong.date')
  if (Object.keys(missing).length) return refuse(missing)
  busy.value = true
  failed.value = ''
  const fieldsBody = Object.fromEntries(
    props.table.columns
      .filter((c) => c.editable)
      .map((c) => {
        if (c.type === 'multilist') {
          const list = multiValues.value[c.name] ?? []
          return [c.name, list.length ? list : null]
        }
        const raw = String(values.value[c.name] ?? '')
        return [c.name, raw === '' ? null : raw]
      }),
  )
  const body = (isGrid.value ? fieldsBody : { date: date.value, ...fieldsBody }) as Record<string, string>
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
  if (wrong.length) {
    await refuse(
      Object.fromEntries(
        wrong.map((name) => {
          const colType = props.table.columns.find((c) => c.name === name)?.type
          const key =
            name === 'rate' || colType === 'dollar'
              ? 'wrong.money'
              : name === 'reportsTo'
                ? 'wrong.manager'
                : name === 'date' || colType === 'date'
                  ? 'wrong.date'
                  : 'wrong.other'
          return [name, t(key)]
        }),
      ),
    )
  } else failed.value = keepingText(t, reply)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(row ? 'history.correctTitle' : 'history.addTo', { table: tableLabel(t, table) })" :dirty="dirty" wide>
    <p v-if="!isGrid" class="mb-4 max-w-prose text-muted">{{ t(row ? 'history.correctHint' : 'history.addHint') }}</p>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow>
        <FormField v-if="!isGrid" :label="t('history.date')" :error="errors.date"><TextInput v-model="date" type="date" /></FormField>
        <template v-for="c in table.columns.filter((c) => c.editable && c.type !== 'week')" :key="c.name">
          <PickSeveral v-if="c.type === 'multilist'" v-model="multiValues[c.name]!" :label="colLabel(c)" :options="options(c)" :error="errors[c.name]" />
          <FormField v-else :label="colLabel(c)" :error="errors[c.name]" :hint="c.type === 'money' || c.type === 'dollar' ? t('history.moneyHint') : undefined">
            <SearchInput v-if="c.type === 'list'" v-model="values[c.name]!" :options="options(c)" :clearable="!c.required" />
            <SelectInput v-else-if="c.type === 'checkbox'" v-model="values[c.name]!" :options="boolOptions(c)" />
            <TextArea v-else-if="c.type === 'textarea'" v-model="values[c.name]!" />
            <SearchInput v-else-if="c.type === 'person' || c.type === 'employee'" v-model="values[c.name]!" :options="personOptions(c)" :search="findPeople" people :clearable="!c.required" />
            <TextInput v-else v-model="values[c.name]!" :type="c.type === 'date' ? 'date' : 'text'" :inputmode="c.type === 'int' ? 'numeric' : c.type === 'percentage' ? 'decimal' : undefined" autocomplete="off" />
          </FormField>
        </template>
      </FormRow>
      <WeekInput v-for="c in weeks" :key="c.name" v-model="values[c.name]!" :label="t('week.each')" :error="errors[c.name]" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
