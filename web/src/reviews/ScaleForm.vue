<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import ChangedNote from './ChangedNote.vue'
import type { Round } from './reviews'
import { useSaving } from './saving'

// The levels of a draft, and whether the manager gives one rating for everything.
const props = defineProps<{ round: Round }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; load: [] }>()
const { t } = useI18n()
const { reason, change, refused } = useSaving(() => props.round)
const levels = ref<{ name: string; explanation: string }[]>([])
const overall = ref(true)
const before = ref('')
const tried = ref(false)
const now = () => JSON.stringify([levels.value, overall.value])
watch([open, () => props.round.version], ([shown]) => {
  if (!shown) return
  levels.value = props.round.levels.map((l) => ({ name: l.name, explanation: l.explanation ?? '' }))
  overall.value = props.round.overall
  before.value = now()
  tried.value = false
  reason.value = ''
})
const long = (text: string, most: number) => ([...text.trim()].length > most ? t('goals.tooLong', { n: most }) : undefined)
const wrong = computed(() => levels.value.map((l) => ({ name: l.name.trim() ? long(l.name, 200) : t('wrong.required'), explanation: long(l.explanation, 2000) })))
function save() {
  tried.value = true
  if (wrong.value.some((w) => w.name || w.explanation)) return
  return change({ levels: levels.value, overall: overall.value })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('reviews.scale')" :dirty="now() !== before" :save="save" :refused="refused" @saved="emit('saved')">
    <p class="mb-4 text-muted">{{ t('reviews.scaleHint') }}</p>
    <FormRow v-for="(l, i) in levels" :key="i">
      <FormField :label="t('reviews.level', { n: i + 1 })" :error="tried ? wrong[i]!.name : undefined"><TextInput v-model="l.name" dir="auto" autocomplete="off" aria-required="true" /></FormField>
      <FormField :label="t('reviews.levelExplanation', { n: i + 1 })" :error="tried ? wrong[i]!.explanation : undefined"><TextInput v-model="l.explanation" dir="auto" autocomplete="off" /></FormField>
    </FormRow>
    <div class="mb-4 flex flex-wrap gap-2">
      <AppButton :disabled="levels.length >= 5" @click="levels.push({ name: '', explanation: '' })">{{ t('reviews.addLevel') }}</AppButton>
      <AppButton :disabled="levels.length <= 3" @click="levels.pop()">{{ t('reviews.removeLevel') }}</AppButton>
    </div>
    <CheckBox v-model="overall" :label="t('reviews.overallOn')" :hint="t('reviews.overallHint')" />
    <ChangedNote :reason="reason" @load="emit('load')" />
  </FormDialog>
</template>
