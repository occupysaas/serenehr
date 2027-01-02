<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import HoldDialog from './HoldDialog.vue'

// What stops deleting during a claim.
const { t } = useI18n()
type Hold = Schemas['RecordHold']
const holds = ref<Hold[]>([])
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
async function load() {
  const reply = await api.GET('/api/serenehr/1/records/holds').catch(() => undefined)
  holds.value = reply?.data?.holds ?? []
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
void load()
const groups = computed(() => [
  { title: t('holds.open'), none: t('holds.none'), list: holds.value.filter((h) => !h.endedAt) },
  { title: t('holds.ended'), none: '', list: holds.value.filter((h) => h.endedAt) },
])
const chosen = ref<Hold>()
const editing = ref(false)
const ending = ref(false)
function edit(hold?: Hold) {
  chosen.value = hold
  editing.value = true
}
function end(hold: Hold) {
  chosen.value = hold
  ending.value = true
}
</script>

<template>
  <PageHeader :title="t('holds.title')">
    <AppButton to="/records">{{ t('records.back') }}</AppButton>
    <AppButton v-if="state === 'done'" variant="primary" @click="edit()">{{ t('holds.add') }}</AppButton>
  </PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('records.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="state === 'loading'" />
  <div v-else class="max-w-4xl">
    <p class="mb-6 max-w-prose">{{ t('holds.text') }}</p>
    <template v-for="group in groups" :key="group.title">
      <section v-if="group.list.length || group.none" class="mb-8">
        <h2 class="mb-2 text-lg">{{ group.title }}</h2>
        <EmptyState v-if="!group.list.length" quiet :title="group.none" />
        <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="group.title">
          <li v-for="h in group.list" :key="h.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
            <div class="min-w-0 grow basis-60 wrap-anywhere">
              <p class="font-bold"><bdi>{{ h.name }}</bdi></p>
              <p v-if="h.reason" class="whitespace-pre-wrap"><bdi>{{ h.reason }}</bdi></p>
              <p>{{ h.everybody ? t('holds.everybody') : h.people.map((p) => p.name).join(', ') }}</p>
              <p class="text-sm text-muted">{{ t('holds.startedBy', { name: h.by ?? '', day: showTime(h.at) }) }}<template v-if="h.endedAt"> · {{ t('holds.endedBy', { name: h.endedBy ?? '', day: showTime(h.endedAt) }) }}</template></p>
            </div>
            <div v-if="!h.endedAt" class="flex flex-wrap gap-2">
              <AppButton :aria-label="t('people.editGroup', { group: h.name })" @click="edit(h)">{{ t('action.edit') }}</AppButton>
              <AppButton variant="danger" :aria-label="`${t('holds.end')}: ${h.name}`" @click="end(h)">{{ t('holds.end') }}</AppButton>
            </div>
          </li>
        </ul>
      </section>
    </template>
    <HoldDialog v-model:open="editing" :hold="chosen" @saved="load" />
    <RemoveDialog v-if="chosen" v-model:open="ending" :title="t('holds.endTitle', { name: chosen.name })" :text="t('holds.endText')" :action="t('holds.end')" :conflict="t('holds.over')"
      :remove="() => api.POST('/api/serenehr/1/records/holds/{id}/end', { params: { path: { id: chosen!.id } } })" @removed="load" />
  </div>
</template>
