<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client'
import { focusError } from '../../app/focus'
import { useUnsaved } from '../../app/unsaved'
import { useSessionStore } from '../../stores/session'
import AppButton from '../../ui/AppButton.vue'
import EmptyState from '../../ui/EmptyState.vue'
import PageHeader from '../../ui/PageHeader.vue'
import type { Result, Unclear, Values } from '../imports'
import PreviewStep from '../PreviewStep.vue'
import { send } from '../sending'
import ValuesStep from '../ValuesStep.vue'
import { firstTicks, infoOf, planFor, type Choices, type Layout, type Report } from './account'
import ConnectStep from './ConnectStep.vue'
import MatchStep from './MatchStep.vue'
import ReadStep from './ReadStep.vue'
import { read, Stopped, type Ask, type Plan, type Progress, type Snapshot } from './reading'
import ReportStep from './ReportStep.vue'
import WhatStep from './WhatStep.vue'

// People from a BambooHR account. This page reads it through our server, which keeps nothing, and
// sends what was read with each step.
const { t } = useI18n()
const session = useSessionStore()
type Step = 'connect' | 'what' | 'read' | 'report' | 'match' | 'values' | 'preview' | 'done'
const step = ref<Step>('connect')
const titles: Record<Step, string> = {
  connect: 'bamboohr.connect', what: 'bamboohr.what', read: 'bamboohr.reading', report: 'bamboohr.report', match: 'bamboohr.match', values: 'imports.values', preview: 'imports.preview', done: 'imports.done',
}
const steps: Step[] = ['connect', 'what', 'read', 'report', 'match', 'values', 'preview']

const site = ref('')
/** Only here, and only until everything is read. */
const secret = ref('')
const siteError = ref('')
const keyError = ref('')
const busy = ref(false)
/** Whoever goes back or changes something isn't interested in earlier requests anymore. */
let turn = 0
function drop() {
  turn++
  busy.value = false
}
const failed = ref('')

const layout = shallowRef<Layout>()
/** What the account has, before anything is read. */
const offer = shallowRef<Report>()
const ticked = ref(new Set<string>())
/** The account that the ticks are about. Another one has other fields with the same numbers. */
let tickedFor = ''
const plan = shallowRef<Plan>()
const progress = ref<Progress>({ done: 0, of: 1 })
const reading = ref(false)
const stopped = ref('')
let stop = new AbortController()

/** What was read, as it is sent. */
const text = shallowRef('')
const report = shallowRef<Report>()
const choices = ref<Choices>()
const gaps = ref(false)
const sameSite = ref('')
const unclear = ref<Unclear[]>([])
const values = ref<Values>({})
const dates = ref('')
const decimal = ref('')
const sameName = ref(false)
const result = shallowRef<Result>()
const info = computed(() => report.value && layout.value && infoOf(t, report.value, layout.value, result.value?.made))
watch(secret, () => (keyError.value = ''))
watch(site, () => (siteError.value = ''))

useUnsaved(() => step.value !== 'done' && (!!secret.value || !!layout.value))
onBeforeUnmount(() => {
  stop.abort()
  secret.value = ''
})
const title = useTemplateRef<HTMLElement>('title')
watch(step, async () => {
  failed.value = ''
  await nextTick()
  title.value?.focus()
})

const reasons = ['key', 'forbidden', 'missing', 'moved', 'busy', 'down', 'unreadable', 'tooLarge', 'tooMany', 'cursor', 'stopped']
const why = (reason: string) => t(reasons.includes(reason) ? `bamboohrProblem.${reason}` : 'error.connection')

const ask: Ask = async (route, body) => {
  const reply = await api.POST(`/api/serenehr/1/imports/bamboohr/${route}` as '/api/serenehr/1/imports/bamboohr/person', { body: { site: site.value, key: secret.value, ...body } as never, signal: stop.signal }).catch(() => undefined)
  if (reply?.data) return { data: reply.data }
  const fields = reply?.error?.error?.fields
  // Without a reason our own server refused it, and trying again wouldn't help.
  return { reason: fields?.reason ?? (reply && reply.response.status < 500 ? 'refused' : 'down'), wait: Number(fields?.wait) || undefined }
}

