<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import ChangedNote from './ChangedNote.vue'
import { suggested, suggestedDays, type Round } from './reviews'
import { useSaving } from './saving'

// Makes a round, or changes the name and dates of `round`.
const props = defineProps<{ round?: Round }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string]; load: [] }>()
const { t } = useI18n()
const { reason, change, refused } = useSaving(() => props.round)
const form = ref({ name: '', starts: '', ends: '', selfDue: '', managerDue: '' })
const before = ref('')
const tried = ref(false)
watch([open, () => props.round?.version], ([shown]) => {
  if (!shown) return
  const r = props.round
  const now = new Date()
  const today = new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 10)
  form.value = r ? { name: r.name, starts: r.starts, ends: r.ends, selfDue: r.selfDue, managerDue: r.managerDue } : { name: '', ...suggestedDays(today) }
  before.value = JSON.stringify(form.value)
  tried.value = false
  reason.value = ''
})
const wrong = computed(() => {
  const f = form.value
  const day = (text: string) => (text ? undefined : t('wrong.date'))
  return {
    name: !f.name.trim() ? t('wrong.required') : [...f.name.trim()].length > 200 ? t('goals.tooLong', { n: 200 }) : undefined,
    starts: day(f.starts), ends: day(f.ends) ?? (f.ends < f.starts ? t('reviews.endsBefore') : undefined),
    selfDue: day(f.selfDue), managerDue: day(f.managerDue) ?? (f.managerDue < f.selfDue ? t('reviews.dueBefore') : undefined),
  }
})
const draft = computed(() => (props.round?.state ?? 'draft') === 'draft')
const made = ref('')
function save() {
  tried.value = true
  if (Object.values(wrong.value).some(Boolean)) return
  const { name, starts, ends, selfDue, managerDue } = form.value
  if (props.round) {
    made.value = props.round.id
    return change({ name, selfDue, managerDue, ...(draft.value && { starts, ends }) })
  }
  return api.POST('/api/serenehr/1/review-rounds', { body: { ...form.value, ...suggested(t) } }).then((reply) => {
    made.value = reply.data?.id ?? ''
    return reply
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(round ? 'reviews.nameAndDates' : 'reviews.new')" :dirty="JSON.stringify(form) !== before" :save="save" :refused="refused" @saved="emit('saved', made)">
    <FormField :label="t('reviews.name')" :hint="t('reviews.nameHint')" :error="tried ? wrong.name : undefined"><TextInput v-model="form.name" dir="auto" autocomplete="off" aria-required="true" /></FormField>
    <FormRow v-if="draft">
      <FormField :label="t('reviews.starts')" :hint="t('reviews.startsHint')" :error="tried ? wrong.starts : undefined"><TextInput v-model="form.starts" type="date" aria-required="true" /></FormField>
      <FormField :label="t('reviews.ends')" :error="tried ? wrong.ends : undefined"><TextInput v-model="form.ends" type="date" aria-required="true" /></FormField>
    </FormRow>
    <FormRow>
      <FormField :label="t('reviews.selfDue')" :hint="t('reviews.selfDueHint')" :error="tried ? wrong.selfDue : undefined"><TextInput v-model="form.selfDue" type="date" aria-required="true" /></FormField>
      <FormField :label="t('reviews.managerDue')" :error="tried ? wrong.managerDue : undefined"><TextInput v-model="form.managerDue" type="date" aria-required="true" /></FormField>
    </FormRow>
    <ChangedNote :reason="reason" @load="emit('load')" />
  </FormDialog>
</template>
