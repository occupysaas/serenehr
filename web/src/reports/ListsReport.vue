<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useAddress } from './address'
import type { Choices } from './choices'
import ListDialog from './ListDialog.vue'
import ListResult from './ListResult.vue'
import SaveListDialog from './SaveListDialog.vue'

// Lists of people with chosen fields. The one that is open is in the address if it is saved.
// Other choices aren't: they can have names, and addresses end up in logs.
const { t, locale } = useI18n()
const { text, go } = useAddress()
type Saved = Schemas['SavedList']
const lists = ref<Saved[]>([])
const catalog = ref<Schemas['ReportFields']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
async function load() {
  const [all, fields] = await Promise.all([api.GET('/api/serenehr/1/reports/lists'), api.GET('/api/serenehr/1/reports/fields')]).catch(() => [])
  if (all?.data && fields?.data) {
    lists.value = all.data.lists
    catalog.value = fields.data
    state.value = 'done'
  } else state.value = 'failed'
}
void load()

const saved = computed(() => lists.value.find((l) => l.id === text('list')))
/** Choices that aren't saved. */
const draft = ref<Choices>()
watch(() => text('list'), () => (draft.value = undefined))
const choices = computed(() => draft.value ?? saved.value?.choices)

const choosing = ref(false)
const saving = ref(false)
const removing = ref(false)
const fresh = ref(false)
const usual: Choices = { fields: ['displayName'], who: 'working', day: '', filters: [], sort: 'displayName', down: false }
function choose(isNew: boolean) {
  fresh.value = isNew
  choosing.value = true
}
const failed = ref('')
const busy = ref(false)
watch(choices, () => (failed.value = ''))
async function exportList() {
  if (busy.value || !choices.value) return
  busy.value = true
  failed.value = ''
  const reply = await api.POST('/api/serenehr/1/reports/export', { body: { choices: choices.value, language: locale.value }, parseAs: 'blob' }).catch(() => undefined)
  busy.value = false
  if (!reply?.data) return void (failed.value = t(reply?.response.status === 413 ? 'reports.tooMany' : 'error.connection'))
  const link = document.createElement('a')
  link.href = URL.createObjectURL(reply.data as unknown as Blob)
  link.download = `${(saved.value?.name ?? t('reports.list')).replace(/[\\/:*?"<>|.]+/g, ' ').trim() || 'list'}.csv`
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 60_000)
}
async function kept(id: string) {
  await load()
  draft.value = undefined
  void go({ list: id })
}
async function removed() {
  await go({ list: '' })
  void load()
}
const size = 100
const page = ref(0)
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <template v-else-if="catalog">
    <template v-if="choices">
      <div class="mb-4"><AppButton @click="draft = undefined; go({ list: '' })">{{ t('reports.allLists') }}</AppButton></div>
      <div class="mb-2 flex flex-wrap items-center gap-2">
        <h2 class="min-w-0 grow text-xl tracking-normal normal-case wrap-anywhere"><bdi>{{ saved?.name ?? t('reports.newList') }}</bdi></h2>
        <AppButton @click="choose(false)">{{ t('reports.change') }}</AppButton>
        <AppButton v-if="draft || saved?.editable" @click="saving = true">{{ t(saved && !saved.editable ? 'reports.saveAsNew' : 'action.save') }}</AppButton>
        <AppButton v-if="saved?.editable" @click="removing = true">{{ t('action.remove') }}</AppButton>
        <AppButton variant="primary" :aria-busy="busy" @click="exportList">{{ busy ? t('state.loading') : t('reports.export') }}</AppButton>
      </div>
      <div role="alert"><p v-if="failed" class="mb-2 font-bold text-accent">{{ failed }}</p></div>
      <p v-if="draft && saved" class="mb-2 font-bold">{{ t('reports.unsaved') }}</p>
      <ListResult :choices="choices" :fields="catalog.fields" />
    </template>
    <EmptyState v-else-if="text('list')" :title="t('reports.noList')" :text="t('reports.noListText')"><AppButton @click="go({ list: '' })">{{ t('reports.allLists') }}</AppButton></EmptyState>
    <template v-else>
      <div class="mb-4"><AppButton variant="primary" @click="choose(true)">{{ t('reports.newList') }}</AppButton></div>
      <EmptyState v-if="!lists.length" quiet :title="t('reports.noLists')" :text="t('reports.noListsText')" />
      <template v-else>
        <ul :aria-label="t('reports.lists')" class="max-w-3xl divide-y divide-hair border-y border-hair">
          <li v-for="l in lists.slice(page * size, (page + 1) * size)" :key="l.id" class="flex min-h-14 flex-wrap items-center gap-x-4 py-2 wrap-anywhere">
            <RouterLink :to="{ path: '/reports', query: { tab: 'lists', list: l.id } }" class="grow py-2 font-bold text-accent underline"><bdi>{{ l.name }}</bdi></RouterLink>
            <span class="text-muted">{{ l.own ? t(l.shared ? 'reports.sharedByYou' : 'reports.private') : t('reports.sharedBy', { name: l.owner }) }}</span>
          </li>
        </ul>
        <nav v-if="lists.length > size" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
          <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
          <AppButton :disabled="(page + 1) * size >= lists.length" @click="page++">{{ t('pager.next') }}</AppButton>
        </nav>
      </template>
    </template>
    <ListDialog v-model:open="choosing" :title="t(fresh ? 'reports.newList' : 'reports.changeList')" :catalog="catalog" :choices="(!fresh && choices) || usual" @choose="draft = $event" />
    <SaveListDialog v-if="choices" v-model:open="saving" :saved="saved" :choices="choices" @saved="kept" />
    <RemoveDialog v-if="saved" v-model:open="removing" :title="t('reports.removeList')" :text="t('reports.removeText', { name: saved.name })" :remove="() => api.DELETE('/api/serenehr/1/reports/lists/{id}', { params: { path: { id: saved!.id } } })" @removed="removed" />
  </template>
</template>