const parts = (snapshot: string, chosen?: Choices) => {
  const form = new FormData()
  if (chosen) form.set('choices', JSON.stringify(chosen))
  form.set('snapshot', snapshot)
  return { body: {} as never, bodySerializer: () => form }
}
const empty = (): Choices => ({ fields: {}, tables: {}, values: {}, sameName: false, gaps: false, sameSite: sameSite.value, seen: '' })
async function reportOn(snapshot: string) {
  const reply = await api.POST('/api/serenehr/1/imports/bamboohr/report', parts(snapshot, empty())).catch(() => undefined)
  if (!reply?.data) failed.value = t(reply?.response.status === 403 ? 'imports.forbidden' : reply?.response.status === 413 ? 'bamboohrProblem.tooLarge' : 'error.connection')
  return reply?.data
}

async function connect() {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const reply = await api.POST('/api/serenehr/1/imports/bamboohr/layout', { body: { site: site.value, key: secret.value } }).catch(() => undefined)
  if (reply?.data) {
    const found: Layout = { fields: reply.data.fields, tables: reply.data.tables }
    site.value = reply.data.site
    const about = await reportOn(JSON.stringify({ site: site.value, total: 0, ...found, people: [], rows: {}, more: {} } satisfies Snapshot))
    busy.value = false
    if (!about) return
    // After another key, what somebody ticked stays.
    if (!offer.value || tickedFor !== site.value) ticked.value = firstTicks(about)
    tickedFor = site.value
    layout.value = found
    offer.value = about
    plan.value = undefined
    step.value = 'what'
    return
  }
  busy.value = false
  const about = reply?.error?.error?.fields ?? {}
  if (about.site || about.reason === 'moved' || about.reason === 'missing') siteError.value = t('bamboohr.wrongSite')
  else if (about.key || about.reason === 'key' || about.reason === 'forbidden') keyError.value = why(about.reason ?? 'key')
  else failed.value = reply?.response.status === 403 ? t('imports.forbidden') : why(about.reason ?? '')
  void focusError(document.querySelector<HTMLElement>('main'))
}

const whatError = ref('')
watch(ticked, () => (whatError.value = ''))
function chosen() {
  const next = planFor(site.value, layout.value!, ticked.value)
  const names = next.fields.map((f) => f.name)
  if (!names.includes('firstName') || !names.includes('lastName')) return void (whatError.value = t('bamboohr.needsName'))
  if (!secret.value) {
    // It was forgotten when everything was read.
    step.value = 'connect'
    return
  }
  plan.value = next
  step.value = 'read'
  void go()
}
async function go() {
  if (reading.value || !plan.value) return
  if (!secret.value) return void (step.value = 'connect')
  stop = new AbortController()
  reading.value = true
  stopped.value = ''
  try {
    const snapshot = await read(ask, plan.value, (p) => (progress.value = p), stop.signal)
    secret.value = ''
    text.value = JSON.stringify(snapshot)
    // It is all in the text now.
    plan.value = undefined
    sameSite.value = ''
    gaps.value = false
    startAgain()
    matchedAs = ''
    const about = await reportOn(text.value)
    if (about) found(about)
  } catch (e) {
    const reason = e instanceof Stopped ? e.reason : ''
    if (reason === 'key' || reason === 'forbidden') {
      secret.value = ''
      step.value = 'connect'
      await nextTick()
      keyError.value = why(reason)
    } else stopped.value = why(reason)
  } finally {
    reading.value = false
  }
}
/** After reading only the report can be missing. */
async function goOn() {
  if (!text.value || plan.value) return go()
  failed.value = ''
  reading.value = true
  const about = await reportOn(text.value)
  reading.value = false
  if (about) found(about)
}
function found(about: Report) {
  report.value = about
  choices.value = about.suggested
  step.value = 'report'
}
// The ids of another company don't count, so other things are suggested.
watch(sameSite, async (now) => {
  if (!now || step.value !== 'report') return
  const mine = ++turn
  busy.value = true
  const about = await reportOn(text.value)
  if (mine !== turn) return
  busy.value = false
  if (about) {
    report.value = about
    choices.value = about.suggested
  }
})

