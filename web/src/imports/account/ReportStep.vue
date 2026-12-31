<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../../app/focus'
import AppButton from '../../ui/AppButton.vue'
import CheckBox from '../../ui/CheckBox.vue'
import FormField from '../../ui/FormField.vue'
import SelectInput from '../../ui/SelectInput.vue'
import type { Report } from './account'
import CountTable from './CountTable.vue'

// What came and what didn't, before anything is matched.
const props = defineProps<{ report: Report; busy: boolean }>()
const gaps = defineModel<boolean>('gaps', { required: true })
const sameSite = defineModel<string>('sameSite', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const form = useId()
const tried = ref(false)

const rows = computed(() => [
  ...props.report.fields.filter((f) => !f.out).map((f) => ({ label: f.label, came: f.people, missing: f.missing })),
  // Nobody can say how many rows there would be in a table without any.
  ...props.report.tables.filter((one) => !one.out).flatMap((one) => [{ label: one.label, came: one.rows, missing: one.rows ? 0 : null },
    ...one.columns.filter((c) => !c.out && one.rows).map((c) => ({ label: `${one.label}: ${c.label}`, came: c.people, missing: c.missing }))]),
])
const missing = computed(() => rows.value.filter((r) => r.missing !== 0))
const more = computed(() => props.report.tables.filter((one) => !one.out && one.more.length).map((one) => ({ label: one.label, names: one.more })))
const said = computed(() => ([['noName', props.report.noName], ['noStatus', props.report.noStatus], ['notCame', props.report.notCame], ['strangers', props.report.strangers]] as const).filter(([, n]) => n))
const sites = computed(() => [
  { value: '', label: t('imports.choose'), disabled: true },
  { value: props.report.otherSite, label: t('bamboohr.sameCompany') }, { value: '-', label: t('bamboohr.otherCompany') },
])
const siteError = computed(() => (tried.value && props.report.otherSite && !sameSite.value ? t('wrong.required') : ''))
const gapError = computed(() => (tried.value && props.report.gaps && !gaps.value ? t('bamboohr.tickGaps') : ''))
function next() {
  if (props.busy) return
  tried.value = true
  if (siteError.value) return focusError(`#${CSS.escape(form)}`)
  if (!gapError.value) emit('next')
}
</script>

<template>
  <form :id="form" novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose rounded border border-rule p-3 font-bold">{{ t('bamboohr.deleteKey') }}</p>
    <p class="mb-4">{{ t('bamboohr.found', { n: report.people }, report.people) }} {{ t('bamboohr.foundLeft', { n: report.left }, report.left) }}</p>
    <div v-if="report.otherSite" class="max-w-md">
      <FormField :label="t('bamboohr.sameSite', { name: report.otherSite })" :hint="t('bamboohr.sameSiteHint')" :error="siteError"><SelectInput v-model="sameSite" :options="sites" /></FormField>
    </div>
    <section v-if="report.gaps" class="mb-6">
      <h3 class="mb-2 text-lg">{{ t('bamboohr.gaps') }}</h3>
      <p class="mb-2 max-w-prose">{{ t('bamboohr.gapsText') }}</p>
      <ul v-if="said.length || more.length" class="mb-4 list-disc ps-6">
        <li v-for="[what, n] in said" :key="what">{{ t(`bamboohrGap.${what}`, { n }, n) }}</li>
        <li v-for="m in more" :key="m.label" class="wrap-anywhere">{{ t('bamboohr.more', { table: m.label, names: m.names.join(', ') }) }}</li>
      </ul>
      <CountTable v-if="missing.length" :label="t('bamboohr.gaps')" :rows="missing" />
    </section>
    <details class="mb-6">
      <summary class="cursor-pointer py-2 font-bold">{{ t('bamboohr.everything') }}</summary>
      <CountTable :label="t('bamboohr.everything')" :rows="rows" />
    </details>
    <p class="mb-4 max-w-prose text-muted">{{ t('bamboohr.notHere') }}</p>
    <template v-if="report.gaps">
      <CheckBox v-model="gaps" :label="t('bamboohr.acceptGaps')" :hint="t('bamboohr.acceptGapsHint')" />
      <div role="alert"><p v-if="gapError" class="font-bold text-accent">{{ gapError }}</p></div>
    </template>
    <div class="mt-4 flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
