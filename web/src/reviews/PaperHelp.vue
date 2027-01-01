<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'
import ProgressBar from '../goals/ProgressBar.vue'
import { showDate } from '../people/fields'
import { answerOf } from './reviews'

// What helps whoever writes: goals, notes of earlier managers, and what they wrote before
// somebody else got the review. On a small window these are closed at first.
defineProps<{ paper: Schemas['ReviewPaper'] }>()
const { t } = useI18n()
const query = matchMedia('(min-width: 64rem)')
const wide = ref(query.matches)
const change = () => (wide.value = query.matches)
query.addEventListener('change', change)
onBeforeUnmount(() => query.removeEventListener('change', change))
const summary = 'min-h-11 cursor-pointer py-2 font-bold'
</script>

<template>
  <div v-if="paper.goals.length || paper.notes.length || paper.earlierText" class="min-w-0 divide-y divide-hair border-y border-hair wrap-anywhere">
    <details v-if="paper.notes.length" :open="wide">
      <summary :class="summary">{{ t('reviews.notes') }}</summary>
      <div v-for="(one, i) in paper.notes" :key="i" class="pb-4">
        <p class="text-sm text-muted"><bdi>{{ one.name || t('reviews.somebodyDeleted') }}</bdi></p>
        <p dir="auto" class="whitespace-pre-line">{{ one.text }}</p>
      </div>
    </details>
    <details v-if="paper.earlierText" :open="wide">
      <summary :class="summary">{{ t('reviewWrite.earlier') }}</summary>
      <dl class="grid gap-3 pb-4">
        <div v-for="one in paper.earlierText.answers" :key="one.question">
          <dt class="text-sm text-muted"><bdi>{{ paper.earlierText.questions.find((q) => q.id === one.question)?.text }}</bdi></dt>
          <dd dir="auto" class="whitespace-pre-line">{{ answerOf(one, paper.earlierText.levels) }}</dd>
        </div>
        <div v-if="paper.earlierText.rating !== null">
          <dt class="text-sm text-muted">{{ t('reviews.overall') }}</dt>
          <dd><bdi>{{ paper.earlierText.levels[paper.earlierText.rating]?.name }}</bdi></dd>
        </div>
      </dl>
    </details>
    <details v-if="paper.goals.length" :open="wide">
      <summary :class="summary">{{ t('goals.title') }}</summary>
      <ul class="grid gap-3 pb-4">
        <li v-for="one in paper.goals" :key="one.id">
          <p><bdi>{{ one.title }}</bdi></p>
          <p class="text-sm text-muted">{{ t(`goalState.${one.state}`) }} · {{ t('reviews.due', { day: showDate(one.dueDate) }) }}</p>
          <ProgressBar :percent="one.percentComplete" />
        </li>
      </ul>
    </details>
  </div>
</template>
