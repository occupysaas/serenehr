<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Choice } from '../ui/search'
import DeleteDialog from './DeleteDialog.vue'
import LogDialog from './LogDialog.vue'
import PresetChoice from './PresetChoice.vue'
import RequestDialog from './RequestDialog.vue'
import { anyone } from './people'
import { askedFor, kindName, namesIn, today, type Names } from './records'
import { useRouter } from 'vue-router'

// What is due to be deleted. Nothing goes by itself.
const { t } = useI18n()
const router = useRouter()
const data = ref<Schemas['Records']>()
const names = ref<Names>({})
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
const page = ref(1)
const perPage = 50
let latest = 0
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) state.value = 'loading'
  const [reply, rules] = await Promise.all([api.GET('/api/serenehr/1/records', { params: { query: { page: page.value } } }), api.GET('/api/serenehr/1/records/rules')]).catch(() => [])
  if (mine !== latest) return
  // The last person of a page can be gone.
  if (reply?.data && !reply.data.due.length && page.value > 1) return void page.value--
  data.value = reply?.data
  names.value = namesIn(rules?.data)
  chosen.value = chosen.value.filter((id) => data.value?.due.some((p) => p.id === id))
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
const chosen = ref<string[]>([])
watch(page, () => {
  chosen.value = []
  void load()
}, { immediate: true })
const choose = (id: string, on: boolean) => (chosen.value = on ? [...chosen.value, id] : chosen.value.filter((one) => one !== id))
const all = computed({
  get: () => !!data.value?.due.length && chosen.value.length === data.value.due.length,
  set: (on) => (chosen.value = on ? data.value!.due.map((p) => p.id) : []),
})
const going = computed(() => data.value?.due.filter((p) => chosen.value.includes(p.id)) ?? [])
const deleting = ref(false)
const asking = ref(false)
const cleaning = ref(false)
const person = ref('')
const go = (one: Choice) => one.value && void router.push(`/records/people/${one.value}`)
const shown = (kinds: string[]) => kinds.filter((k) => k !== 'profile').map((k) => kindName(t, k, names.value)).join(', ')
</script>

<template>
  <PageHeader :title="t('records.title')">
    <template v-if="data?.confirmed">
      <AppButton to="/records/rules">{{ t('records.rules') }}</AppButton>
      <AppButton to="/records/holds">{{ t('holds.title') }}</AppButton>
      <AppButton to="/records/deleted">{{ t('deleted.title') }}</AppButton>
    </template>
  </PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('records.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="state === 'loading' || !data" />
  <PresetChoice v-else-if="!data.confirmed" />
  <div v-else class="max-w-4xl">
    <p class="mb-6 max-w-prose text-muted">{{ t('records.text') }}</p>
    <div class="max-w-md"><FormField :label="t('records.find')" :hint="t('records.findHint')"><SearchInput v-model="person" :search="anyone" people @choose="go" /></FormField></div>
    <section class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-4">
        <h2 class="grow text-lg">{{ t('recordsRequest.title') }}</h2>
        <AppButton @click="asking = true">{{ t('recordsRequest.add') }}</AppButton>
      </div>
      <EmptyState v-if="!data.requests.length" quiet :title="t('recordsRequest.none')" />
      <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('recordsRequest.title')">
        <li v-for="q in data.requests" :key="q.id" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-2">
          <div class="min-w-0 grow basis-60 wrap-anywhere">
            <p class="font-bold"><bdi>{{ q.name }}</bdi></p>
            <p class="text-muted">{{ t(askedFor(q)) }}</p>
            <p :class="q.answerBy <= today() ? 'font-bold text-accent' : 'text-muted'">{{ t('recordsRequest.answerBy', { day: showDate(q.answerBy) }) }}</p>
          </div>
          <AppButton :to="`/records/people/${q.person}`" :aria-label="t('records.lookAt', { name: q.name })">{{ t('records.look') }}</AppButton>
        </li>
      </ul>
    </section>
    <section class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-4">
        <h2 class="grow text-lg">{{ t('records.due', { n: data.dueCount }, data.dueCount) }}</h2>
        <AppButton v-if="data.due.length" variant="danger" :disabled="!going.length" @click="deleting = true">{{ t('records.deleteDue') }}</AppButton>
      </div>
      <EmptyState v-if="!data.due.length" quiet :title="t('records.nothingDue')" />
      <template v-else>
        <CheckBox v-model="all" :label="t('records.all')" />
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('records.dueList')">
          <li v-for="p in data.due" :key="p.id" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-2">
            <div class="min-w-0 grow basis-60">
              <CheckBox :model-value="chosen.includes(p.id)" :label="p.name" @update:model-value="choose(p.id, $event)"><bdi>{{ p.name }}</bdi></CheckBox>
              <p class="ps-8 text-muted wrap-anywhere">{{ t('records.leftOn', { day: showDate(p.left) }) }} · {{ p.everything ? t('records.everything') : shown(p.kinds) }}</p>
            </div>
            <AppButton :to="`/records/people/${p.id}`" :aria-label="t('records.lookAt', { name: p.name })">{{ t('records.look') }}</AppButton>
          </li>
        </ul>
        <nav v-if="data.dueCount > perPage" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
          <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
          <AppButton :disabled="page * perPage >= data.dueCount" @click="page++">{{ t('pager.next') }}</AppButton>
        </nav>
      </template>
    </section>
    <section v-if="data.held" class="mb-8">
      <h2 class="mb-2 text-lg">{{ t('records.held', { n: data.held }, data.held) }}</h2>
      <p class="max-w-prose text-muted">{{ t('records.heldText') }}</p>
    </section>
    <section v-if="data.logDue" class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-4">
        <h2 class="grow text-lg">{{ t('recordKind.log') }}</h2>
        <AppButton variant="danger" @click="cleaning = true">{{ t('recordsLog.delete') }}</AppButton>
      </div>
      <p>{{ t('recordsLog.old', { n: data.logDue, day: showDate(data.logBefore) }, data.logDue) }}</p>
    </section>
    <RequestDialog v-model:open="asking" @saved="router.push(`/records/people/${$event}`)" />
    <LogDialog v-model:open="cleaning" :count="data.logDue" :before="data.logBefore" :seen="data.logSeen" @changed="load(true)" />
    <DeleteDialog v-model:open="deleting" :people="going" :names="names" :action="data.settings.action" @done="load(true)" @changed="load(true)" />
  </div>
</template>
