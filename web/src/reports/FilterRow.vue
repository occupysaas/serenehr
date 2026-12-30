<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { choiceName, fieldLabel } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { complete, testsFor, type Field, type FilterDraft, type Test } from './choices'

// One thing that has to be true for the people of a list.
const props = defineProps<{ number: number; fields: Field[]; names: { value: string; label: string }[]; tried: boolean }>()
const filter = defineModel<FilterDraft>({ required: true })
defineEmits<{ remove: [] }>()
const { t } = useI18n()
const field = computed(() => props.fields.find((f) => f.name === filter.value.field))
const change = (to: Partial<FilterDraft>) => (filter.value = { ...filter.value, ...to })
const name = computed({ get: () => filter.value.field, set: (value) => change({ field: value, test: testsFor(props.fields.find((f) => f.name === value))[0]!, any: [], from: '', to: '', contains: '' }) })
const test = computed({ get: () => filter.value.test, set: (value: string) => change({ test: value as Test }) })
const options = computed(() => field.value?.options.map((o) => ({ value: o.value, label: field.value?.type === 'checkbox' ? (o.value === 'true' ? t('customFields.yes') : t('customFields.no')) : choiceName(t, o.label) })) ?? [])
// A shared list can filter by a field that this reader sees for nobody.
const names = computed(() => [...(field.value ? [] : [{ value: filter.value.field, label: filter.value.field ? fieldLabel(t, { name: filter.value.field }) : t('reports.chooseField') }]), ...props.names])
const missing = computed(() => (props.tried && !complete(filter.value) ? t('wrong.required') : undefined))
const label = computed(() => t('reports.filter', { n: props.number }))
</script>

<template>
  <fieldset class="mb-4 min-w-0 rounded border border-hair p-4">
    <legend class="px-1 font-bold">{{ label }}</legend>
    <FormRow>
      <FormField :label="t('reports.field')" :error="filter.field ? undefined : missing"><SelectInput v-model="name" :options="names" /></FormField>
      <FormField v-if="filter.field" :label="t('reports.test')"><SelectInput v-model="test" :options="(field ? testsFor(field) : [filter.test]).map((key) => ({ value: key, label: t(`filterTest.${key}`) }))" /></FormField>
    </FormRow>
    <template v-if="filter.field">
      <PickSeveral v-if="filter.test === 'any'" :model-value="filter.any" :label="t('reports.oneOf')" :options="options" :error="missing" @update:model-value="change({ any: $event })" />
      <FormField v-else-if="filter.test === 'contains'" :label="t('reports.text')" :error="missing"><TextInput :model-value="filter.contains" autocomplete="off" maxlength="200" @update:model-value="change({ contains: $event })" /></FormField>
      <FormRow v-else-if="filter.test === 'between'">
        <FormField :label="t('reports.from')" :error="missing"><TextInput :model-value="filter.from" type="date" @update:model-value="change({ from: $event })" /></FormField>
        <FormField :label="t('reports.to')"><TextInput :model-value="filter.to" type="date" @update:model-value="change({ to: $event })" /></FormField>
      </FormRow>
    </template>
    <AppButton :aria-label="t('reports.removeFilter', { n: number })" @click="$emit('remove')">{{ t('action.remove') }}</AppButton>
  </fieldset>
</template>
