<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate, showTime } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import { useCursorList } from '../ui/cursorList'
import { kindName, namesIn, type Names } from './records'

// What was deleted. It has numbers and no names.
const { t } = useI18n()
type Deletion = Schemas['RecordsDeleted']['deleted'][number]
const names = ref<Names>({})
const hidden = ref(false)
const list = useCursorList<Deletion>(async (before) => {
  const reply = await api.GET('/api/serenehr/1/records/deleted', { params: { query: { before } } })
  hidden.value = reply.response.status === 403
  const all = reply.data?.deleted
  return all && { results: all, _links: reply.data!.more ? { next: `/?cursor=${all.at(-1)!.id}` } : {} }
})
void list.restart()
void api.GET('/api/serenehr/1/records/rules').then((reply) => (names.value = namesIn(reply.data)), () => undefined)
const chosen = ref<Deletion>()
const asking = ref(false)
function allow(one: Deletion) {
  chosen.value = one
  asking.value = true
}
</script>

<template>
  <PageHeader :title="t('deleted.title')">
    <AppButton to="/records">{{ t('records.back') }}</AppButton>
    <AppButton v-if="list.items.length" href="/api/serenehr/1/records/deleted?format=csv" download>{{ t('deleted.file') }}</AppButton>
  </PageHeader>
  <EmptyState v-if="hidden" :title="t('records.hidden')" :text="t('directory.hiddenText')" />
  <div v-else class="max-w-4xl">
    <p class="mb-6 max-w-prose">{{ t('deleted.text') }}</p>
    <LoadingSpinner v-if="list.state === 'loading'" />
    <EmptyState v-else-if="list.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!list.items.length" quiet :title="t('deleted.none')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('deleted.title')">
      <li v-for="d in list.items" :key="d.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-60 wrap-anywhere">
          <p class="font-bold">{{ t('deleted.number', { id: d.employee }) }}<template v-if="d.sources.length"> · {{ t('deleted.source', { id: d.sources.join(', ') }) }}</template></p>
          <p>{{ d.whole ? t(d.action === 'redact' ? 'deleted.nameless' : 'records.everything') : d.kinds.map((k) => kindName(t, k, names)).join(', ') }}</p>
          <p v-if="d.reason" class="whitespace-pre-wrap">{{ t('copy.reason') }}: <bdi>{{ d.reason }}</bdi></p>
          <p class="text-sm text-muted"><bdi>{{ d.by }}</bdi> · {{ showTime(d.at) }}</p>
          <p v-if="d.allowed" class="text-sm text-muted">{{ t('deleted.allowed', { day: showDate(d.allowed.slice(0, 10)) }) }}</p>
        </div>
        <AppButton v-if="d.sources.length && !d.allowed" :aria-label="`${t('deleted.allow')}: ${t('deleted.number', { id: d.employee })}`" @click="allow(d)">{{ t('deleted.allow') }}</AppButton>
      </li>
    </ul>
    <ListPager :list="list" />
    <RemoveDialog v-if="chosen" v-model:open="asking" :title="t('deleted.allowTitle')" :text="t('deleted.allowText')" :action="t('deleted.allow')"
      :remove="() => api.POST('/api/serenehr/1/records/deleted/{id}/allow', { params: { path: { id: chosen!.id } } })" @removed="list.reload()" />
  </div>
</template>
