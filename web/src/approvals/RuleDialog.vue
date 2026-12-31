<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SelectInput from '../ui/SelectInput.vue'
import type { Choice } from '../ui/search'
import { approver, values } from './rules'

// Changes the steps of a rule.
const props = defineProps<{ rule: Schemas['ApprovalRule']; options: Choice[] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
type Step = { key: number; needs: string; approvers: string[]; error: string }
const steps = ref<Step[]>([])
const before = ref('')
let key = 0
const now = () => JSON.stringify(steps.value.map((s) => [s.needs, s.approvers]))
watch(open, (shown) => {
  if (!shown) return
  // Whoever can't sign in anymore has to be replaced.
  steps.value = props.rule.steps.map((s) => ({ key: key++, needs: s.all ? 'all' : 'any', approvers: values(s.approvers).filter((v) => props.options.some((o) => o.value === v)), error: '' }))
  before.value = now()
}, { immediate: true })
// Managers don't see these details otherwise.
const shows = computed(() => props.rule.kind === 'details' && steps.value.some((s) => s.approvers.some((a) => a.startsWith('manager'))))
const dirty = computed(() => now() !== before.value)
const list = ref<HTMLElement>()
async function add() {
  steps.value.push({ key: key++, needs: 'any', approvers: [], error: '' })
  await nextTick()
  list.value?.querySelector<HTMLElement>(':scope > :last-child input')?.focus()
}
async function remove(at: number) {
  steps.value.splice(at, 1)
  await nextTick()
  list.value?.querySelector<HTMLElement>(':scope > :last-child input')?.focus()
}
function save() {
  for (const s of steps.value) s.error = s.approvers.length ? '' : t('holidays.chooseOne')
  if (steps.value.some((s) => s.error)) return
  const body = { steps: steps.value.map((s) => ({ all: s.needs === 'all' && s.approvers.length > 1, approvers: s.approvers.map(approver) })) }
  return api.PUT('/api/serenehr/1/approval-rules/{kind}', { params: { path: { kind: props.rule.kind } }, body })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(`approvalKind.${rule.kind}`)" :dirty="dirty" :save="save" @saved="$emit('saved')">
    <p class="mb-4 text-muted">{{ t('approvals.ownText') }}</p>
    <div ref="list">
      <fieldset v-for="(s, i) in steps" :key="s.key" class="mb-4 min-w-0 border-t border-hair pt-3">
        <legend class="pe-3 font-bold">{{ t('approvals.step', { n: i + 1 }) }}</legend>
        <PickSeveral v-model="s.approvers" :label="t('approvals.approvers')" :options="options" :error="s.error" />
        <FormField v-if="s.approvers.length > 1" :label="t('approvals.needs')"><SelectInput v-model="s.needs" :options="[{ value: 'any', label: t('approvals.any') }, { value: 'all', label: t('approvals.all') }]" /></FormField>
        <AppButton v-if="steps.length > 1" @click="remove(i)">{{ t('approvals.removeStep', { n: i + 1 }) }}</AppButton>
      </fieldset>
    </div>
    <div role="status"><p v-if="shows" class="mb-4 font-bold text-accent">{{ t('approvals.managersSee') }}</p></div>
    <AppButton v-if="steps.length < 5" @click="add">{{ t('approvals.addStep') }}</AppButton>
  </FormDialog>
</template>
