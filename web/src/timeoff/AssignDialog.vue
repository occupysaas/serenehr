<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import FormDialog from '../ui/FormDialog.vue'

// Gives someone a policy. It takes the place of the one they have in the same category.
const props = defineProps<{ employee: string; policies: Schemas['TimeOffChoice'][] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const policy = ref('')
const error = ref('')
watch(open, (shown) => {
  if (!shown) return
  policy.value = ''
  error.value = ''
}, { immediate: true })
const options = computed(() => [{ value: '', label: '' }, ...props.policies.map((p) => ({ value: p.id, label: `${p.typeName}: ${p.name}` }))])
function save() {
  error.value = policy.value ? '' : t('wrong.required')
  if (error.value) return
  return api.PUT('/api/v1_1/employees/{employeeId}/time_off/policies', { params: { path: { employeeId: Number(props.employee) } }, body: [{ timeOffPolicyId: Number(policy.value), accrualStartDate: null }] })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('timeOff.give')" :dirty="!!policy" :save="save" @saved="$emit('saved')">
    <p v-if="!policies.length" class="mb-4">{{ t('timeOff.noTypesText') }}</p>
    <FormField :label="t('timeOff.policy')" :hint="t('timeOff.giveHint')" :error="error"><SelectInput v-model="policy" :options="options" /></FormField>
  </FormDialog>
</template>
