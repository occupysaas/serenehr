<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'
import { showTime } from '../people/fields'
import { answerOf } from './reviews'

// Each question once, with what both sides answered next to each other.
const props = defineProps<{ review: Schemas['OpenReview'] }>()
const { t } = useI18n()
const sides = computed(() => (['self', 'manager'] as const).map((kind) => ({ kind, text: props.review[kind], missing: props.review[`${kind}Missing`] })))
// A question that only one side was asked, and that side has no text, isn't shown.
const questions = computed(() => props.review.questions.map((q) => ({
  ...q,
  answers: sides.value.filter((s) => s.text && (q.asks === 'both' || q.asks === s.kind)).map((s) => {
    const answer = s.text!.answers.find((a) => a.question === q.id)
    return { kind: s.kind, text: answer ? answerOf(answer, props.review.levels) : '' }
  }),
})).filter((q) => q.answers.length))
const rating = computed(() => (props.review.overall && props.review.manager ? props.review.manager.rating : null))
</script>

<template>
  <div class="grid max-w-6xl gap-8 wrap-anywhere">
    <div class="grid gap-1">
      <template v-for="s in sides" :key="s.kind">
        <p v-if="s.text"><span class="font-bold">{{ t(`reviewKind.${s.kind}`) }}:</span> <bdi>{{ s.text.writer || t('reviews.somebodyDeleted') }}</bdi> <span class="text-muted">· {{ t('reviewRead.finalAt', { at: showTime(s.text.finalAt) }) }}</span></p>
        <p v-else-if="s.missing" class="text-muted">{{ t(`reviewRead.${s.kind}_${s.missing}`) }}</p>
      </template>
    </div>
    <section v-for="q in questions" :key="q.id">
      <h2 class="mb-2 text-lg tracking-normal normal-case"><bdi>{{ q.text }}</bdi></h2>
      <div class="grid gap-x-8 gap-y-4" :class="q.answers.length > 1 && 'md:grid-cols-2'">
        <div v-for="a in q.answers" :key="a.kind" class="min-w-0 border-s-4 border-hair ps-4">
          <p class="text-sm text-muted">{{ t(`reviewKind.${a.kind}`) }}</p>
          <p v-if="a.text" dir="auto" class="whitespace-pre-line">{{ a.text }}</p>
          <p v-else class="text-muted">{{ t('reviewWrite.noAnswer') }}</p>
        </div>
      </div>
    </section>
    <section v-if="rating !== null">
      <h2 class="mb-2 text-lg tracking-normal normal-case">{{ t('reviews.overall') }}</h2>
      <p class="border-s-4 border-hair ps-4"><bdi class="font-bold">{{ review.levels[rating]?.name }}</bdi></p>
    </section>
    <section v-if="review.notes.length">
      <h2 class="mb-2 text-lg tracking-normal normal-case">{{ t('reviews.notes') }}</h2>
      <p class="mb-3 text-muted">{{ t('reviewRead.notesHidden') }}</p>
      <div class="grid gap-4">
        <div v-for="(one, i) in review.notes" :key="i" class="min-w-0 border-s-4 border-hair ps-4">
          <p class="text-sm text-muted"><bdi>{{ one.name || t('reviews.somebodyDeleted') }}</bdi></p>
          <p dir="auto" class="whitespace-pre-line">{{ one.text }}</p>
        </div>
      </div>
    </section>
  </div>
</template>
