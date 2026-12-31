<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import { readAmount } from './amounts'

// Enters how long someone worked, which earns them time off.
const props = defineProps<{ employee: string; today: string; balance: Schemas['TimeOffBalance'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const day = ref('')
const hours = ref('')
const wrong = ref<{ day?: string; hours?: string }>({})
watch(open, (shown) => {
  if (!shown) return
  day.value = props.today
  hours.value = ''
  wrong.value = {}
}, { immediate: true })
const dirty = computed(() => day.value !== props.today || !!hours.value)
function save() {
  const amount = readAmount(hours.value)
  wrong.value = { day: !day.value || day.value > props.today ? t('hoursWorked.wrongDay') : undefined, hours: !amount || amount.startsWith('-') ? t('hoursWorked.wrongHours') : undefined }
  if (wrong.value.day || wrong.value.hours) return
  return api.POST('/api/serenehr/1/employees/{id}/time-off/{type}/hours', { params: { path: { id: props.employee, type: props.balance.typeId } }, body: { day: day.value, hours: amount } })
}
function refused(status: number) {
  if (status === 409) wrong.value = { day: t('hoursWorked.twice') }
  if (status === 400) wrong.value = { day: t('hoursWorked.notThen') }
  return status === 409 || status === 400
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('hoursWorked.enterOf', { type: balance.name })" :dirty="dirty" :save="save" :refused="refused" @saved="$emit('saved')">
    <FormRow>
      <FormField :label="t('hoursWorked.hours')" :error="wrong.hours"><TextInput v-model="hours" inputmode="decimal" autocomplete="off" /></FormField>
      <FormField :label="t('hoursWorked.day')" :hint="t('hoursWorked.dayHint')" :error="wrong.day"><TextInput v-model="day" type="date" :max="today" /></FormField>
    </FormRow>
  </FormDialog>
</template>
