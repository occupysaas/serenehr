<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Level, Question } from './reviews'

// A form as whoever writes sees it. `questions` are only theirs.
defineProps<{ questions: Question[]; levels: Level[]; overall: boolean }>()
const { t } = useI18n()
const id = useId()
</script>

<template>
  <ol class="grid gap-6">
    <li v-for="(q, i) in questions" :key="i" class="min-w-0 wrap-anywhere">
      <p :id="`${id}-${i}`" class="font-bold"><bdi>{{ q.text }}</bdi> <span v-if="!q.required" class="font-normal text-muted">({{ t('reviews.optional') }})</span></p>
      <p v-if="q.explanation" dir="auto" class="whitespace-pre-line text-muted">{{ q.explanation }}</p>
      <div v-if="q.kind === 'text'" class="mt-2 min-h-24 rounded border border-hair bg-tag" />
      <ul v-else :aria-labelledby="`${id}-${i}`" class="mt-2 grid gap-2">
        <li v-for="(l, n) in levels" :key="n" class="flex gap-3"><span aria-hidden="true" class="mt-0.5 size-5 shrink-0 rounded-full border border-rule" /><span class="min-w-0"><bdi>{{ l.name }}</bdi><span v-if="l.explanation" dir="auto" class="block text-sm text-muted">{{ l.explanation }}</span></span></li>
      </ul>
    </li>
    <li v-if="overall" class="min-w-0 wrap-anywhere">
      <p :id="`${id}-all`" class="font-bold">{{ t('reviews.overall') }}</p>
      <ul :aria-labelledby="`${id}-all`" class="mt-2 grid gap-2">
        <li v-for="(l, n) in levels" :key="n" class="flex gap-3"><span aria-hidden="true" class="mt-0.5 size-5 shrink-0 rounded-full border border-rule" /><span class="min-w-0"><bdi>{{ l.name }}</bdi><span v-if="l.explanation" dir="auto" class="block text-sm text-muted">{{ l.explanation }}</span></span></li>
      </ul>
    </li>
  </ol>
</template>
