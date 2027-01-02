<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../../api/client'
import { focusError } from '../../app/focus'
import { useUnsaved } from '../../app/unsaved'
import { useSessionStore } from '../../stores/session'
import AppButton from '../../ui/AppButton.vue'
import EmptyState from '../../ui/EmptyState.vue'
import PageHeader from '../../ui/PageHeader.vue'
import ConnectStep from '../account/ConnectStep.vue'
import ReadStep from '../account/ReadStep.vue'
import { useAccount } from '../bamboohr'
import PagedList from '../PagedList.vue'
import { Stopped, type Progress } from '../patient'
import { send } from '../sending'
import CategoriesStep from './CategoriesStep.vue'
import { copyAll, readLists, type Ask, type Item, type Lists, type ListPlan } from './copying'
import CopyStep from './CopyStep.vue'
import { apart, unable, type Going, type Ours } from './files'
import OverviewStep from './OverviewStep.vue'

// Files from a BambooHR account whose people are here. Our server copies them one by one, and they
// never come to this page. It keeps the key until the last one is copied.
const { t, te } = useI18n()
const session = useSessionStore()
const administrator = computed(() => !!session.user?.administrator)
type Step = 'connect' | 'read' | 'categories' | 'overview' | 'copy' | 'done'
const step = ref<Step>('connect')
const titles: Record<Step, string> = { connect: 'bamboohr.connect', read: 'bamboohr.reading', categories: 'bamboohr.match', overview: 'filesImport.overview', copy: 'filesImport.copying', done: 'imports.done' }

const account = useAccount()
const { site, secret, siteError, keyError, why } = account
const ask: Ask = (route, body) => account.ask(`files/${route}`, body)
const busy = ref(false)
const failed = ref('')
const plan = shallowRef<ListPlan>()
const lists = shallowRef<Lists>()
const overview = shallowRef<Schemas['BambooHRFilesOverview']>()
const ours = shallowRef<Ours[]>([])
const going = ref<Record<string, Going>>({})
const progress = ref<Progress>({ done: 0, of: 1 })
const working = ref(false)
const stopped = ref('')
/** Those that are copied, in the order of the list. */
const files = shallowRef<Item[]>([])
const result = shallowRef<{ copied: number; failed: { id: string; reason: string }[] }>()
/** Copied in earlier goes, which are in the list of imports already. */
let told = 0

/** Only those with files, that nobody was asked about before. */
const open = computed(() => lists.value?.categories.filter((c) => !overview.value?.categories[c.id]) ?? [])
const steps = computed<Step[]>(() => ['connect', 'read', ...(!lists.value || asked.value ? ['categories' as const] : []), 'overview', 'copy'])
const asked = ref(false)

useUnsaved(() => step.value !== 'done' && !nothing.value && (!!secret.value || !!plan.value))
const title = useTemplateRef<HTMLElement>('title')
watch(step, async () => {
  failed.value = ''
  await nextTick()
  title.value?.focus()
})

async function connect() {
  if (busy.value) return
  // Another key, for what was begun.
  if (files.value.length) return void copy()
  if (plan.value?.done) return void read()
  busy.value = true
  failed.value = ''
  const reply = await api.GET('/api/serenehr/1/imports/bamboohr/parts', { params: { query: { site: site.value } } }).catch(() => undefined)
  busy.value = false
  if (reply?.data?.people.length) {
    plan.value = { people: reply.data.people }
    return void read()
  }
  if (reply?.response.status === 400) siteError.value = t('bamboohr.wrongSite')
  else if (reply?.data) siteError.value = t('awayImport.nobody')
  else failed.value = t('error.connection')
  void focusError(document.querySelector<HTMLElement>('main'))
}
watch(site, () => {
  // Nothing of one account goes on with another.
  plan.value = lists.value = overview.value = undefined
  files.value = []
  going.value = {}
  told = 0
})

