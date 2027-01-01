<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../../app/focus'
import AppButton from '../../ui/AppButton.vue'
import FormField from '../../ui/FormField.vue'
import SelectInput from '../../ui/SelectInput.vue'
import TextInput from '../../ui/TextInput.vue'
import { after, earns, fitting, fresh, settle, type Choices, type Policy, type Report } from './away'

// What each category and policy of BambooHR becomes here.
const props = defineProps<{ report: Report; day: string; busy: boolean }>()
const choices = defineModel<Choices>({ required: true })
const emit = defineEmits<{ back: []; next: []; look: [] }>()
const { t } = useI18n()
const form = useId()
const tried = ref(false)

const kinds = computed(() => props.report.types.map((kind) => ({
  ...kind, policies: choices.value.types[kind.id] ? props.report.policies.filter((p) => p.type === kind.id) : [],
  options: [
    { value: '', label: t('imports.leaveColumn') },
    ...(props.report.ours.canAdd ? [{ value: 'new', label: t('awayImport.newType') }] : []),
    ...props.report.ours.types.filter((o) => o.units === kind.units).map((o) => ({ value: o.id, label: o.name })),
  ],
})))
const policyOptions = (p: Policy) => {
  const other = fresh(p, props.report.ours)
  return [
    { value: '', label: t('imports.choose'), disabled: true },
    ...fitting(p, choices.value.types[p.type], props.report.ours).map((o) => ({ value: o.id, label: o.name })),
    ...(other ? [{ value: other, label: t(other === 'keep' ? 'awayImport.keep' : 'awayImport.newPolicy') }] : []),
  ]
}
const to = (p: Policy) => choices.value.policies[p.id]?.to ?? ''
const earning = (p: Policy) => choices.value.policies[p.id]?.earning ?? ''
const setKind = (id: string, now: string) => (choices.value = settle({ ...choices.value, types: { ...choices.value.types, [id]: now } }, props.report))
const setPolicy = (p: Policy, part: { to?: string; earning?: string }) => {
  const now = { to: to(p), earning: earning(p), ...part }
  if (part.to && earns(part.to, props.report.ours) && !now.earning) now.earning = after(props.day)
  choices.value = { ...choices.value, policies: { ...choices.value.policies, [p.id]: now } }
}
const missing = (value: string) => (tried.value && !value ? t('wrong.required') : '')
// Two of theirs in one of ours would be one balance.
const twice = (id: string) => {
  const now = choices.value.types[id]
  return tried.value && now && now !== 'new' && Object.values(choices.value.types).filter((o) => o === now).length > 1 ? t('awayImport.twice') : ''
}
const wrong = computed(() => kinds.value.some((k) => twice(k.id) || k.policies.some((p) => !to(p) || earns(to(p), props.report.ours) && !earning(p))))
function next() {
  if (props.busy) return
  tried.value = true
  if (wrong.value) return focusError(`#${CSS.escape(form)}`)
  emit('next')
}
</script>

<template>
  <form :id="form" novalidate @submit.prevent="next">
    <p class="mb-2 max-w-prose">{{ t('awayImport.choicesText') }}</p>
    <p class="mb-4 flex flex-wrap items-center gap-4">
      <a v-if="report.ours.canAdd" href="/time-off/policies" target="_blank" class="underline">{{ t('awayImport.policies') }}</a>
      <AppButton :aria-busy="busy" @click="emit('look')">{{ t('awayImport.look') }}</AppButton>
    </p>
    <section v-for="k in kinds" :key="k.id" class="mb-4 max-w-4xl border-t border-hair pt-4">
      <div class="grid gap-x-4 sm:grid-cols-2">
        <FormField :label="k.name || t('timeOff.title')" :hint="k.deleted ? t('awayImport.deleted') : t(`awayImport.${k.units}`)" :error="twice(k.id)">
          <SelectInput :model-value="choices.types[k.id] ?? ''" :options="k.options" @update:model-value="setKind(k.id, $event)" />
        </FormField>
      </div>
      <div v-for="p in k.policies" :key="p.id" class="grid gap-x-4 sm:grid-cols-2">
        <FormField :label="t('awayImport.policy', { name: p.name || k.name })" :hint="t('imports.have', { n: p.people }, p.people)" :error="missing(to(p))">
          <SelectInput :model-value="to(p)" :options="policyOptions(p)" @update:model-value="setPolicy(p, { to: $event })" />
        </FormField>
        <FormField v-if="earns(to(p), report.ours)" :label="t('awayImport.earning')" :hint="t('awayImport.earningHint')" :error="missing(earning(p))">
          <TextInput type="date" :model-value="earning(p)" @update:model-value="setPolicy(p, { earning: $event })" />
        </FormField>
        <p v-else-if="to(p) === 'keep'" class="self-center pb-4 font-bold">{{ t('awayImport.keepText') }}</p>
      </div>
    </section>
    <div class="mt-4 flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
