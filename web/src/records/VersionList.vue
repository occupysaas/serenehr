<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'
import { sourceKey } from './records'

// What was there before changes, of somebody on hold. Looking at it is in the log, so it isn't
// loaded before somebody asks.
const props = defineProps<{ person: string }>()
const { t } = useI18n()
type Version = Schemas['RecordVersions']['versions'][number]
const shown = ref(false)
const list = useCursorList<Version>(async (before) => {
  const reply = await api.GET('/api/serenehr/1/records/people/{id}/versions', { params: { path: { id: props.person }, query: { before } } })
  const all = reply.data?.versions
  return all && { results: all, _links: reply.data!.more ? { next: `/?cursor=${all.at(-1)!.id}` } : {} }
}, () => document.querySelector<HTMLElement>('#versions'))
function show() {
  shown.value = true
  void list.restart()
}
const source = (v: Version) => t(sourceKey(v.source))
const values = (v: Version) => Object.entries(v.was).filter(([, value]) => value !== null && value !== '').map(([name, value]) => [name, typeof value === 'object' ? JSON.stringify(value) : String(value)] as const)
</script>

<template>
  <section class="mb-8">
    <div class="mb-2 flex flex-wrap items-center gap-2">
      <h2 id="versions" tabindex="-1" class="grow text-lg">{{ t('versions.title') }}</h2>
      <AppButton v-if="!shown" @click="show">{{ t('versions.show') }}</AppButton>
      <AppButton v-else-if="list.items.length" :href="`/api/serenehr/1/records/people/${person}/versions?format=json`" download>{{ t('deleted.file') }}</AppButton>
    </div>
    <p class="mb-2 max-w-prose text-muted">{{ t('versions.text') }}</p>
    <template v-if="shown">
      <LoadingSpinner v-if="list.state === 'loading'" />
      <EmptyState v-else-if="list.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
      <EmptyState v-else-if="!list.items.length" quiet :title="t('versions.none')" />
      <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('versions.title')">
        <li v-for="v in list.items" :key="v.id" class="py-2">
          <details class="wrap-anywhere">
            <summary class="min-h-8 cursor-pointer"><span class="font-bold">{{ t(v.removed ? 'versions.removed' : 'versions.changed', { what: source(v) }) }}</span> <span class="text-sm text-muted"><bdi>{{ v.by }}</bdi> · {{ showTime(v.at) }}</span></summary>
            <dl class="grid gap-x-4 ps-4 text-sm sm:grid-cols-[minmax(8rem,auto)_1fr]"><template v-for="[name, value] in values(v)" :key="name"><dt class="text-muted" dir="ltr">{{ name }}</dt><dd><bdi class="whitespace-pre-wrap">{{ value }}</bdi></dd></template></dl>
          </details>
        </li>
      </ul>
      <ListPager :list="list" />
    </template>
  </section>
</template>
