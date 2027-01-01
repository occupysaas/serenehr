<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { fieldLabel, showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import RoundDialog from './RoundDialog.vue'
import RoundForm from './RoundForm.vue'

// `changed` is emitted when something may be different for the person too.
// The rounds of the company, for those who run them. The address says which one is open.
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const emit = defineEmits<{ changed: [] }>()
const page = ref(1)
const data = ref<Schemas['ReviewRoundPage']>()
const loading = ref(true)
let latest = 0
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) loading.value = true
  const reply = await api.GET('/api/serenehr/1/review-rounds', { params: { query: { page: page.value } } }).catch(() => undefined)
  if (mine !== latest) return
  if (reply?.data && !reply.data.rounds.length && page.value > 1) return void page.value--
  data.value = reply?.data
  loading.value = false
}
watch(page, () => load(), { immediate: true })
const adding = ref(false)
const chosen = computed(() => (typeof route.query.round === 'string' ? route.query.round : ''))
const show = (round?: string) => router.push({ query: { ...route.query, round } })
const showing = computed({ get: () => !!chosen.value, set: (open) => void (open || show()) })
// The dialog keeps its round while it closes.
const last = ref('')
watch(chosen, (id) => id && (last.value = id), { immediate: true })
function added(id: string) {
  void load(true)
  void show(id)
}
</script>

<template>
  <LoadingSpinner v-if="loading" />
  <EmptyState v-else-if="!data" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!data.manage" quiet :title="t('reviews.missing')" :text="data.missing.map((name) => fieldLabel(t, { name })).join(', ')" />
  <template v-else>
    <AppButton variant="primary" class="mb-4" @click="adding = true">{{ t('reviews.new') }}</AppButton>
    <EmptyState v-if="!data.rounds.length" quiet :title="t('reviews.noRounds')" :text="t('reviews.noRoundsText')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.rounds')">
      <li v-for="one in data.rounds" :key="one.id" class="py-3 wrap-anywhere">
        <div class="flex flex-wrap items-center gap-x-3">
          <button type="button" class="min-h-8 cursor-pointer text-start font-bold underline underline-offset-4 hover:text-accent" @click="show(one.id)"><bdi>{{ one.name }}</bdi></button>
          <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`reviewRound.${one.state}`) }}</span>
        </div>
        <p class="flex flex-wrap gap-x-3 text-muted">
          <span>{{ t('reviews.people', { n: one.people }, one.people) }}</span>
          <span v-if="one.state !== 'draft'">{{ t('reviews.progress', { done: one.done, all: one.duties }) }}</span>
          <span>{{ t('reviews.selfDue') }}: {{ showDate(one.selfDue) }}</span>
          <span>{{ t('reviews.managerDue') }}: {{ showDate(one.managerDue) }}</span>
        </p>
        <p v-if="one.decisions" class="font-bold text-accent">{{ t('reviews.decisions', { n: one.decisions }) }}</p>
      </li>
    </ul>
    <nav v-if="page > 1 || data.hasMore" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
    <RoundForm v-model:open="adding" @saved="added" />
    <RoundDialog v-if="last" v-model:open="showing" :id="last" @changed="load(true); emit('changed')" />
  </template>
</template>
