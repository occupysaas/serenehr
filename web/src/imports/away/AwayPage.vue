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
import { form, partsOf, useAccount, type Parts } from '../bamboohr'
import { needsKey, Stopped, type Progress } from '../patient'
import { send } from '../sending'
import { settle, type Choices, type Report, type Result, type Wanted } from './away'
import ChoicesStep from './ChoicesStep.vue'
import PreviewStep from './PreviewStep.vue'
import { readAway, type AwayPlan } from './reading'
import ReportStep from './ReportStep.vue'
import WhatStep from './WhatStep.vue'

// Time off and holidays from a BambooHR account whose people are here. As for people, this page
// reads it through our server, which keeps nothing, and sends what was read with each step.
const { t } = useI18n()
const session = useSessionStore()
type Step = 'connect' | 'what' | 'read' | 'report' | 'choices' | 'preview' | 'done'
const step = ref<Step>('connect')
const titles: Record<Step, string> = { connect: 'bamboohr.connect', what: 'bamboohr.what', read: 'bamboohr.reading', report: 'bamboohr.report', choices: 'bamboohr.match', preview: 'imports.preview', done: 'imports.done' }

const account = useAccount()
const { site, secret, siteError, keyError, why } = account
const busy = ref(false)
const failed = ref('')
/** What was read is of another day, so that only reading again helps. */
const over = ref(false)
/** Whoever goes back or changes something isn't interested in earlier requests anymore. */
let turn = 0

const layout = shallowRef<{ types: Schemas['BambooHRTimeOffType'][]; policies: Schemas['BambooHRTimeOffPolicy'][] }>()
const parts = shallowRef<Parts>()
const wanted = ref<Wanted>({ timeOff: false, holidays: false, notes: false })
const plan = shallowRef<AwayPlan>()
const progress = ref<Progress>({ done: 0, of: 1 })
const reading = ref(false)
const stopped = ref('')
/** What was read, as it is sent. */
const text = shallowRef('')
const day = ref('')
const report = shallowRef<Report>()
const choices = ref<Choices>()
const gaps = ref(false)
const result = shallowRef<Result>()
/** There is nothing to choose for holidays. */
const chooses = computed(() => !report.value || report.value.types.length > 0)
const steps = computed<Step[]>(() => ['connect', 'what', 'read', 'report', ...(chooses.value ? ['choices' as const] : []), 'preview'])

useUnsaved(() => step.value !== 'done' && (!!secret.value || !!layout.value))
const title = useTemplateRef<HTMLElement>('title')
watch(step, async () => {
  failed.value = ''
  over.value = false
  await nextTick()
  title.value?.focus()
})

async function connect() {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const reply = await api.POST('/api/serenehr/1/imports/bamboohr/time-off/layout', { body: { site: site.value, key: secret.value } }).catch(() => undefined)
  const now = reply?.data && (await partsOf(reply.data.site))
  busy.value = false
  if (!reply?.data) failed.value = account.refuse(reply?.response.status, reply?.error?.error?.fields ?? {})
  else if (!now) failed.value = t('error.connection')
  else if (!now.people.length) {
    site.value = reply.data.site
    await nextTick()
    siteError.value = t('awayImport.nobody')
  } else {
    site.value = reply.data.site
    // After another key, what somebody ticked stays.
    if (!parts.value) wanted.value = { timeOff: now.can.timeOff, holidays: now.can.holidays, notes: false }
    layout.value = { types: reply.data.types, policies: reply.data.policies }
    parts.value = now
    plan.value = undefined
    step.value = 'what'
    return
  }
  void focusError(document.querySelector<HTMLElement>('main'))
}

