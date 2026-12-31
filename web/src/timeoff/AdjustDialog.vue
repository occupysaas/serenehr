<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import FormDialog from '../ui/FormDialog.vue'
import { readAmount } from './amounts'

// Adds to a balance or takes from it.
const props = defineProps<{ employee: string; today: string; balance: Schemas['TimeOffBalance'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const amount = ref('')
const date = ref('')
const note = ref('')
const errors = ref<{ amount?: string; date?: string }>({})
watch(open, (shown) => {
  if (!shown) return
  amount.value = ''
  date.value = props.today
  note.value = ''
  errors.value = {}
}, { immediate: true })
const dirty = computed(() => !!amount.value || !!note.value || date.value !== props.today)
function save() {
  const value = readAmount(amount.value)
  errors.value = { ...(!value && { amount: t('timeOff.wrongAmount') }), ...(!date.value && { date: t('wrong.date') }) }
  if (Object.keys(errors.value).length) return
  return api.PUT('/api/v1/employees/{employeeId}/time_off/balance_adjustment', {
    params: { path: { employeeId: Number(props.employee) } }, body: { date: date.value, timeOffTypeId: Number(props.balance.typeId), amount: Number(value), note: note.value.trim() },
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('timeOff.adjustOf', { type: balance.name })" :dirty="dirty" :save="save" @saved="$emit('saved')">
    <FormRow>
      <FormField :label="t(balance.units === 'days' ? 'timeOff.days' : 'timeOff.hours')" :hint="t('timeOff.amountHint')" :error="errors.amount"><TextInput v-model="amount" autocomplete="off" /></FormField>
      <FormField :label="t('timeOff.date')" :error="errors.date"><TextInput v-model="date" type="date" /></FormField>
    </FormRow>
    <FormField :label="t('timeOff.note')" :hint="t('timeOff.noteHint')"><TextArea v-model="note" maxlength="1000" /></FormField>
  </FormDialog>
</template>