/** Other matches have other values, so what was asked about them starts again. */
function startAgain() {
  unclear.value = []
  values.value = {}
  dates.value = decimal.value = ''
  sameName.value = false
}
const sending = (seen = ''): Choices => {
  // A table without columns isn't copied.
  const tables = Object.fromEntries(Object.entries(choices.value!.tables).map(([name, c]) => [name, Object.values(c.columns).some((to) => to && to !== 'date') ? c : { ...c, to: '' }]))
  return { ...choices.value!, tables, values: values.value, sameName: sameName.value, gaps: gaps.value, sameSite: sameSite.value, seen }
}
async function preview() {
  if (busy.value) return
  const mine = ++turn
  busy.value = true
  failed.value = ''
  const { data, fields, message } = await send(() => api.POST('/api/serenehr/1/imports/bamboohr/preview', parts(text.value, sending())))
  if (mine !== turn) return
  busy.value = false
  if (data) return show(data)
  failed.value = fields.fields || fields.tables ? t('bamboohr.wrongMatch') : fields.sameSite || fields.gaps ? t('bamboohr.answerFirst') : t(message)
}
function show(data: Result) {
  result.value = data
  if (!data.unclear.length) return void (step.value = 'preview')
  const same = (a: Unclear, b: Unclear) => a.what === b.what && a.field === b.field && a.value === b.value
  unclear.value = [...unclear.value, ...data.unclear.filter((u) => !unclear.value.some((o) => same(u, o)))]
  step.value = 'values'
}
let matchedAs = ''
function matched() {
  // The answers stay if nothing else was chosen since.
  const now = JSON.stringify([choices.value!.fields, choices.value!.tables, sameSite.value])
  if (now !== matchedAs) startAgain()
  matchedAs = now
  void preview()
}
watch(choices, () => step.value === 'match' && drop())
watch(sameName, () => step.value === 'preview' && void preview())
async function save() {
  if (busy.value || !result.value) return
  busy.value = true
  failed.value = ''
  const { data, changed, message } = await send(() => api.POST('/api/serenehr/1/imports/bamboohr', parts(text.value, sending(result.value!.digest))))
  busy.value = false
  if (data) {
    result.value = data
    step.value = 'done'
    return
  }
  if (changed) {
    show(changed)
    // Another step starts without a message.
    await nextTick()
  }
  failed.value = t(changed ? 'imports.changedSince' : message)
}
function back() {
  drop()
  const before: Record<Step, Step> = { connect: 'connect', what: 'connect', read: 'what', report: 'what', match: 'report', values: 'match', preview: unclear.value.length ? 'values' : 'match', done: 'done' }
  step.value = before[step.value]
}
function again() {
  layout.value = offer.value = plan.value = report.value = choices.value = result.value = undefined
  text.value = sameSite.value = ''
  gaps.value = false
  startAgain()
  step.value = 'connect'
}
</script>

<template>
  <PageHeader :title="t('bamboohr.title')" />
  <EmptyState v-if="!session.can('employees.add')" :title="t('imports.noAccess')" :text="t('imports.noAccessText')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <section v-else>
    <p v-if="step !== 'done'" class="text-muted">{{ t('imports.step', { n: steps.indexOf(step) + 1, of: steps.length }) }}</p>
    <h2 ref="title" tabindex="-1" class="mb-4 text-xl outline-none">{{ t(titles[step]) }}</h2>
    <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ failed }}</p></div>
    <p v-if="busy && step !== 'connect'" role="status" class="mb-4 text-muted">{{ t('imports.working') }}</p>
    <ConnectStep v-if="step === 'connect'" v-model:site="site" v-model:secret="secret" :busy="busy" :site-error="siteError" :key-error="keyError" @next="connect" />
    <WhatStep v-else-if="step === 'what' && offer" v-model:ticked="ticked" :report="offer" :error="whatError" @back="back" @next="chosen" />
    <ReadStep v-else-if="step === 'read'" :progress="progress" :reading="reading" :problem="stopped" @stop="stop.abort()" @go="goOn" @back="back" />
    <ReportStep v-else-if="step === 'report' && report" v-model:gaps="gaps" v-model:same-site="sameSite" :report="report" :busy="busy" @back="back" @next="step = 'match'" />
    <MatchStep v-else-if="step === 'match' && report && choices" v-model:choices="choices" :report="report" :busy="busy" @back="back" @next="matched" />
    <template v-if="info">
      <!-- Stays, so that the answers are there when somebody comes back. -->
      <ValuesStep v-if="unclear.length" v-show="step === 'values'" v-model:values="values" v-model:dates="dates" v-model:decimal="decimal" add :info="info" :unclear="unclear" :busy="busy" @back="back" @next="preview" />
      <PreviewStep v-if="result && (step === 'preview' || step === 'done')" v-model:same-name="sameName" account :info="info" :result="result" :done="step === 'done'" :busy="busy" @back="back" @save="save" @again="again" />
    </template>
  </section>
</template>
