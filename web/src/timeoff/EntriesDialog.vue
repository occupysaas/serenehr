<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { showAmount, showRange } from './amounts'

// Explains a balance: everything that was added or taken, with the balance after it.
const props = defineProps<{ employee: string; today: string; balance: Schemas['TimeOffBalance'] }>()
const open = defineModel<boolean>('open', { required: true })
const { t } = useI18n()
const data = ref<{ entries: Schemas['TimeOffEntry'][]; hasMore: boolean }>()
const failed = ref(false)
const page = ref(1)
let latest = 0
async function load(to = page.value) {
  const mine = ++latest
  page.value = to
  data.value = undefined
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/employees/{id}/time-off/{type}/entries', { params: { path: { id: props.employee, type: props.balance.typeId }, query: { page: to } } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  failed.value = !reply?.data
}
function what(e: Schemas['TimeOffEntry']) {
  if (e.kind === 'used') return t('timeOff.used')
  if (e.kind === 'adjustment') return t('timeOff.adjustedBy', { name: e.by ?? t('history.someone') })
  if (e.hours) return t('hoursWorked.for', { hours: showAmount(e.hours, 'hours') })
  if (e.kind === 'accrued') return e.from && e.to ? t('accrual.earnedFor', { range: showRange(t, e.from, e.to) }) : t('accrual.earned')
  // A cut takes time away. What gives it back corrects one.
  if (e.kind === 'expired' && !e.amount.startsWith('-')) return t('entryKind.corrected')
  return t(`entryKind.${e.kind}`)
}
watch(open, (shown) => {
  if (shown) void load(1)
}, { immediate: true })
</script>

<template>
  <AppDialog v-model:open="open" :title="t('timeOff.entriesOf', { type: balance.name })" wide>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!data" />
    <p v-else-if="!data.entries.length" class="text-muted">{{ t('timeOff.noEntries') }}</p>
    <ol v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="e in data.entries" :key="e.id" class="flex items-start gap-4 py-3">
        <div class="min-w-0 grow">
          <p class="flex flex-wrap items-center gap-x-3 font-bold">{{ showDate(e.date) }}<span v-if="e.date > today" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('history.future') }}</span></p>
          <p class="text-muted wrap-anywhere">{{ what(e) }}</p>
          <p v-if="e.kind === 'opening'" class="text-muted">{{ t('timeOff.openingText') }}</p>
          <p v-if="e.note" class="whitespace-pre-line wrap-anywhere"><bdi>{{ e.note }}</bdi></p>
        </div>
        <div class="shrink-0 text-end">
          <p class="font-bold"><bdi>{{ showAmount(e.amount, balance.units, true) }}</bdi></p>
          <p class="text-sm text-muted">{{ t('timeOff.after', { amount: showAmount(e.balance, balance.units) }) }}</p>
        </div>
      </li>
    </ol>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="load(page - 1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="load(page + 1)">{{ t('pager.next') }}</AppButton>
    </nav>
  </AppDialog>
</template>
