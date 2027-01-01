<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppDialog from '../ui/AppDialog.vue'
import FormPreview from './FormPreview.vue'

// What somebody is asked about a person. Nobody can write yet: that comes with R3.
defineProps<{ review: Schemas['ReviewToWrite'] }>()
const open = defineModel<boolean>('open', { required: true })
const { t } = useI18n()
</script>

<template>
  <AppDialog v-model:open="open" :title="review.about.name" large>
    <template #title><bdi class="tracking-normal normal-case">{{ review.about.name }}</bdi></template>
    <p v-if="review.about.jobTitle" class="text-muted"><bdi>{{ review.about.jobTitle }}</bdi></p>
    <p class="wrap-anywhere">{{ t(`reviewKind.${review.kind}`) }} · <bdi>{{ review.round.name }}</bdi></p>
    <p>{{ t('reviews.period', { from: showDate(review.round.starts), to: showDate(review.round.ends) }) }} · {{ t('reviews.due', { day: showDate(review.due) }) }}</p>
    <p class="my-4 rounded bg-tag p-3 font-bold">{{ t('reviews.notYet') }}</p>
    <p v-if="review.kind === 'note'">{{ t('reviews.noteText', { name: review.about.name }) }}</p>
    <FormPreview v-else :questions="review.questions" :levels="review.levels" :overall="review.overall" />
  </AppDialog>
</template>
