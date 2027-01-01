<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { keepPage, useUnsaved } from '../app/unsaved'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import AnswerField from './AnswerField.vue'
import { useAutosave, type Changes } from './autosave'
import PaperHelp from './PaperHelp.vue'
import { finalText, lacking, lengthOf, longAnswer, reasonOf } from './reviews'

// The form of one paper. It saves by itself, and keeps what was typed whatever happens.
const props = defineProps<{ paper: Schemas['ReviewPaper'] }>()
const emit = defineEmits<{ load: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const params = { path: { round: props.paper.round.id, employee: props.paper.about.id, kind: props.paper.kind } }
const address = '/api/serenehr/1/reviews/{round}/{employee}/{kind}' as const
const name = computed(() => props.paper.about.name)
const writing = props.paper.canWrite

// The answers by the id of the question. The overall rating is "rating", and a note is "note".
const texts = reactive<Record<string, string>>({ note: props.paper.note })
const levels = reactive<Record<string, number | null>>({ rating: props.paper.rating })
for (const q of props.paper.questions) {
  const answer = props.paper.answers.find((a) => a.question === q.id)
  if (q.kind === 'text') texts[q.id!] = answer?.text ?? ''
  else levels[q.id!] = answer?.level ?? null
}
let version = props.paper.version

async function send(changes: Changes, save: string) {
  const answers = [...changes].filter(([key]) => key !== 'note' && key !== 'rating')
    .map(([question, value]) => (typeof value === 'string' ? { question, text: value } : { question, level: value as number | null }))
  const reply = await api.PATCH(address, { params, body: {
    version, save, writer: props.paper.writer, ...(answers.length && { answers }),
    ...(changes.has('note') && { note: changes.get('note') as string }), ...(changes.has('rating') && { rating: changes.get('rating') as number | null }),
  } })
  if (reply.data) version = reply.data.version
  return { status: reply.response.status, reason: reasonOf(reply.error) }
}
const autosave = useAutosave({ send, who: session.check })
const tooLong = reactive(new Set<string>())
function type(key: string, text: string) {
  texts[key] = text
  // The server would refuse it, and everything else with it.
  if (lengthOf(text) > longAnswer) return void tooLong.add(key)
  tooLong.delete(key)
  autosave.change(key, text)
}
function choose(key: string, level: number | null) {
  levels[key] = level
  autosave.change(key, level)
}

const refused = ref('')
const reason = computed(() => (autosave.state === 'stopped' ? autosave.reason : refused.value))
const unsaved = () => autosave.state !== 'saved' || tooLong.size > 0
useUnsaved(unsaved)
keepPage(unsaved)
// The last words are on their way for less than a second. Nobody has to decide about them.
onBeforeRouteLeave(async () => {
  await Promise.race([autosave.flush(), new Promise((done) => setTimeout(done, 3000))])
})
const now = () => void autosave.flush()
const back = () => ['waiting', 'signedOut', 'otherAccount'].includes(autosave.state) && now()
const hides = () => document.visibilityState === 'hidden' && autosave.state === 'typing' && now()
addEventListener('online', back)
addEventListener('focus', back)
document.addEventListener('visibilitychange', hides)
onBeforeUnmount(() => {
  removeEventListener('online', back)
  removeEventListener('focus', back)
  document.removeEventListener('visibilitychange', hides)
})

const busy = ref(false)
// While something is being finalized, nothing changes, and the dialog stays.
const turning = ref(false)
const asks = ref(false)
const asking = computed({ get: () => asks.value, set: (open) => void (turning.value || (asks.value = open)) })
// The other side became final after this page was opened.
const opensNow = ref(false)
const known = computed(() => ({ ...props.paper, ...(opensNow.value && { otherFinal: true }) }))
const failed = ref(false)
const looked = ref(false)
const lacks = computed(() => (looked.value ? lacking(props.paper, texts, levels) : []))
const problems = useTemplateRef<HTMLElement>('problems')
async function finalize() {
  if (busy.value) return
  looked.value = true
  if (lacks.value.length) {
    await nextTick()
    return problems.value?.focus()
  }
  busy.value = true
  const saved = !tooLong.size && (await autosave.flush())
  busy.value = false
  failed.value = false
  asking.value = saved
}
async function turn(what: 'final' | 'take-back') {
  if (busy.value) return
  busy.value = turning.value = true
  failed.value = false
  const body = { version, writer: props.paper.writer }
  const reply = await (what === 'final'
    ? api.POST(`${address}/final`, { params, body: { ...body, opens: known.value.otherFinal !== false } })
    : api.POST(`${address}/take-back`, { params, body })).catch(() => undefined)
  busy.value = turning.value = false
  // Whatever else happened meanwhile, the page then shows it as it is.
  if (reply?.response.ok || (what === 'take-back' && reply?.response.status === 409)) return emit('load')
  const why = reasonOf(reply?.error)
  if (why === 'opens') opensNow.value = true
  else if (why === 'account') {
    asking.value = false
    autosave.otherAccount()
  } else if (reply && [404, 409].includes(reply.response.status)) {
    asking.value = false
    refused.value = reply.response.status === 404 ? 'gone' : why
  } else failed.value = true
}
function go(key: string) {
  document.getElementById(`answer-${key}`)?.focus()
}
const status = computed(() => (autosave.state === 'typing' ? 'saving' : autosave.state))
const has = (key: string) => lacks.value.some((one) => one.key === key)
const words = computed(() => finalText(known.value))
</script>

<template>
  <div class="grid items-start gap-x-10 gap-y-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
    <PaperHelp :paper="paper" class="lg:col-start-2 lg:row-start-1" />
    <div class="min-w-0 max-w-4xl lg:col-start-1 lg:row-start-1">
      <p v-if="!writing && paper.state !== 'done'" class="mb-6 rounded bg-tag p-3 font-bold">{{ t('reviewWrite.over') }}</p>
      <p v-else-if="paper.state === 'done'" class="mb-6 rounded bg-tag p-3 font-bold">{{ t(words.state, { name }) }}</p>
      <p v-else-if="paper.kind === 'note'" class="mb-6">{{ t('reviews.noteText', { name }) }}</p>
      <div ref="problems" role="alert" tabindex="-1" class="outline-none">
        <div v-if="lacks.length" class="mb-6 rounded border border-accent p-4">
          <p class="font-bold text-accent">{{ t('reviewWrite.missing') }}</p>
          <ul class="grid justify-items-start">
            <li v-for="one in lacks" :key="one.key" class="max-w-full wrap-anywhere"><button type="button" class="min-h-8 cursor-pointer text-start underline underline-offset-4 hover:text-accent" @click="go(one.key)"><bdi>{{ one.label || t(one.words!) }}</bdi></button></li>
          </ul>
        </div>
      </div>
      <div class="grid gap-8">
        <AnswerField
          v-if="paper.kind === 'note'" id="answer-note" :label="t('reviewWrite.note')" :text="texts.note" :locked="!!reason || turning" :final="!writing" :missing="has('note')"
          @update:text="type('note', $event)"
        />
        <AnswerField
          v-for="q in paper.questions" :id="`answer-${q.id}`" :key="q.id" :label="q.text" :explanation="q.explanation" :optional="!q.required" :levels="q.kind === 'scale' ? paper.levels : undefined"
          :text="texts[q.id!]" :level="levels[q.id!]" :locked="!!reason || turning" :final="!writing" :missing="has(q.id!)"
          @update:text="type(q.id!, $event)" @update:level="choose(q.id!, $event)"
        />
        <AnswerField
          v-if="paper.overall" id="answer-rating" :label="t('reviews.overall')" :levels="paper.levels" :level="levels.rating" :locked="!!reason || turning" :final="!writing" :missing="has('rating')"
          @update:level="choose('rating', $event)"
        />
      </div>
      <div v-if="writing" class="sticky bottom-0 z-10 mt-8 border-t border-rule bg-bg py-3">
        <div role="alert">
          <div v-if="reason" class="mb-3 flex flex-wrap items-center gap-3">
            <p class="font-bold text-accent">{{ t(`reviewStopped.${reason}`) }}</p>
            <AppButton v-if="!['gone', 'wrong'].includes(reason)" @click="emit('load')">{{ t('reviews.showNow') }}</AppButton>
          </div>
          <div v-else-if="status === 'signedOut' || status === 'otherAccount'" class="mb-3">
            <p class="font-bold text-accent">{{ t(`reviewWrite.${status}`) }}</p>
            <a href="/sign-in" target="_blank" class="inline-flex min-h-11 items-center font-bold underline underline-offset-4">{{ t('reviewWrite.signInAgain') }}</a>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-end gap-4">
          <p role="status" class="grow text-muted"><template v-if="tooLong.size">{{ t('reviewWrite.tooLongSomewhere') }}</template><template v-else-if="['saved', 'saving', 'waiting'].includes(status)">{{ t(`reviewWrite.${status}`) }}</template></p>
          <AppButton v-if="!reason" variant="primary" :aria-busy="busy" @click="finalize">{{ t('reviewFinal.button') }}</AppButton>
        </div>
      </div>
      <div v-else-if="paper.state === 'done' && !paper.opened" class="mt-8 flex flex-wrap items-center gap-4">
        <AppButton :aria-busy="busy" @click="turn('take-back')">{{ t('reviewFinal.takeBack') }}</AppButton>
        <p v-if="failed" role="alert" class="font-bold text-accent">{{ t('error.connection') }}</p>
      </div>
    </div>
    <AppDialog v-model:open="asking" :title="t(`reviewFinal.${paper.kind}Title`)">
      <div role="alert"><p v-if="opensNow" class="pb-2 font-bold text-accent">{{ t('reviewFinal.meanwhile') }}</p></div>
      <p>{{ t(words.before, { name }) }}</p>
      <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ t('error.connection') }}</p></div>
      <template #footer="{ close }">
        <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
        <AppButton variant="primary" :aria-busy="busy" @click="turn('final')">{{ busy ? t('state.loading') : t('reviewFinal.button') }}</AppButton>
      </template>
    </AppDialog>
  </div>
</template>
