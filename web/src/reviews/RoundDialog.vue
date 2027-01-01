<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import ChoiceMenu from '../ui/ChoiceMenu.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import FormPreview from './FormPreview.vue'
import PeopleTab from './PeopleTab.vue'
import QuestionsTab from './QuestionsTab.vue'
import { asks, type Round } from './reviews'
import RoundForm from './RoundForm.vue'
import StepDialog, { type Step } from './StepDialog.vue'

// One round, for those who run it.
const props = defineProps<{ id: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const round = ref<Round>()
const state = ref<'loading' | 'failed' | 'gone' | 'done'>('loading')
let latest = 0
async function load() {
  const mine = ++latest
  const reply = await api.GET('/api/serenehr/1/review-rounds/{id}', { params: { path: { id: props.id } } }).catch(() => undefined)
  if (mine !== latest) return
  round.value = reply?.data
  state.value = reply?.data ? 'done' : reply?.response.status === 404 ? 'gone' : 'failed'
}
const tab = ref('')
watch([() => props.id, open], ([, shown]) => {
  if (!shown) return
  state.value = 'loading'
  round.value = undefined
  tab.value = ''
  void load()
}, { immediate: true })
const status = useTemplateRef<HTMLElement>('status')
async function changed() {
  await load()
  emit('changed')
}
useTabs(() => [{ key: 'people', label: t('reviews.peopleTab') }, { key: 'questions', label: t('reviews.questions') }, { key: 'dates', label: t('reviews.dates') }, { key: 'preview', label: t('reviews.preview') }], tab)

const next = computed<Step>(() => (round.value?.state === 'draft' ? 'start' : round.value?.state === 'running' ? 'end' : 'open'))
const others = computed<Step[]>(() => (round.value?.state === 'draft' ? ['delete'] : round.value?.state === 'running' ? ['withdraw'] : []))
const step = ref<Step>('start')
const stepping = ref(false)
async function take(one: Step) {
  // What ending it opens may have changed since.
  if (one === 'end') {
    await load()
    if (round.value?.state !== 'running') return
  }
  step.value = one
  stepping.value = true
}
async function stepped() {
  if (step.value === 'delete') {
    open.value = false
    return emit('changed')
  }
  await changed()
  await nextTick()
  status.value?.focus()
}
const editing = ref(false)
const facts = computed(() => {
  const r = round.value!
  return [[t('reviews.periodLabel'), t('reviews.period', { from: showDate(r.starts), to: showDate(r.ends) })], [t('reviews.selfDue'), showDate(r.selfDue)], [t('reviews.managerDue'), showDate(r.managerDue)]] as const
})
const late = computed(() => {
  const now = new Date()
  return round.value?.state === 'running' && round.value.managerDue < new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 10)
})
const who = computed(() => asks(round.value!))
const theirs = (one: 'self' | 'manager') => round.value!.questions.filter((q) => q.asks === one || q.asks === 'both')
</script>

<template>
  <AppDialog v-model:open="open" :title="round?.name ?? t('reviews.round')" large>
    <template #title><bdi class="tracking-normal normal-case wrap-anywhere">{{ round?.name ?? t('reviews.round') }}</bdi></template>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'gone'" :title="t('reviews.gone')" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="round">
      <div class="mb-4 flex flex-wrap items-center gap-3">
        <span ref="status" tabindex="-1" class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`reviewRound.${round.state}`) }}</span>
        <span v-if="late" class="grow font-bold">{{ t('reviews.late') }}</span>
        <div class="ms-auto flex gap-2">
          <AppButton variant="primary" @click="take(next)">{{ t(`reviewStep.${next}`) }}</AppButton>
          <ChoiceMenu v-if="others.length" icon="more" :label="t('reviews.moreRound')" :options="others.map((value) => ({ value, label: t(`reviewStep.${value}`) }))" @choose="take" />
        </div>
      </div>
      <TabList :label="t('reviews.round')" class="mb-6" />
      <TabPanel tab="people"><PeopleTab :round="round" @changed="emit('changed')" @load="changed" /></TabPanel>
      <TabPanel tab="questions"><QuestionsTab :round="round" :load="load" /></TabPanel>
      <TabPanel tab="dates">
        <dl class="mb-4 grid gap-x-6 gap-y-3 sm:grid-cols-2">
          <div v-for="[name, value] in facts" :key="name"><dt class="text-sm text-muted">{{ name }}</dt><dd>{{ value }}</dd></div>
        </dl>
        <AppButton v-if="round.state !== 'ended'" @click="editing = true">{{ t('goals.changeShort') }}</AppButton>
      </TabPanel>
      <TabPanel tab="preview">
        <section v-if="who.self" class="mb-8" :aria-label="t('reviews.personSees')"><h3 class="mb-3 text-lg font-bold">{{ t('reviews.personSees') }}</h3><FormPreview :questions="theirs('self')" :levels="round.levels" :overall="false" /></section>
        <section v-if="who.manager" class="mb-8" :aria-label="t('reviews.managerSees')"><h3 class="mb-3 text-lg font-bold">{{ t('reviews.managerSees') }}</h3><FormPreview :questions="theirs('manager')" :levels="round.levels" :overall="round.overall" /></section>
        <EmptyState v-if="!who.self && !who.manager" quiet :title="t('reviews.noQuestions')" />
        <p v-if="who.manager" class="text-muted">{{ t('reviews.noteExplained') }}</p>
      </TabPanel>
      <RoundForm v-model:open="editing" :round="round" @saved="changed" @load="load" />
      <StepDialog v-model:open="stepping" :round="round" :step="step" @done="stepped" @load="changed" />
    </template>
  </AppDialog>
</template>