/** Another key is needed. What is done stays. */
async function refused(reason: string) {
  secret.value = ''
  step.value = 'connect'
  await nextTick()
  keyError.value = why(reason)
}
async function read() {
  if (working.value) return
  if (!secret.value) return void (step.value = 'connect')
  const signal = account.begin()
  step.value = 'read'
  working.value = true
  stopped.value = ''
  try {
    lists.value = await readLists(ask, plan.value!, (p) => (progress.value = p), signal)
    await compare()
  } catch (e) {
    const reason = e instanceof Stopped ? e.reason : ''
    if (reason === 'key') await refused(reason)
    else stopped.value = why(reason)
  } finally {
    working.value = false
  }
}
async function compare() {
  const [about, mine] = await Promise.all([
    api.POST('/api/serenehr/1/imports/bamboohr/files/overview', { body: { site: site.value, files: lists.value!.files.map(({ id, size, category, person }) => ({ id, size, category, person })) } }).catch(() => undefined),
    api.GET('/api/serenehr/1/file-categories').catch(() => undefined),
  ])
  if (!about?.data || !mine?.data) return void (stopped.value = t('error.connection'))
  overview.value = about.data
  ours.value = mine.data.categories
  const same = (name: string) => ours.value.find((o) => !o.archived && o.name.toLowerCase() === name.trim().toLowerCase())?.id
  going.value = Object.fromEntries(open.value.map((c) => [c.id, going.value[c.id] ?? { to: same(c.name) ?? 'new', medical: '' }]))
  asked.value = open.value.length > 0
  step.value = asked.value ? 'categories' : 'overview'
}

/** Which files come, with what was chosen. The choices are only noted when copying begins. */
const goes = (f: Item) => !!overview.value?.categories[f.category] || !!going.value[f.category]?.to
const fresh = computed(() => {
  const known = new Set(overview.value?.known)
  return lists.value?.files.filter((f) => goes(f) && !known.has(f.id)) ?? []
})
const able = computed(() => fresh.value.filter((f) => !unable(f)))
/** There is nothing to copy, so the key isn't needed anymore. */
const nothing = computed(() => step.value === 'overview' && !able.value.length)
watch(nothing, (now) => now && (secret.value = ''))
/** Where the files of each category go, also as said in an earlier run or by somebody else. */
const where = computed(() => lists.value?.categories.flatMap((c) => {
  const to = overview.value?.categories[c.id] ?? going.value[c.id]?.to
  if (!to) return []
  const mine = ours.value.find((o) => o.id === to)
  const medical = mine ? mine.isMedical : going.value[c.id]?.medical === 'yes'
  return `${apart(c.name || `#${c.id}`, mine?.name ?? c.name)}${medical ? ` · ${t('files.medicalBadge')}` : ''}`
}) ?? [])
const line = (f: Item, reason = '') => `${apart(overview.value?.people[f.person] ?? `#${f.person}`, f.name)}${reason ? ` · ${t(te(`filesProblem.${reason}`) ? `filesProblem.${reason}` : 'filesProblem.other')}` : ''}`
const cant = computed(() => fresh.value.filter(unable).map((f) => line(f, unable(f))))
const changed = computed(() => {
  const ids = new Set(overview.value?.changed)
  return lists.value?.files.filter((f) => ids.has(f.id)).map((f) => line(f)) ?? []
})

