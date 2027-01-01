<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import ChangedNote from './ChangedNote.vue'
import type { Question, Round } from './reviews'
import { useSaving } from './saving'

// Adds a question to a draft, or changes the one at `at`.
const props = defineProps<{ round: Round; at?: number }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; load: [] }>()
const { t } = useI18n()
const { reason, change, refused } = useSaving(() => props.round)
const empty = { text: '', explanation: '', required: true, asks: 'both', kind: 'text' }
const form = ref({ ...empty })
const before = ref('')
const tried = ref(false)
watch([open, () => props.round.version], ([shown]) => {
  if (!shown) return
  const q = props.at === undefined ? undefined : props.round.questions[props.at]
  form.value = q ? { text: q.text, explanation: q.explanation ?? '', required: !!q.required, asks: q.asks, kind: q.kind } : { ...empty }
  before.value = JSON.stringify(form.value)
  tried.value = false
  reason.value = ''
})
const long = (text: string, most: number) => ([...text.trim()].length > most ? t('goals.tooLong', { n: most }) : undefined)
const wrong = computed(() => ({ text: form.value.text.trim() ? long(form.value.text, 1000) : t('wrong.required'), explanation: long(form.value.explanation, 2000) }))
function save() {
  tried.value = true
  if (wrong.value.text || wrong.value.explanation) return
  const questions = [...props.round.questions]
  questions[props.at ?? questions.length] = form.value as Question
  return change({ questions })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(at === undefined ? 'reviews.addQuestion' : 'reviews.changeQuestion')" :dirty="JSON.stringify(form) !== before" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('reviews.question')" :error="tried ? wrong.text : undefined"><TextArea v-model="form.text" aria-required="true" /></FormField>
    <FormField :label="t('reviews.explanation')" :hint="t('reviews.explanationHint')" :error="tried ? wrong.explanation : undefined"><TextArea v-model="form.explanation" /></FormField>
    <FormRow>
      <FormField :label="t('reviews.asks')"><SelectInput v-model="form.asks" :options="['both', 'self', 'manager'].map((value) => ({ value, label: t(`reviewAsks.${value}`) }))" /></FormField>
      <FormField :label="t('reviews.kind')"><SelectInput v-model="form.kind" :options="['text', 'scale'].map((value) => ({ value, label: t(`reviewAnswer.${value}`) }))" /></FormField>
    </FormRow>
    <CheckBox v-model="form.required" :label="t('reviews.required')" />
    <ChangedNote :reason="reason" @load="emit('load')" />
  </FormDialog>
</template>
