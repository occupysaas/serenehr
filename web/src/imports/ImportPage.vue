<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useUnsaved } from '../app/unsaved'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FileInput from '../ui/FileInput.vue'
import FormField from '../ui/FormField.vue'
import PageHeader from '../ui/PageHeader.vue'
import ColumnsStep from './ColumnsStep.vue'
import type { Columns, Result, Unclear, Values } from './imports'
import PreviewStep from './PreviewStep.vue'
import ValuesStep from './ValuesStep.vue'

// People from a file, in four steps. The server doesn't keep the file: it is sent with each step.
const { t } = useI18n()
const session = useSessionStore()
type Step = 'file' | 'columns' | 'values' | 'preview' | 'done'
const step = ref<Step>('file')
const titles: Record<Step, string> = { file: 'imports.file', columns: 'imports.columns', values: 'imports.values', preview: 'imports.preview', done: 'imports.done' }
const steps: Step[] = ['file', 'columns', 'values', 'preview']

const file = ref<File>()
const round = ref(0)
const info = ref<Columns>()
const result = ref<Result>()
/** Everything that was asked, also what has an answer now. */
const unclear = ref<Unclear[]>([])
const today = () => new Intl.DateTimeFormat('en-CA', { year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
const columns = ref<string[]>([])
const day = ref(today())
const values = ref<Values>({})
const dates = ref('')
const decimal = ref('')
const sameName = ref(false)
const busy = ref(false)
const failed = ref('')
const fileError = ref('')
useUnsaved(() => !!file.value && step.value !== 'done')

const title = useTemplateRef<HTMLElement>('title')
watch(step, async () => {
  failed.value = ''
  await nextTick()
  title.value?.focus()
})

const choices = computed(() => ({
  columns: columns.value, day: day.value, values: values.value, dates: dates.value as 'dmy', decimal: decimal.value as '.', sameName: sameName.value,
}))
const body = (seen?: string) => ({
  body: { file: '', choices: { ...choices.value, seen } as Schemas['ImportChoices'] },
  bodySerializer: () => {
    const form = new FormData()
    form.set('choices', JSON.stringify({ ...choices.value, seen }))
    form.set('file', file.value!, 'people.csv')
    return form
  },
})
const wait = (ms: number) => new Promise((then) => setTimeout(then, ms))

/** Previews or imports. Another import often takes only a moment, so this tries again for a while. */
async function send(seen?: string) {
  for (let tries = 1; ; tries++) {
    const reply = await (seen === undefined ? api.POST('/api/serenehr/1/imports/preview', body()) : api.POST('/api/serenehr/1/imports', body(seen))).catch(() => undefined)
    const changed = reply?.response.status === 409 ? (reply.error as { result?: Result } | undefined)?.result : undefined
    const running = reply?.response.status === 409 && !changed
    if (running && tries < 8) await wait(1000)
    else return { data: reply?.data, changed, message: t(running ? 'imports.running' : reply?.response.status === 503 ? 'imports.tooLong' : reply?.response.status === 403 ? 'imports.forbidden' : 'error.connection') }
  }
}

const reasons = ['quotes', 'cells', 'people', 'columns', 'empty', 'notCsv']
async function choose(chosen: File | undefined) {
  fileError.value = ''
  // A copy, because the file can change or go away while the steps are open.
  file.value = chosen
  const bytes = await chosen?.arrayBuffer().catch(() => undefined)
  if (bytes && file.value === chosen) file.value = new File([bytes], 'people.csv')
}
async function readFile() {
  if (busy.value) return
  fileError.value = file.value ? '' : t('imports.noFile')
  if (!file.value) return
  if (file.value.size > 10 * 1024 * 1024) return void (fileError.value = t('imports.tooLarge'))
  busy.value = true
  const reply = await api.POST('/api/serenehr/1/imports/columns', body()).catch(() => undefined)
  busy.value = false
  if (reply?.data) {
    info.value = reply.data
    columns.value = reply.data.suggestions
    step.value = 'columns'
    return
  }
  const about = reply?.error?.error?.fields
  if (reply?.response.status === 413) fileError.value = t('imports.tooLarge')
  else if (about?.reason && reasons.includes(about.reason)) fileError.value = t(`importFile.${about.reason}`, { line: about.line ?? '' })
  else fileError.value = t('error.connection')
}

async function preview() {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const { data, message } = await send()
  busy.value = false
  if (!data) return void (failed.value = message)
  show(data)
}
/** Goes to the preview, or first to what is still unclear. */
function show(data: Result) {
  result.value = data
  if (!data.unclear.length) return void (step.value = 'preview')
  const same = (a: Unclear, b: Unclear) => a.what === b.what && a.field === b.field && a.value === b.value
  unclear.value = [...unclear.value, ...data.unclear.filter((u) => !unclear.value.some((o) => same(u, o)))]
  step.value = 'values'
}
/** Another file or other columns have other people and values, so what was asked about them starts again. */
function matched() {
  unclear.value = []
  values.value = {}
  dates.value = decimal.value = ''
  sameName.value = false
  void preview()
}
watch(sameName, () => step.value === 'preview' && void preview())

async function save() {
  if (busy.value || !result.value) return
  busy.value = true
  failed.value = ''
  const { data, changed, message } = await send(result.value.digest)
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
  failed.value = changed ? t('imports.changedSince') : message
}
function back() {
  step.value = step.value === 'preview' && unclear.value.length ? 'values' : step.value === 'columns' ? 'file' : 'columns'
}
function again() {
  file.value = info.value = result.value = undefined
  round.value++
  unclear.value = []
  values.value = {}
  dates.value = decimal.value = ''
  sameName.value = false
  day.value = today()
  step.value = 'file'
}
</script>

<template>
  <PageHeader :title="t('imports.title')" />
  <EmptyState v-if="!session.can('employees.add')" :title="t('imports.noAccess')" :text="t('imports.noAccessText')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <section v-else>
    <p v-if="step !== 'done'" class="text-muted">{{ t('imports.step', { n: steps.indexOf(step) + 1, of: steps.length }) }}</p>
    <h2 ref="title" tabindex="-1" class="mb-4 text-xl outline-none">{{ t(titles[step]) }}</h2>
    <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ failed }}</p></div>
    <p v-if="busy && step !== 'file'" role="status" class="mb-4 text-muted">{{ t('imports.working') }}</p>
    <form v-show="step === 'file'" novalidate class="max-w-xl" @submit.prevent="readFile">
      <p class="mb-4">{{ t('imports.fileText') }}</p>
      <FormField :key="round" :label="t('imports.csv')" :hint="t('imports.fileHint')" :error="fileError"><FileInput accept=".csv,.txt,.tsv,text/csv" @choose="choose" /></FormField>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </form>
    <template v-if="info">
      <ColumnsStep v-if="step === 'columns'" v-model:columns="columns" v-model:day="day" :info="info" :busy="busy" @back="back" @next="matched" />
      <!-- Stays, so that the answers are there when somebody comes back. -->
      <ValuesStep v-if="unclear.length" v-show="step === 'values'" v-model:values="values" v-model:dates="dates" v-model:decimal="decimal" :info="info" :unclear="unclear" :busy="busy" @back="back" @next="preview" />
      <PreviewStep v-if="result && (step === 'preview' || step === 'done')" v-model:same-name="sameName" :info="info" :result="result" :done="step === 'done'" :busy="busy" @back="back" @save="save" @again="again" />
    </template>
  </section>
</template>