async function start() {
  if (busy.value) return
  // What is shown now, whatever changes while it is saved.
  const chosen = able.value
  const categories = Object.fromEntries(open.value.filter((c) => going.value[c.id]?.to).map((c) => [c.id, { to: going.value[c.id]!.to, name: c.name, medical: going.value[c.id]!.medical === 'yes' }]))
  if (Object.keys(categories).length) {
    busy.value = true
    const { data, fields, message } = await send(() => api.POST('/api/serenehr/1/imports/bamboohr/files/categories', { body: { site: site.value, categories } }))
    if (fields.reason === 'answered') {
      // Everything is compared again, so that the other answer is seen before anything is copied.
      await compare()
      await nextTick()
      failed.value = t(stopped.value ? 'error.connection' : 'filesImport.answered')
    }
    busy.value = false
    if (fields.reason === 'answered') return
    if (!data) return void (failed.value = t(fields.categories ? 'filesImport.wrongCategory' : message))
    overview.value = { ...overview.value!, categories: data.categories }
  }
  files.value = chosen
  await copy()
}
async function copy() {
  if (working.value) return
  if (!secret.value) return void (step.value = 'connect')
  const signal = account.begin()
  step.value = 'copy'
  working.value = true
  stopped.value = ''
  try {
    result.value = await copyAll(ask, files.value, (p) => (progress.value = p), signal)
    const now = result.value.copied - told
    told = result.value.copied
    // The list of imports isn't worth an error.
    await api.POST('/api/serenehr/1/imports/bamboohr/files/done', { body: { site: site.value, copied: now, leftOut: result.value.failed.length + cant.value.length } }).catch(() => undefined)
    if (!result.value.failed.length) secret.value = ''
    step.value = 'done'
  } catch (e) {
    const reason = e instanceof Stopped ? e.reason : ''
    if (reason === 'key') await refused(reason)
    else stopped.value = reason === 'stopped' ? t('filesImport.stopped') : why(reason)
  } finally {
    working.value = false
  }
}
/** Copied in another tab meanwhile. */
const already = computed(() => (result.value ? files.value.filter((f) => f.state === 'known').length : 0))
const lost = computed(() => {
  const reasons = new Map(result.value?.failed.map((f) => [f.id, f.reason]))
  return [...files.value.filter((f) => reasons.has(f.id)).map((f) => line(f, reasons.get(f.id))), ...cant.value]
})
function back() {
  const before: Record<Step, Step> = { connect: 'connect', read: 'connect', categories: 'connect', overview: 'categories', copy: 'copy', done: 'done' }
  step.value = before[step.value]
}
function again() {
  plan.value = lists.value = overview.value = result.value = undefined
  files.value = []
  going.value = {}
  secret.value = ''
  told = 0
  step.value = 'connect'
}
</script>

<template>
  <PageHeader :title="t('bamboohrPart.files')" />
  <EmptyState v-if="!administrator" :title="t('imports.noAccess')" :text="t('bamboohrPart.noFiles')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <section v-else>
    <p v-if="step !== 'done'" class="text-muted">{{ t('imports.step', { n: steps.indexOf(step) + 1, of: steps.length }) }}</p>
    <h2 ref="title" tabindex="-1" class="mb-4 text-xl outline-none">{{ t(titles[step]) }}</h2>
    <div role="alert"><p v-if="failed" class="mb-4 max-w-prose font-bold text-accent">{{ failed }}</p></div>
    <p v-if="busy && step !== 'connect'" role="status" class="mb-4 text-muted">{{ t('imports.working') }}</p>
    <template v-if="step === 'connect'">
      <p class="mb-4 max-w-xl">{{ t('filesImport.key') }}</p>
      <ConnectStep v-model:site="site" v-model:secret="secret" :busy="busy" :site-error="siteError" :key-error="keyError" @next="connect" />
    </template>
    <ReadStep v-else-if="step === 'read'" :progress="progress" :reading="working" :problem="stopped" @stop="account.stop()" @go="read" @back="back" />
    <CategoriesStep v-else-if="step === 'categories' && lists" v-model="going" :categories="open" :files="lists.files" :ours="ours" :busy="busy" @next="step = 'overview'" />
    <OverviewStep v-else-if="step === 'overview' && lists && overview" :files="able" :unable="cant" :changed="changed" :where="where" :overview="overview" :hidden="lists.hidden" :asked="asked" :busy="busy" @back="back" @copy="start" @again="again" />
    <CopyStep v-else-if="step === 'copy'" :progress="progress" :copying="working" :problem="stopped" @stop="account.stop()" @go="copy" />
    <template v-else-if="step === 'done' && result">
      <p class="mb-4 text-lg font-bold">{{ t('filesImport.copied', { n: result.copied }, result.copied) }}</p>
      <p v-if="already" class="mb-4 max-w-prose">{{ t('filesImport.here', { n: already }, already) }}</p>
      <p v-if="!result.failed.length" class="mb-4 max-w-prose rounded border border-rule p-3 font-bold">{{ t('filesImport.deleteKey') }}</p>
      <PagedList :title="t('filesImport.notCopied')" :items="lost" />
      <div class="flex flex-wrap gap-2">
        <AppButton v-if="result.failed.length" variant="primary" @click="copy">{{ t('filesImport.tryAgain') }}</AppButton>
        <AppButton @click="again">{{ t('bamboohr.again') }}</AppButton>
        <AppButton to="/people/import/bamboohr">{{ t('bamboohr.otherParts') }}</AppButton>
      </div>
    </template>
  </section>
</template>
