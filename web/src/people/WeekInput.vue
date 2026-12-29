<script setup lang="ts">
import { computed, useId } from 'vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import { dayNames } from './week'

// Hours for each day from Monday to Sunday, kept as one text such as 8,8,8,8,8,0,0.
defineProps<{ label: string; error?: string }>()
const model = defineModel<string>({ required: true })
const id = useId()
const names = computed(dayNames)
const day = (index: number) => model.value.split(',')[index] ?? ''
function set(index: number, hours: string) {
  model.value = Array.from({ length: 7 }, (_, i) => (i === index ? hours.trim().replace(',', '.') : day(i))).join(',')
}
</script>

<template>
  <div role="group" :aria-labelledby="id" :aria-describedby="error ? `${id}-error` : undefined">
    <p :id="id" class="mb-2 font-bold">{{ label }}</p>
    <FormRow class="week-days">
      <FormField v-for="(name, i) in names" :key="i" :label="name"><TextInput :model-value="day(i)" inputmode="decimal" autocomplete="off" :aria-invalid="!!error || undefined" @update:model-value="set(i, $event)" /></FormField>
    </FormRow>
    <div role="alert"><p v-if="error" :id="`${id}-error`" class="mb-4 font-bold text-accent">{{ error }}</p></div>
  </div>
</template>

<style>
.week-days {
  grid-template-columns: repeat(auto-fit, minmax(7rem, 1fr));
}
</style>
