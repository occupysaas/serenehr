<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { collator } from '../../i18n'
import { tableLabel } from '../../people/fields'
import { useSessionStore } from '../../stores/session'
import AppButton from '../../ui/AppButton.vue'
import FormField from '../../ui/FormField.vue'
import FormRow from '../../ui/FormRow.vue'
import SelectInput from '../../ui/SelectInput.vue'
import TextInput from '../../ui/TextInput.vue'
import { ourLabel, type Choices, type Report, type TableChoice } from './account'

// Where each field and table goes.
const props = defineProps<{ report: Report; busy: boolean }>()
const choices = defineModel<Choices>('choices', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const error = ref('')

type Option = { value: string; label: string; disabled?: boolean }
const leave = computed(() => ({ value: '', label: t('imports.leaveColumn') }))
const fresh = computed(() => (session.user?.administrator ? [{ value: 'new', label: t('bamboohr.newField') }] : []))
const sorted = (all: Option[]) => all.sort((a, b) => collator.value.compare(a.label, b.label))
/** Two can't go to the same place. */
const free = (all: Option[], taken: string[], own: string) => all.map((o) => ({ ...o, disabled: o.value !== own && taken.includes(o.value) }))

const fields = computed(() => props.report.fields.filter((f) => !f.out))
const ourFields = computed(() => sorted(props.report.ours.fields.map((f) => ({ value: f.name, label: ourLabel(t, f) }))))
const optionsOf = (key: string) => [leave.value, ...fresh.value, ...free(ourFields.value, Object.values(choices.value.fields), choices.value.fields[key] ?? '')]
function match(key: string, to: string) {
  choices.value = { ...choices.value, fields: { ...choices.value.fields, [key]: to } }
  error.value = ''
}

const tables = computed(() => props.report.tables.filter((one) => !one.out && choices.value.tables[one.name]).map((one) => ({ ...one, columns: one.columns.filter((c) => c.out !== 'never' && c.out !== 'derived') })))
const tableOptions = (name: string) => [
  leave.value, ...(session.user?.administrator ? [{ value: 'new', label: t('bamboohr.newTableOption') }] : []),
  ...free(sorted(props.report.ours.tables.map((one) => ({ value: one.name, label: tableLabel(t, one) }))), Object.values(choices.value.tables).map((c) => c.to), choices.value.tables[name]!.to),
]
const ourTable = (name: string) => props.report.ours.tables.find((one) => one.name === choices.value.tables[name]!.to)
const dated = (name: string) => (ourTable(name)?.kind ?? choices.value.tables[name]!.kind) === 'history'
function columnOptions(name: string, key: string) {
  const choice = choices.value.tables[name]!
  const ours = ourTable(name)
  const columns = (ours?.columns ?? []).map((c) => ({ value: c.name, label: ourLabel(t, props.report.ours.columns.find((f) => f.name === c.field) ?? { name: c.field }) }))
  const all = [...(dated(name) ? [{ value: 'date', label: t('field.date') }] : []), ...sorted(columns)]
  // Only the company's own tables can get another column.
  return [leave.value, ...(!ours || ours.label ? fresh.value : []), ...free(all, Object.values(choice.columns), choice.columns[key] ?? '')]
}
function change(name: string, part: Partial<TableChoice>) {
  choices.value = { ...choices.value, tables: { ...choices.value.tables, [name]: { ...choices.value.tables[name]!, ...part } } }
  error.value = ''
}
/** Another table has other columns. */
function retarget(name: string, to: string) {
  const one = props.report.tables.find((o) => o.name === name)!
  const usual = props.report.suggested.tables[name]!
  const kind = choices.value.tables[name]!.kind || (one.columns.some((c) => c.name === 'date') ? 'history' : 'grid')
  const columns = to === usual.to ? usual.columns : Object.fromEntries(one.columns.map((c) => [c.key, to === 'new' && c.out !== 'never' ? (c.name === 'date' && kind === 'history' ? 'date' : 'new') : '']))
  change(name, { to, kind, label: choices.value.tables[name]!.label || one.label, columns })
}
/** Without days, a date is a column like others. */
function rekind(name: string, kind: string) {
  const day = props.report.tables.find((o) => o.name === name)!.columns.find((c) => c.name === 'date')
  // Another column can be the day, if somebody chose that.
  const columns = Object.fromEntries(Object.entries(choices.value.tables[name]!.columns).map(([key, to]) => [key, to === 'date' ? 'new' : to]))
  change(name, { kind, columns: { ...columns, ...(day && kind === 'history' && { [day.key]: 'date' }) } })
}
const hasDay = (name: string) => props.report.tables.find((o) => o.name === name)!.columns.some((c) => c.name === 'date')

function next() {
  if (props.busy) return
  const to = Object.values(choices.value.fields)
  if (!to.includes('firstName') || !to.includes('lastName')) return void (error.value = t('bamboohr.needsName'))
  emit('next')
}
</script>

<template>
  <form novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose">{{ t('bamboohr.matchText') }}</p>
    <section class="mb-6">
      <h3 class="mb-2 text-lg">{{ t('customFields.fieldsTab') }}</h3>
      <FormRow>
        <FormField v-for="f in fields" :key="f.key" :label="f.label"><SelectInput :model-value="choices.fields[f.key] ?? ''" :options="optionsOf(f.key)" @update:model-value="match(f.key, $event)" /></FormField>
      </FormRow>
    </section>
    <section v-for="one in tables" :key="one.name" class="mb-6">
      <h3 class="mb-2 text-lg wrap-anywhere"><bdi>{{ one.label }}</bdi></h3>
      <FormRow>
        <FormField :label="t('bamboohr.tableTo', { name: one.label })"><SelectInput :model-value="choices.tables[one.name]!.to" :options="tableOptions(one.name)" @update:model-value="retarget(one.name, $event)" /></FormField>
        <template v-if="choices.tables[one.name]!.to === 'new'">
          <FormField :label="t('bamboohr.newTableName')"><TextInput :model-value="choices.tables[one.name]!.label" maxlength="100" @update:model-value="change(one.name, { label: $event })" /></FormField>
          <FormField v-if="hasDay(one.name)" :label="t('bamboohr.dated')" :hint="t('bamboohr.datedHint')"><SelectInput :model-value="choices.tables[one.name]!.kind" :options="[{ value: 'history', label: t('customFields.yes') }, { value: 'grid', label: t('customFields.no') }]" @update:model-value="rekind(one.name, $event)" /></FormField>
        </template>
      </FormRow>
      <FormRow v-if="choices.tables[one.name]!.to">
        <FormField v-for="c in one.columns" :key="c.key" :label="c.label"><SelectInput :model-value="choices.tables[one.name]!.columns[c.key] ?? ''" :options="columnOptions(one.name, c.key)" @update:model-value="change(one.name, { columns: { ...choices.tables[one.name]!.columns, [c.key]: $event } })" /></FormField>
      </FormRow>
    </section>
    <div role="alert"><p v-if="error" class="mb-4 font-bold text-accent">{{ error }}</p></div>
    <div class="flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
