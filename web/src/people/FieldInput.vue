<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { choiceName, fieldLabel } from './fields'
import { findPeople } from './search'

// The right input for a field of an employee, with its label and message.
const props = defineProps<{
  field: { name: string; label?: string; type: string; required: boolean; options: string[] }
  label?: string
  hint?: string
  error?: string
  personOption?: { value: string; label: string }
}>()
const model = defineModel<string>({ required: true })
const selected = defineModel<string[]>('selected')
const { t } = useI18n()
const options = computed(() => [
  ...(props.field.required ? [] : [{ value: '', label: t('people.noValue') }]),
  ...props.field.options.map((value) => ({ value, label: choiceName(t, value) })),
])
const multiOptions = computed(() =>
  [...new Set([...props.field.options, ...(selected.value ?? [])])].map((value) => ({ value, label: choiceName(t, value) })),
)
const multiModel = computed({
  get: () => selected.value ?? [],
  set: (vals: string[]) => (selected.value = vals),
})
const personOptions = computed(() => {
  if (props.personOption && props.personOption.value === model.value) return [props.personOption]
  return model.value ? [{ value: model.value, label: model.value }] : []
})
const boolOptions = computed(() => [
  ...(props.field.required ? [] : [{ value: '', label: t('people.noValue') }]),
  { value: 'true', label: t('customFields.yes') },
  { value: 'false', label: t('customFields.no') },
])
const resolvedLabel = computed(() => props.label ?? fieldLabel(t, props.field))
const resolvedHint = computed(() => props.hint ?? (props.field.type === 'dollar' || props.field.type === 'money' ? t('history.moneyHint') : undefined))
</script>

<template>
  <PickSeveral v-if="field.type === 'multilist'" v-model="multiModel" :label="resolvedLabel" :options="multiOptions" :hint="resolvedHint" :error="error" />
  <FormField v-else :label="resolvedLabel" :hint="resolvedHint" :error="error">
    <SelectInput v-if="field.type === 'list'" v-model="model" :options="options" />
    <SelectInput v-else-if="field.type === 'checkbox'" v-model="model" :options="boolOptions" />
    <TextArea v-else-if="field.type === 'textarea'" v-model="model" :aria-required="field.required || undefined" />
    <SearchInput v-else-if="field.type === 'employee' || field.type === 'person'" v-model="model" :options="personOptions" :search="findPeople" people :clearable="!field.required" />
    <TextInput v-else v-model="model" :type="field.type === 'date' ? 'date' : field.type === 'email' ? 'email' : 'text'" :inputmode="field.type === 'int' ? 'numeric' : field.type === 'percentage' ? 'decimal' : undefined" :aria-required="field.required || undefined" autocomplete="off" />
  </FormField>
</template>
