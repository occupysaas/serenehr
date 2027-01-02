<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import CopyDialog from './CopyDialog.vue'
import DeleteDialog from './DeleteDialog.vue'
import ExtendDialog from './ExtendDialog.vue'
import RequestDialog from './RequestDialog.vue'
import VersionList from './VersionList.vue'
import { askedFor, deletionAsked, kindName, mayChoose, namesIn, needsReason, standingText, type Names, type Person, today, type Standing } from './records'

// All kinds of records about somebody: how much there is, until when, and why.
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const id = computed(() => String(route.params.id))
const person = ref<Person>()
const names = ref<Names>({})
const state = ref<'loading' | 'failed' | 'hidden' | 'gone' | 'done'>('loading')
const chosen = ref<string[]>([])
let latest = 0
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) state.value = 'loading'
  const [reply, rules] = await Promise.all([api.GET('/api/serenehr/1/records/people/{id}', { params: { path: { id: id.value } } }), api.GET('/api/serenehr/1/records/rules')]).catch(() => [])
  if (mine !== latest) return
  person.value = reply?.data
  names.value = namesIn(rules?.data)
  const status = reply?.response.status
  state.value = reply?.data ? 'done' : status === 403 ? 'hidden' : status === 404 ? 'gone' : 'failed'
  chosen.value = person.value?.kinds.filter((k) => chosen.value.includes(k.kind) && may(k)).map((k) => k.kind) ?? []
}
watch(id, () => {
  chosen.value = []
  void load()
}, { immediate: true })

// With an open request to delete, more can go.
const asked = computed(() => (person.value && deletionAsked(person.value)))
const may = (k: Standing) => mayChoose(k, person.value!, !!asked.value) && (k.kind !== 'profile' || others.value.every((o) => mayChoose(o, person.value!, !!asked.value)))
const others = computed(() => person.value?.kinds.filter((k) => k.kind !== 'profile' && k.count) ?? [])
// The profile goes last, so with everything that is left.
function choose(kind: string, on: boolean) {
  if (on && kind === 'profile') chosen.value = [...others.value.map((k) => k.kind), 'profile']
  else if (on) chosen.value = [...chosen.value, kind]
  else chosen.value = chosen.value.filter((one) => one !== kind && one !== 'profile')
}
const due = computed(() => person.value?.kinds.filter((k) => k.isDue && may(k)).map((k) => k.kind) ?? [])
const wanted = computed(() => (asked.value ? person.value!.kinds.filter((k) => may(k) && !needsReason(k, true)).map((k) => k.kind) : []))
const going = computed(() => {
  const p = person.value
  return p && chosen.value.length ? [{ id: p.id, name: p.name, seen: p.seen, kinds: p.kinds.map((k) => k.kind).filter((k) => chosen.value.includes(k)) }] : []
})
const stays = computed(() => person.value?.kinds.filter((k) => k.rows && !chosen.value.includes(k.kind)).map((k) => ({ kind: k.kind, why: standingText(t, k, person.value!) })) ?? [])
const early = computed(() => !!person.value?.kinds.some((k) => chosen.value.includes(k.kind) && needsReason(k, !!asked.value)))
const deleting = ref(false)
function start(kinds = chosen.value) {
  chosen.value = [...kinds]
  deleting.value = true
}
function done(whole: boolean) {
  chosen.value = []
  if (whole) void router.push('/records')
  else void load(true)
}

const copying = ref(false)
const asking = ref(false)
const extending = ref(false)
const closing = ref(false)
const request = ref<Schemas['RecordsRequest']>()
function extend(one: Schemas['RecordsRequest']) {
  request.value = one
  extending.value = true
}
function close(one: Schemas['RecordsRequest']) {
  request.value = one
  closing.value = true
}

const moving = ref('')
const failed = ref(false)
async function confirm(file: Person['moved'][number]) {
  if (moving.value) return
  moving.value = file.id
  failed.value = false
  const reply = await api.POST('/api/serenehr/1/records/files/{id}/category', { params: { path: { id: file.id } }, body: { category: file.category, earlier: file.earlier } }).catch(() => undefined)
  failed.value = !reply?.response.ok
  await load(true)
  moving.value = ''
}
</script>