async function chosen() {
  if (busy.value) return
  // It was forgotten when everything was read.
  if (!secret.value) return void (step.value = 'connect')
  busy.value = true
  failed.value = ''
  // The day can be another one by now.
  const now = await partsOf(site.value)
  busy.value = false
  if (!now) return void (failed.value = t('error.connection'))
  parts.value = now
  plan.value = { site: site.value, day: now.today, ...wanted.value, ...layout.value!, people: now.people, from: now.from, to: Number(now.today.slice(0, 4)) + 2 }
  step.value = 'read'
  void go()
}
async function go() {
  if (reading.value || !plan.value) return
  if (!secret.value) return void (step.value = 'connect')
  const signal = account.begin()
  reading.value = true
  stopped.value = ''
  try {
    const snapshot = await readAway(account.ask, plan.value, (p) => (progress.value = p), signal)
    secret.value = ''
    text.value = JSON.stringify(snapshot)
    day.value = snapshot.day
    // It is all in the text now.
    plan.value = undefined
    gaps.value = false
    choices.value = undefined
    await look()
  } catch (e) {
    const reason = e instanceof Stopped ? e.reason : ''
    if (needsKey(e)) {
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
  reading.value = true
  await look()
  reading.value = false
}
/** Compares what was read with what is here. Answers stay if they are still possible. */
async function look() {
  failed.value = ''
  const mine = ++turn
  const reply = await api.POST('/api/serenehr/1/imports/bamboohr/time-off/report', form(text.value)).catch(() => undefined)
  if (mine !== turn) return
  const about = reply?.data
  if (!about) {
    const { status } = reply?.response ?? {}
    return void (failed.value = t(status === 403 ? 'imports.forbidden' : status === 413 ? 'bamboohrProblem.tooLarge' : status === 409 ? 'awayImport.nobody' : 'error.connection'))
  }
  report.value = about
  choices.value = choices.value ? settle(choices.value, about) : about.suggested
  if (step.value === 'read') step.value = 'report'
}
async function lookAgain() {
  if (busy.value) return
  busy.value = true
  await look()
  busy.value = false
}

const sending = (seen = ''): Choices => ({ ...choices.value!, gaps: gaps.value, seen })
function explain(fields: Record<string, string>, message: string) {
  over.value = fields.reason === 'day'
  failed.value = t(over.value ? 'awayImport.dayOver' : fields.reason === 'people' ? 'awayImport.nobody' : fields.gaps ? 'awayImport.gapsFirst' : fields.types || fields.policies || fields.earning ? 'awayImport.wrongChoice' : message)
}
async function preview() {
  if (busy.value) return
  const mine = ++turn
  busy.value = true
  failed.value = ''
  const { data, fields, message } = await send(() => api.POST('/api/serenehr/1/imports/bamboohr/time-off/preview', form(text.value, sending())))
  if (mine !== turn) return
  busy.value = false
  if (!data) return explain(fields, message)
  result.value = data
  step.value = 'preview'
}
async function save() {
  if (busy.value || !result.value) return
  busy.value = true
  failed.value = ''
  const { data, changed, fields, message } = await send(() => api.POST('/api/serenehr/1/imports/bamboohr/time-off', form(text.value, sending(result.value!.digest))))
  busy.value = false
  if (data) {
    result.value = data
    step.value = 'done'
  } else if (changed) {
    result.value = changed
    failed.value = t('imports.changedSince')
  } else explain(fields, message)
}
function back() {
  turn++
  busy.value = false
  const before: Record<Step, Step> = { connect: 'connect', what: 'connect', read: 'what', report: 'what', choices: 'report', preview: chooses.value ? 'choices' : 'report', done: 'done' }
  step.value = before[step.value]
}
function again() {
  turn++
  layout.value = parts.value = plan.value = report.value = choices.value = result.value = undefined
  text.value = ''
  gaps.value = false
  step.value = 'connect'
}
</script>

<template>
  <PageHeader :title="t('bamboohrPart.timeOff')" />
  <EmptyState v-if="!session.can('employees.add')" :title="t('imports.noAccess')" :text="t('imports.noAccessText')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <section v-else>
    <p v-if="step !== 'done'" class="text-muted">{{ t('imports.step', { n: steps.indexOf(step) + 1, of: steps.length }) }}</p>
    <h2 ref="title" tabindex="-1" class="mb-4 text-xl outline-none">{{ t(titles[step]) }}</h2>
    <div role="alert"><p v-if="failed" class="mb-4 max-w-prose font-bold text-accent">{{ failed }}</p></div>
    <p v-if="over" class="mb-4"><AppButton variant="primary" @click="again">{{ t('awayImport.readAgain') }}</AppButton></p>
    <p v-if="busy && step !== 'connect'" role="status" class="mb-4 text-muted">{{ t('imports.working') }}</p>
    <ConnectStep v-if="step === 'connect'" v-model:site="site" v-model:secret="secret" :busy="busy" :site-error="siteError" :key-error="keyError" @next="connect" />
    <WhatStep v-else-if="step === 'what' && parts" v-model="wanted" :can="parts.can" :busy="busy" @back="back" @next="chosen" />
    <ReadStep v-else-if="step === 'read'" :progress="progress" :reading="reading" :problem="stopped" @stop="account.stop()" @go="goOn" @back="back" />
    <ReportStep v-else-if="step === 'report' && report" v-model:gaps="gaps" :report="report" :time-off="wanted.timeOff" :busy="busy" @back="back" @next="chooses ? (step = 'choices') : preview()" />
    <ChoicesStep v-else-if="step === 'choices' && report && choices" v-model="choices" :report="report" :day="day" :busy="busy" @back="back" @next="preview" @look="lookAgain" />
    <PreviewStep v-else-if="result && (step === 'preview' || step === 'done')" :result="result" :day="day" :done="step === 'done'" :busy="busy" @back="back" @save="save" @again="again" />
  </section>
</template>
