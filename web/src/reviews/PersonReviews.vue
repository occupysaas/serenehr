<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate, showTime } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

// The open reviews of an employee, for those whose role lets them read these.
const props = defineProps<{ employee: string }>()
const { t } = useI18n()
const page = ref(1)
const data = ref<Schemas['OpenReviewPage']>()
const loading = ref(true)
let latest = 0
async function load() {
  const mine = ++latest
  loading.value = true
  const reply = await api.GET('/api/serenehr/1/employees/{id}/reviews', { params: { path: { id: props.employee }, query: { page: page.value } } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  loading.value = false
}
watch(() => props.employee, () => (page.value = 1))
watch([() => props.employee, page], load, { immediate: true })
</script>

<template>
  <section>
    <LoadingSpinner v-if="loading" />
    <EmptyState v-else-if="!data" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!data.reviews.length && page === 1" quiet :title="t('reviewRead.none')" :text="t('reviewRead.noneText')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.title')">
      <li v-for="one in data.reviews" :key="one.round.id" class="py-3 wrap-anywhere">
        <RouterLink :to="`/reviews/${one.round.id}/${employee}`" class="inline-block min-h-8 content-center font-bold underline underline-offset-4 hover:text-accent"><bdi>{{ one.round.name }}</bdi></RouterLink>
        <p class="flex flex-wrap gap-x-3 text-muted"><span>{{ t('reviews.period', { from: showDate(one.round.starts), to: showDate(one.round.ends) }) }}</span><span>{{ t('reviewRead.openSince', { at: showTime(one.openedAt) }) }}</span></p>
      </li>
    </ul>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
  </section>
</template>
