<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import FormDialog from '../ui/FormDialog.vue'
import TextInput from '../ui/TextInput.vue'
import { showAmount } from './amounts'

// Gives someone a policy. It takes the place of the one they have in the same category.
const props = defineProps<{ employee: string; policies: Schemas['TimeOffChoice'][]; today: string; hired?: string | null }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const policy = ref('')
const error = ref('')
const start = ref('')
const startError = ref('')
/** What someone would have today. */
const balance = ref('')
const chosen = computed(() => props.policies.find((p) => p.id === policy.value))
const accruing = computed(() => chosen.value?.kind === 'accruing')
// New people start with their first day. For the others the balance is known from before.
const suggested = computed(() => (props.hired && Date.parse(props.today) - Date.parse(props.hired) <= 60 * 86_400_000 ? props.hired : props.today))
let latest = 0
let timer = 0
async function look() {
  const mine = ++latest
  const type = chosen.value?.typeId
  if (!accruing.value || !type || !start.value) return
  const reply = await api.POST('/api/serenehr/1/employees/{id}/time-off/{type}/start', { params: { path: { id: props.employee, type } }, body: { policyId: policy.value, start: start.value } }).catch(() => undefined)
  if (mine !== latest) return
  balance.value = reply?.data?.balance ?? ''
  if (reply && [400, 409].includes(reply.response.status)) startError.value = t('accrual.wrongStart')
}
watch([policy, start], () => {
  window.clearTimeout(timer)
  latest++
  balance.value = startError.value = ''
  if (open.value) timer = window.setTimeout(look, 300)
})
onUnmounted(() => window.clearTimeout(timer))
watch(open, (shown) => {
  if (!shown) return
  policy.value = ''
  start.value = suggested.value
  error.value = ''
}, { immediate: true })
const options = computed(() => [{ value: '', label: '' }, ...props.policies.map((p) => ({ value: p.id, label: `${p.typeName}: ${p.name}` }))])
function save() {
  error.value = policy.value ? '' : t('wrong.required')
  startError.value = accruing.value && !start.value ? t('wrong.required') : ''
  if (error.value || startError.value) return
  return api.PUT('/api/v1_1/employees/{employeeId}/time_off/policies', { params: { path: { employeeId: Number(props.employee) } }, body: [{ timeOffPolicyId: Number(policy.value), accrualStartDate: accruing.value ? start.value : null }] })
}
function refused(status: number) {
  const wrong = accruing.value && [400, 409].includes(status)
  if (wrong) startError.value = t('accrual.wrongStart')
  return wrong
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('timeOff.give')" :dirty="!!policy" :save="save" :refused="refused" @saved="$emit('saved')">
    <p v-if="!policies.length" class="mb-4">{{ t('timeOff.noTypesText') }}</p>
    <FormField :label="t('timeOff.policy')" :hint="t('timeOff.giveHint')" :error="error"><SelectInput v-model="policy" :options="options" /></FormField>
    <template v-if="accruing && chosen">
      <FormField :label="t('accrual.from')" :hint="t('accrual.startHint')" :error="startError"><TextInput v-model="start" type="date" /></FormField>
      <p role="status" class="font-bold">{{ balance && t('accrual.balanceToday', { amount: showAmount(balance, chosen.units) }) }}</p>
    </template>
  </FormDialog>
</template>
