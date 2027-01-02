<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import DeleteDialog from './DeleteDialog.vue'
import { kindName, mayChoose, namesIn, needsReason, standingText, type Names, type Person, type Standing } from './records'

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

const may = (k: Standing) => mayChoose(k, person.value!) && (k.kind !== 'profile' || others.value.every((o) => mayChoose(o, person.value!)))
const others = computed(() => person.value?.kinds.filter((k) => k.kind !== 'profile' && k.count) ?? [])
// The profile goes last, so with everything that is left.
function choose(kind: string, on: boolean) {
  if (on && kind === 'profile') chosen.value = [...others.value.map((k) => k.kind), 'profile']
  else if (on) chosen.value = [...chosen.value, kind]
  else chosen.value = chosen.value.filter((one) => one !== kind && one !== 'profile')
}
const due = computed(() => person.value?.kinds.filter((k) => k.isDue && may(k)).map((k) => k.kind) ?? [])
const going = computed(() => {
  const p = person.value
  return p && chosen.value.length ? [{ id: p.id, name: p.name, seen: p.seen, kinds: p.kinds.map((k) => k.kind).filter((k) => chosen.value.includes(k)) }] : []
})
const stays = computed(() => person.value?.kinds.filter((k) => k.rows && !chosen.value.includes(k.kind)).map((k) => ({ kind: k.kind, why: standingText(t, k, person.value!) })) ?? [])
const early = computed(() => !!person.value?.kinds.some((k) => chosen.value.includes(k.kind) && needsReason(k, false)))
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

const moving = ref('')
const failed = ref(false)
async function confirm(file: string) {
  if (moving.value) return
  moving.value = file
  failed.value = false
  const reply = await api.POST('/api/serenehr/1/records/files/{id}/category', { params: { path: { id: file } } }).catch(() => undefined)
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
        <h2 class="grow text-lg">{{ t('records.kinds') }}</h2>
        <AppButton v-if="due.length" variant="danger" @click="start(due)">{{ t('records.deleteDue') }}</AppButton>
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
          <AppButton :aria-busy="moving === f.id" :aria-label="`${t('records.confirmMove')}: ${f.name}`" @click="confirm(f.id)">{{ t('records.confirmMove') }}</AppButton>
        </li>
      </ul>
      <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ t('error.connection') }}</p></div>
    </section>
    <DeleteDialog v-model:open="deleting" :people="going" :names="names" :action="person.settings.action" :stays="stays" :pass-on="person.passOn" :reason="early" @done="done" @changed="load(true)" />
  </div>
</template>
