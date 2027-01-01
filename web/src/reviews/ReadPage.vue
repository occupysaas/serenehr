<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import BothTexts from './BothTexts.vue'

// The open texts about one person in one round.
const { t } = useI18n()
const { round, employee } = useRoute().params as { round: string; employee: string }
const review = ref<Schemas['OpenReview']>()
const state = ref<'loading' | 'failed' | 'gone' | 'there'>('loading')
async function load() {
  state.value = 'loading'
  const reply = await api.GET('/api/serenehr/1/reviews/{round}/{employee}', { params: { path: { round, employee } } }).catch(() => undefined)
  review.value = reply?.data
  state.value = reply?.data ? 'there' : reply?.response.status === 404 ? 'gone' : 'failed'
}
void load()
</script>

<template>
  <PageHeader :title="t('reviewRead.title')" />
  <section>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'gone'" quiet :title="t('reviewRead.nothing')"><AppButton to="/reviews">{{ t('reviews.title') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!review" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else>
      <div class="mb-6 wrap-anywhere">
        <p class="text-lg font-bold"><bdi>{{ review.about.name }}</bdi></p>
        <p><bdi>{{ review.round.name }}</bdi></p>
        <p class="text-muted">{{ t('reviews.period', { from: showDate(review.round.starts), to: showDate(review.round.ends) }) }}</p>
      </div>
      <BothTexts :review="review" />
    </template>
  </section>
</template>
