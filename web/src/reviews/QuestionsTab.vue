<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import QuestionForm from './QuestionForm.vue'
import { moved, reasonOf, type Round } from './reviews'
import { changeRound } from './saving'
import ScaleForm from './ScaleForm.vue'

// The questions and the scale. They change only in a draft. `load` reads the round again.
const props = defineProps<{ round: Round; load: () => Promise<void> }>()
const { t } = useI18n()
const reason = ref('')
const draft = computed(() => props.round.state === 'draft')
const asking = ref(false)
const scaling = ref(false)
const removing = ref(false)
const at = ref<number>()
function edit(index?: number) {
  at.value = index
  asking.value = true
}
// Until the round is read again, its questions have other places than on the page.
const busy = ref(false)
async function read() {
  busy.value = true
  await props.load()
  busy.value = false
  await nextTick()
}
const list = ref<HTMLElement>()
async function move(index: number, by: -1 | 1) {
  if (busy.value) return
  busy.value = true
  reason.value = ''
  const reply = await changeRound(props.round, { questions: moved(props.round.questions, index, by) }).catch(() => undefined)
  if (!reply?.response.ok) reason.value = reasonOf(reply?.error) || 'failed'
  await read()
  // The keyboard stays with the question that moved.
  if (reply?.response.ok) list.value?.children[index + by]?.querySelector<HTMLElement>('p')?.focus()
}
const remove = () => changeRound(props.round, { questions: props.round.questions.filter((_, i) => i !== at.value) })
</script>

<template>
  <p v-if="!draft" class="mb-4 text-muted">{{ t('reviews.formFixed') }}</p>
  <h3 class="mb-2 text-lg font-bold">{{ t('reviews.questions') }}</h3>
  <div role="alert"><p v-if="reason" class="mb-3 font-bold text-accent">{{ t(reason === 'failed' ? 'error.connection' : 'reviews.meanwhile') }}</p></div>
  <EmptyState v-if="!round.questions.length" quiet :title="t('reviews.noQuestions')" />
  <ol v-else ref="list" class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.questions')">
    <li v-for="(q, i) in round.questions" :key="i" class="py-3 wrap-anywhere">
      <p tabindex="-1" class="font-bold"><bdi>{{ q.text }}</bdi></p>
      <p v-if="q.explanation" dir="auto" class="whitespace-pre-line text-muted">{{ q.explanation }}</p>
      <p class="flex flex-wrap gap-x-3 text-muted"><span>{{ t(`reviewAsks.${q.asks}`) }}</span><span>{{ t(`reviewAnswer.${q.kind}`) }}</span><span v-if="!q.required">{{ t('reviews.optional') }}</span></p>
      <div v-if="draft" class="mt-2 flex flex-wrap gap-2">
        <AppButton :disabled="busy" @click="edit(i)">{{ t('goals.changeShort') }}</AppButton>
        <AppButton :disabled="busy || i === 0" @click="move(i, -1)">{{ t('reviews.up') }}</AppButton>
        <AppButton :disabled="busy || i === round.questions.length - 1" @click="move(i, 1)">{{ t('reviews.down') }}</AppButton>
        <AppButton variant="danger" :disabled="busy" @click="at = i; removing = true">{{ t('goals.deleteShort') }}</AppButton>
      </div>
    </li>
  </ol>
  <AppButton v-if="draft" class="mt-4" :disabled="busy || round.questions.length >= 30" @click="edit()">{{ t('reviews.addQuestion') }}</AppButton>

  <h3 class="mt-8 mb-2 text-lg font-bold">{{ t('reviews.scale') }}</h3>
  <ol class="grid gap-2" :aria-label="t('reviews.scale')">
    <li v-for="(l, i) in round.levels" :key="i" class="wrap-anywhere"><bdi class="font-bold">{{ l.name }}</bdi><span v-if="l.explanation" dir="auto" class="block text-muted">{{ l.explanation }}</span></li>
  </ol>
  <p class="mt-2">{{ t(round.overall ? 'reviews.overallYes' : 'reviews.overallNo') }}</p>
  <AppButton v-if="draft" class="mt-4" :disabled="busy" @click="scaling = true">{{ t('reviews.changeScale') }}</AppButton>

  <QuestionForm v-model:open="asking" :round="round" :at="at" @saved="read" @load="load" />
  <ScaleForm v-model:open="scaling" :round="round" @saved="read" @load="load" />
  <RemoveDialog v-model:open="removing" :title="t('reviews.deleteQuestion')" :text="at === undefined ? '' : round.questions[at]?.text ?? ''" :action="t('goals.deleteShort')" :conflict="t('reviews.meanwhile')" :remove="remove" @removed="read" />
</template>
