<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../app/focus'
import { choiceName } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import { targetLabel, type Info, type Unclear, type Values } from './imports'

// What to do with choices that we don't have, and how dates and amounts are written.
const props = defineProps<{ info: Info; unclear: Unclear[]; busy: boolean; add?: boolean }>()
const values = defineModel<Values>('values', { required: true })
const dates = defineModel<string>('dates', { required: true })
const decimal = defineModel<string>('decimal', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const form = useId()
const tried = ref(false)

const status = 'employmentHistoryStatus'
const keyOf = (u: Unclear) => `${u.field}\n${u.value}`
/** leave, add or use:Name, by field and value. */
const answers = ref<Record<string, string>>({})
const stay = ref<Record<string, string>>({})
const groups = computed(() => [...new Set(props.unclear.filter((u) => u.what === 'choice').map((u) => u.field))].map((name) => ({
  name, label: targetLabel(t, props.info.fields, name), items: props.unclear.filter((u) => u.what === 'choice' && u.field === name),
})))
const asks = (what: Unclear['what']) => props.unclear.find((u) => u.what === what)
const choose = computed(() => ({ value: '', label: t('imports.choose'), disabled: true }))

const mayAdd = (name: string) => props.info.canAdd && !!props.info.fields.find((f) => f.name === name)?.own
function optionsOf(name: string) {
  const field = props.info.fields.find((f) => f.name === name)
  return [
    choose.value,
    { value: 'leave', label: t('imports.leaveValue') },
    ...(mayAdd(name) ? [{ value: 'add', label: t('imports.addValue') }] : []),
    ...(field?.options ?? []).map((o) => ({ value: `use:${o}`, label: t('imports.useValue', { name: choiceName(t, o) }) })),
  ]
}
const dateOptions = computed(() => [choose.value, { value: 'dmy', label: t('imports.dmy') }, { value: 'mdy', label: t('imports.mdy') }])
const decimalOptions = computed(() => [choose.value, { value: '.', label: t('imports.point') }, { value: ',', label: t('imports.comma') }])
const stayOptions = computed(() => [choose.value, { value: 'yes', label: t('imports.stay') }, { value: 'no', label: t('imports.left') }])
const needsStay = (u: Unclear) => u.field === status && answers.value[keyOf(u)] === 'add'
const missing = (value: string | undefined) => (tried.value && !value ? t('wrong.required') : '')
// A new status needs an answer about its people, so it isn't added without one.
watch(() => props.unclear, (all) => {
  for (const u of all) if (props.add && u.what === 'choice' && u.field !== status && !(keyOf(u) in answers.value) && mayAdd(u.field)) answers.value[keyOf(u)] = 'add'
}, { immediate: true })
const complete = computed(() => props.unclear.every((u) => u.what === 'dates' ? dates.value : u.what === 'decimal' ? decimal.value : answers.value[keyOf(u)] && (!needsStay(u) || stay.value[keyOf(u)])))

function next() {
  if (props.busy) return
  tried.value = true
  if (!complete.value) return focusError(`#${CSS.escape(form)}`)
  const all: Values = {}
  for (const u of props.unclear) {
    if (u.what !== 'choice') continue
    const answer = answers.value[keyOf(u)]!
    ;(all[u.field] ??= {})[u.value] = answer === 'add' ? { add: true, ends: stay.value[keyOf(u)] === 'no' } : answer === 'leave' ? {} : { use: answer.slice(4) }
  }
  values.value = all
  tried.value = false
  emit('next')
}
</script>

<template>
  <form :id="form" novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose">{{ t('imports.valuesText') }}</p>
    <FormRow v-if="asks('dates') || asks('decimal')">
      <FormField v-if="asks('dates')" :label="t('imports.dates')" :hint="t('imports.example', { value: asks('dates')!.value })" :error="missing(dates)"><SelectInput v-model="dates" :options="dateOptions" /></FormField>
      <FormField v-if="asks('decimal')" :label="t('imports.decimal')" :hint="t('imports.example', { value: asks('decimal')!.value })" :error="missing(decimal)"><SelectInput v-model="decimal" :options="decimalOptions" /></FormField>
    </FormRow>
    <section v-for="g in groups" :key="g.name" class="mb-4">
      <h3 class="mb-2 text-lg"><bdi>{{ g.label }}</bdi></h3>
      <p v-if="info.fields.find((f) => f.name === g.name)?.own && !info.canAdd" class="mb-2 text-muted">{{ t('imports.mayNotAdd') }}</p>
      <FormRow v-for="u in g.items" :key="u.value">
        <FormField :label="u.value" :hint="t('imports.have', { n: u.people }, u.people)" :error="missing(answers[keyOf(u)])"><SelectInput v-model="answers[keyOf(u)]" :options="optionsOf(g.name)" /></FormField>
        <FormField v-if="needsStay(u)" :label="t('imports.stayQuestion')" :error="missing(stay[keyOf(u)])"><SelectInput v-model="stay[keyOf(u)]" :options="stayOptions" /></FormField>
      </FormRow>
    </section>
    <div class="flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
