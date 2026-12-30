<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { choiceName, showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

const props = defineProps<{ kind: 'joiners' | 'leavers'; from: string; to: string }>()
const { t } = useI18n()
const data = ref<Schemas['Moves']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
const page = ref(1)
let latest = 0
async function load() {
  const mine = ++latest
  state.value = 'loading'
  const params = { query: { from: props.from, to: props.to, page: page.value } }
  const reply = await (props.kind === 'joiners' ? api.GET('/api/serenehr/1/reports/joiners', { params }) : api.GET('/api/serenehr/1/reports/leavers', { params })).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  state.value = reply?.data ? 'done' : 'failed'
}
watch(() => [props.from, props.to], () => {
  page.value = 1
  void load()
}, { immediate: true })
function turn(by: number) {
  page.value += by
  void load()
}
const title = computed(() => t(`reports.${props.kind}`))
</script>

<template>
  <section class="min-w-0">
    <h2 class="mb-2 text-lg">{{ title }}</h2>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="data">
      <p class="mb-2 text-muted">{{ t('reports.people', { n: data.count }, data.count) }}<template v-if="data.leftOut"> · {{ t('reports.notCounted', { n: data.leftOut }, data.leftOut) }}</template></p>
      <ul v-if="data.people.length" :aria-label="title" class="divide-y divide-hair border-y border-hair">
        <li v-for="p in data.people" :key="p.id + p.day" class="py-2 wrap-anywhere">
          <span class="flex flex-wrap items-center gap-x-4">
            <RouterLink :to="`/people?employee=${p.id}`" class="grow py-2 font-bold text-accent underline"><bdi>{{ p.name ?? t('people.employee') }}</bdi></RouterLink>
            <span>{{ showDate(p.day) }}</span>
          </span>
          <span v-if="p.type || p.reason" class="block text-muted"><bdi>{{ [p.type && choiceName(t, p.type), p.reason].filter(Boolean).join(' · ') }}</bdi></span>
        </li>
      </ul>
      <nav v-if="page > 1 || data.hasMore" :aria-label="`${t('pager.label')}: ${title}`" class="mt-6 flex gap-2">
        <AppButton :disabled="page === 1" @click="turn(-1)">{{ t('pager.previous') }}</AppButton>
        <AppButton :disabled="!data.hasMore" @click="turn(1)">{{ t('pager.next') }}</AppButton>
      </nav>
    </template>
  </section>
</template>
