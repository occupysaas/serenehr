<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { choiceName } from './fields'

// The right input for a field of an employee, with its label and message.
const props = defineProps<{ field: { name: string; type: string; required: boolean; options: string[] }; label?: string; hint?: string; error?: string }>()
const model = defineModel<string>({ required: true })
const { t } = useI18n()
const options = computed(() => [
  ...(props.field.required ? [] : [{ value: '', label: t('people.noValue') }]),
  ...props.field.options.map((value) => ({ value, label: choiceName(t, value) })),
])
</script>

<template>
  <FormField :label="label ?? t(`field.${field.name}`)" :hint="hint" :error="error">
    <SelectInput v-if="field.type === 'list'" v-model="model" :options="options" />
    <TextInput v-else v-model="model" :type="field.type === 'date' ? 'date' : field.type === 'email' ? 'email' : 'text'" :aria-required="field.required || undefined" autocomplete="off" />
  </FormField>
</template>
