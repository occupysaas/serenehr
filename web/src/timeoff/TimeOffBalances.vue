<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useSessionStore } from '../stores/session'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import AdjustDialog from './AdjustDialog.vue'
import AssignDialog from './AssignDialog.vue'
import EntriesDialog from './EntriesDialog.vue'
import HoursDialog from './HoursDialog.vue'
import RequestList from './RequestList.vue'
import { showDate } from '../people/fields'
import { showAmount } from './amounts'

// What time off someone has and asked for. Whoever may, also changes it here.
const props = defineProps<{ employee: string }>()
const { t } = useI18n()
const session = useSessionStore()
type Balance = Schemas['TimeOffBalance']
const data = ref<Schemas['TimeOff']>()
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
/** The day of the balances. Empty is today. */
const on = ref('')
const onError = ref('')
let latest = 0
async function load() {
  const id = props.employee
  const mine = ++latest
  const reply = await api.GET('/api/serenehr/1/employees/{id}/time-off', { params: { path: { id }, query: { on: on.value || undefined } } }).catch(() => undefined)
  if (mine !== latest) return
  // Another day can be too far ahead. What was shown before stays then.
  onError.value = reply?.response.status === 400 && on.value ? t('accrual.balancesOnHint') : ''
  if (onError.value) return
  data.value = reply?.data
  state.value = reply?.data ? 'done' : reply && [403, 404].includes(reply.response.status) ? 'hidden' : 'failed'
}
watch(() => props.employee, () => {
  state.value = 'loading'
  data.value = undefined
  on.value = ''
  void load()
}, { immediate: true })
watch(on, load)
const balance = ref<Balance>()
const types = computed(() => data.value?.balances.filter((b) => b.policyId && !b.archived) ?? [])
const explaining = ref(false)
const adjusting = ref(false)
const giving = ref(false)
const working = ref(false)
const grows = computed(() => data.value?.balances.some((b) => b.policyKind === 'accruing'))
const removing = ref(false)
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'hidden'" quiet :title="t('timeOff.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed' || !data" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <template v-else>
    <div class="mb-2 flex flex-wrap items-center gap-4">
      <h2 class="grow text-lg">{{ t('timeOff.balances') }}</h2>
      <AppButton v-if="data.canEdit" @click="giving = true">{{ t('timeOff.give') }}</AppButton>
    </div>
    <FormField v-if="grows" class="max-w-xs" :label="t('accrual.balancesOn')" :hint="t('accrual.balancesOnHint')" :error="onError"><TextInput v-model="on" type="date" /></FormField>
    <p v-if="!data.balances.length" class="text-muted">{{ t('timeOff.none') }}</p>
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="b in data.balances" :key="b.typeId" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-48 wrap-anywhere">
          <h3 class="font-bold"><bdi>{{ b.name }}</bdi></h3>
          <p class="text-muted"><bdi v-if="b.policyName">{{ b.policyName }}</bdi><template v-else>{{ t('timeOff.ended') }}</template></p>
          <p v-if="b.next" class="text-sm text-muted">{{ t('accrual.next', { amount: showAmount(b.next.amount, b.units, true), date: showDate(b.next.date) }) }}</p>
          <p v-if="b.expiring" class="text-sm text-muted">{{ t('accrual.expiring', { amount: showAmount(b.expiring.amount, b.units), date: showDate(b.expiring.date) }) }}</p>
        </div>
        <div>
          <p class="text-lg font-bold">{{ b.policyKind === 'discretionary' ? t('timeOff.unlimited') : showAmount(b.balance, b.units) }}</p>
          <p class="text-sm text-muted">{{ t('timeOff.usedThisYear', { amount: showAmount(b.used, b.units) }) }}</p>
        </div>
        <div class="flex items-center gap-2">
          <AppButton :aria-label="t('timeOff.entriesOf', { type: b.name })" @click="((balance = b), (explaining = true))">{{ t('timeOff.entries') }}</AppButton>
          <AppButton v-if="data.canEdit && b.byHours" :aria-label="t('hoursWorked.enterOf', { type: b.name })" @click="((balance = b), (working = true))">{{ t('hoursWorked.enter') }}</AppButton>
          <AppButton v-if="data.canEdit && b.policyId && b.policyKind !== 'discretionary'" :aria-label="t('timeOff.adjustOf', { type: b.name })" @click="((balance = b), (adjusting = true))">{{ t('timeOff.adjust') }}</AppButton>
          <IconButton v-if="data.canEdit && b.policyId" icon="trash" :label="t('timeOff.end', { type: b.name })" @click="((balance = b), (removing = true))" />
        </div>
      </li>
    </ul>
    <RequestList class="mt-8" :employee="employee" :types="types" :may-ask="data.canEdit || session.access?.employeeId === employee" @changed="load" />
    <AssignDialog v-if="data.canEdit" v-model:open="giving" :employee="employee" :policies="data.policies" :today="data.today" :hired="data.hired" @saved="load" />
    <template v-if="balance">
      <EntriesDialog v-model:open="explaining" :employee="employee" :today="data.today" :balance="balance" />
      <AdjustDialog v-model:open="adjusting" :employee="employee" :today="data.today" :balance="balance" @saved="load" />
      <HoursDialog v-model:open="working" :employee="employee" :today="data.today" :balance="balance" @saved="load" />
      <RemoveDialog v-model:open="removing" :title="t('timeOff.end', { type: balance.name })" :text="t('timeOff.endText')"
        :remove="() => api.DELETE('/api/serenehr/1/employees/{id}/time-off/{type}/policy', { params: { path: { id: employee, type: balance!.typeId } } })" @removed="load" />
    </template>
  </template>
</template>
