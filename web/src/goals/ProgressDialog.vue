<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'

// How far a goal without milestones is.
const props = defineProps<{ goal: Schemas['GoalDetails'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const percent = ref('')
const day = ref('')
const tried = ref(false)
const refused = ref(false)
const today = () => {
  const now = new Date()
  return [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, '0')).join('-')
}
const first = () => ({ percent: String(props.goal.percentComplete), day: props.goal.completedOn ?? today() })
watch(open, () => {
  ;({ percent: percent.value, day: day.value } = first())
  tried.value = refused.value = false
})
watch(day, () => (refused.value = false))
const done = computed(() => Number(percent.value) === 100)
const wrong = computed(() => (/^\d{1,3}$/.test(String(percent.value)) && Number(percent.value) <= 100 ? undefined : t('goals.wrongPercent')))
const wrongDay = computed(() => (!day.value ? t('wrong.date') : refused.value ? t('goals.wrongDay') : undefined))
function save() {
  tried.value = true
  refused.value = false
  if (wrong.value || (done.value && !day.value)) return
  return api.PUT('/api/v1/performance/employees/{employeeId}/goals/{goalId}/progress', {
    params: { path: { employeeId: props.goal.employeeId, goalId: props.goal.id } }, body: { percentComplete: Number(percent.value), completionDate: done.value ? day.value : null },
  })
}
// The server knows which day it is for the company.
const explain = (status: number) => (refused.value = status === 400 && done.value)
</script>

<template>
  <FormDialog v-model:open="open" :title="t('goals.setProgress')" :dirty="percent !== first().percent || (done && day !== first().day)" :save="save" :refused="explain" @saved="emit('saved')">
    <FormRow>
      <FormField :label="t('goals.percent')" :error="tried ? wrong : undefined"><TextInput v-model="percent" inputmode="numeric" autocomplete="off" /></FormField>
      <FormField v-if="done" :label="t('goals.completedDay')" :error="tried ? wrongDay : undefined"><TextInput v-model="day" type="date" /></FormField>
    </FormRow>
  </FormDialog>
</template>
