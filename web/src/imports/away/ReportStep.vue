<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { showRange } from '../../timeoff/amounts'
import AppButton from '../../ui/AppButton.vue'
import CheckBox from '../../ui/CheckBox.vue'
import PagedList from '../PagedList.vue'
import type { Report } from './away'

// What came and what didn't, before anything is chosen.
const props = defineProps<{ report: Report; timeOff: boolean; busy: boolean }>()
const gaps = defineModel<boolean>('gaps', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const tried = ref(false)
const lines = (all: Report['waiting']) => all.map((o) => `${o.name}: ${o.type}${o.start && o.end ? ` · ${showRange(t, o.start, o.end)}` : ''}`)
const requests = computed(() => Object.entries(props.report.requests).filter(([, n]) => n))
function next() {
  if (props.busy) return
  tried.value = true
  if (!props.report.gaps || gaps.value) emit('next')
}
</script>

<template>
  <form novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose rounded border border-rule p-3 font-bold">{{ t('bamboohr.deleteKey') }}</p>
    <ul class="mb-6 list-disc ps-6">
      <li v-if="timeOff">{{ t('awayImport.people', { n: report.people }, report.people) }}</li>
      <li v-for="[state, n] in requests" :key="state">{{ t('awayImport.requests', { state: t(`requestState.${state}`), n }) }}</li>
      <li v-if="report.suggested.holidays">{{ t('awayImport.foundHolidays', { n: report.holidays }, report.holidays) }}</li>
    </ul>
    <template v-if="report.gaps">
      <h3 class="mb-2 text-lg">{{ t('bamboohr.gaps') }}</h3>
      <p v-if="report.strangers" class="mb-4 max-w-prose">{{ t('awayImport.strangers', { n: report.strangers }, report.strangers) }}</p>
    </template>
    <PagedList :title="t('awayImport.hidden')" :text="t('awayImport.hiddenText')" :items="report.hidden" />
    <PagedList :title="t('awayImport.lacking')" :text="t('awayImport.lackingText')" :items="lines(report.lacking)" />
    <PagedList :title="t('awayImport.unseen')" :text="t('awayImport.unseenText')" :items="lines(report.unseen)" />
    <PagedList :title="t('awayImport.odd')" :text="t('awayImport.oddText')" :items="lines(report.odd)" />
    <PagedList :title="t('awayImport.waiting')" :text="t('awayImport.waitingText')" :items="lines(report.waiting)" />
    <p v-if="report.noNotes" class="mb-4 max-w-prose text-muted">{{ t('awayImport.noNotes') }}</p>
    <template v-if="report.gaps">
      <CheckBox v-model="gaps" :label="t('bamboohr.acceptGaps')" :hint="t('bamboohr.acceptGapsHint')" />
      <div role="alert"><p v-if="tried && !gaps" class="font-bold text-accent">{{ t('bamboohr.tickGaps') }}</p></div>
    </template>
    <div class="mt-4 flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
