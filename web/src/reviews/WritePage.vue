<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import PaperForm from './PaperForm.vue'

// Where somebody writes their self-review, a manager's review or a note.
const { t } = useI18n()
const route = useRoute()
const { round, employee, kind } = route.params as { round: string; employee: string; kind: Schemas['ReviewKind'] }
const paper = ref<Schemas['ReviewPaper']>()
const state = ref<'loading' | 'failed' | 'gone' | 'there'>('loading')
const loads = ref(0)
async function load(again = false) {
  if (!again) state.value = 'loading'
  const reply = await api.GET('/api/serenehr/1/reviews/{round}/{employee}/{kind}', { params: { path: { round, employee, kind } } }).catch(() => undefined)
  paper.value = reply?.data
  state.value = reply?.data ? 'there' : reply?.response.status === 404 ? 'gone' : 'failed'
  loads.value++
  if (!again) return
  // The button that did this is gone.
  await nextTick()
  document.querySelector<HTMLElement>('main h1')?.focus({ preventScroll: true })
}
void load()
const period = computed(() => paper.value && t('reviews.period', { from: showDate(paper.value.round.starts), to: showDate(paper.value.round.ends) }))
</script>

<template>
  <PageHeader :title="t(`reviewKind.${kind}`)" />
  <section>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'gone'" quiet :title="t('reviewWrite.notYours')"><AppButton to="/reviews">{{ t('reviews.title') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!paper" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else>
      <div class="mb-6 max-w-4xl wrap-anywhere">
        <p v-if="kind !== 'self'" class="text-lg"><bdi class="font-bold">{{ paper.about.name }}</bdi><template v-if="paper.about.jobTitle"> · <bdi>{{ paper.about.jobTitle }}</bdi></template></p>
        <p><bdi>{{ paper.round.name }}</bdi></p>
        <p class="flex flex-wrap gap-x-3 text-muted"><span>{{ t('reviews.due', { day: showDate(paper.due) }) }}</span><span>{{ t('reviews.periodLabel') }}: {{ period }}</span></p>
      </div>
      <PaperForm :key="loads" :paper="paper" @load="load(true)" />
    </template>
  </section>
</template>