<template>
  <PageHeader :title="person?.name ?? t('records.title')" :plain="!!person"><AppButton to="/records">{{ t('records.back') }}</AppButton></PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('records.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'gone'" :title="t('records.gone')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="state === 'loading' || !person" />
  <div v-else class="max-w-4xl">
    <div class="mb-6 grid max-w-prose gap-2">
      <p>{{ person.redacted ? t('records.isRedacted') : person.left ? t('records.leftOn', { day: showDate(person.left) }) : t('records.worksHere') }}</p>
      <p v-if="person.held" class="font-bold text-accent">{{ t('records.isHeld') }}</p>
      <p v-if="!person.confirmed" class="font-bold text-accent">{{ t('recordsRefused.rules') }}</p>
      <p v-if="person.settings.action === 'redact' && !person.redacted">{{ t('recordsDelete.redact') }}</p>
    </div>
    <section class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-2">
        <h2 class="grow text-lg">{{ t('recordsRequest.title') }}</h2>
        <AppButton @click="copying = true">{{ t('recordsCopy.make') }}</AppButton>
        <AppButton @click="asking = true">{{ t('recordsRequest.add') }}</AppButton>
      </div>
      <EmptyState v-if="!person.requests.length" quiet :title="t('recordsRequest.none')" />
      <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('recordsRequest.title')">
        <li v-for="q in person.requests" :key="q.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-2">
          <div class="min-w-0 grow basis-60 wrap-anywhere">
            <p class="font-bold">{{ t(askedFor(q)) }}</p>
            <p class="text-muted">{{ t('recordsRequest.asked', { day: showDate(q.askedOn) }) }}</p>
            <p v-if="q.closed" class="text-muted">{{ t('recordsRequest.closed') }}</p>
            <p v-else :class="q.answerBy <= today() ? 'font-bold text-accent' : ''">{{ t('recordsRequest.answerBy', { day: showDate(q.answerBy) }) }}</p>
            <p v-if="q.extension" class="text-muted">{{ t('recordsRequest.moved') }} <bdi>{{ q.extension }}</bdi></p>
          </div>
          <div v-if="!q.closed" class="flex flex-wrap gap-2">
            <AppButton v-if="!q.extendedTo" @click="extend(q)">{{ t('recordsRequest.extend') }}</AppButton>
            <AppButton @click="close(q)">{{ t('recordsRequest.close') }}</AppButton>
          </div>
        </li>
      </ul>
      <p v-if="asked" class="max-w-prose pt-2">{{ t(person.left ? 'recordsRequest.mayGo' : 'recordsRequest.mayGoHere') }}</p>
    </section>
    <section class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-2">
        <h2 class="grow text-lg">{{ t('records.kinds') }}</h2>
        <AppButton v-if="wanted.length" variant="danger" @click="start(wanted)">{{ t('recordsRequest.deleteAsked') }}</AppButton>
        <AppButton v-else-if="due.length" variant="danger" @click="start(due)">{{ t('records.deleteDue') }}</AppButton>
        <AppButton v-if="chosen.length" variant="danger" @click="start()">{{ t('records.deleteChosen') }}</AppButton>
      </div>
      <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('records.kinds')">
        <li v-for="k in person.kinds" :key="k.kind" class="py-2">
          <CheckBox v-if="may(k)" :model-value="chosen.includes(k.kind)" :label="kindName(t, k.kind, names)" :hint="standingText(t, k, person)" @update:model-value="choose(k.kind, $event)">{{ kindName(t, k.kind, names) }}<template v-if="k.kind !== 'profile'"> ({{ k.rows }})</template></CheckBox>
          <div v-else class="py-2 ps-8 wrap-anywhere">
            <p class="font-bold">{{ kindName(t, k.kind, names) }}<template v-if="k.kind !== 'profile'"> ({{ k.rows }})</template></p>
            <p class="text-sm text-muted">{{ standingText(t, k, person) }}</p>
          </div>
        </li>
      </ul>
    </section>
    <section v-if="person.moved.length" class="mb-8">
      <h2 class="mb-2 text-lg">{{ t('records.moved') }}</h2>
      <p class="mb-2 max-w-prose text-muted">{{ t('records.movedText') }}</p>
      <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('records.moved')">
        <li v-for="f in person.moved" :key="f.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-2">
          <div class="min-w-0 grow basis-60 wrap-anywhere">
            <p class="font-bold"><bdi>{{ f.name }}</bdi></p>
            <p class="text-sm text-muted">{{ t('records.movedFrom', { from: f.earlier.map((c) => names[`file:${c}`] ?? `#${c}`).join(', '), to: names[`file:${f.category}`] ?? `#${f.category}` }) }}</p>
          </div>
          <AppButton :aria-busy="moving === f.id" :aria-label="`${t('records.confirmMove')}: ${f.name}`" @click="confirm(f)">{{ t('records.confirmMove') }}</AppButton>
        </li>
      </ul>
      <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ t('error.connection') }}</p></div>
    </section>
    <VersionList v-if="person.held" :key="person.id" :person="person.id" />
    <CopyDialog v-model:open="copying" :person="person" />
    <RequestDialog v-model:open="asking" :person="person" @saved="load(true)" />
    <template v-if="request">
      <ExtendDialog v-model:open="extending" :request="request" @saved="load(true)" />
      <RemoveDialog v-model:open="closing" :title="t('recordsRequest.closeTitle')" :text="t('recordsRequest.closeText')" :action="t('recordsRequest.close')" :conflict="t('recordsRequest.over')"
        :remove="() => api.POST('/api/serenehr/1/records/requests/{id}/close', { params: { path: { id: request!.id } } })" @removed="load(true)" />
    </template>
    <DeleteDialog v-model:open="deleting" :people="going" :names="names" :action="person.settings.action" :stays="stays" :pass-on="person.passOn" :reason="early" :request="asked?.id" @done="done" @changed="load(true)" />
  </div>
</template>
