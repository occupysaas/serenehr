<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import RemoveDialog from './RemoveDialog.vue'
import RowDialog from './RowDialog.vue'
import { choiceName, fieldLabel, showDate, showTime, tableLabel } from './fields'
import { showWeek } from './week'

// Job, pay, employment status, and custom history or grid tables of one employee.
const props = defineProps<{ employee: string }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
type Table = Schemas['HistoryTable']
type Row = Schemas['HistoryRow']
const tables = ref<Table[]>()
const failed = ref(false)
async function load() {
  failed.value = false
  const id = props.employee
  const reply = await api.GET('/api/serenehr/1/employees/{id}/history', { params: { path: { id } } }).catch(() => undefined)
  if (id !== props.employee) return
  tables.value = reply?.data?.tables
  failed.value = !reply?.data
}
watch(() => props.employee, load, { immediate: true })

const editing = ref(false)
const removing = ref(false)
const table = ref<Table>()
const row = ref<Row>()
function edit(of: Table, one?: Row) {
  table.value = of
  row.value = one
  editing.value = true
}
function remove(of: Table, one: Row) {
  table.value = of
  row.value = one
  removing.value = true
}
function saved() {
  void load()
  emit('changed')
}
function show(of: Table, name: string, value: string) {
  const type = of.columns.find((c) => c.name === name)?.type
  if (type === 'list') return choiceName(t, value)
  if (type === 'week') return showWeek(value)
  if (type === 'date') return showDate(value)
  if (type === 'checkbox') return value === 'true' ? t('customFields.yes') : value === 'false' ? t('customFields.no') : value
  if (type === 'percentage') return `${value}%`
  return value
}
// Values in the order of the columns, without the empty ones.
const values = (of: Table, all: Record<string, string | null>) => of.columns.filter((c) => all[c.name]).map((c) => ({ name: c.name, label: fieldLabel(t, { name: c.field, label: c.label }), text: show(of, c.name, all[c.name]!) }))
</script>

<template>
  <LoadingSpinner v-if="!tables && !failed" />
  <EmptyState v-else-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <section v-for="of in tables" v-else :key="of.name" class="mb-6">
    <div class="mb-2 flex min-h-11 flex-wrap items-center gap-4">
      <h3 class="grow text-lg font-bold">{{ tableLabel(t, of) }}</h3>
      <AppButton v-if="of.canAdd" :aria-label="t('history.addTo', { table: tableLabel(t, of) })" @click="edit(of)">{{ t('history.add') }}</AppButton>
    </div>
    <p v-if="!of.rows.length" class="text-muted">{{ t(of.name === 'workWeek' ? 'week.none' : 'history.none') }}</p>
    <ol v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="one in of.rows" :key="one.id" class="flex items-start gap-4 py-3">
        <div class="min-w-0 grow">
          <p v-if="of.kind !== 'grid' && one.date" class="mb-1 flex flex-wrap items-center gap-x-3 font-bold">
            {{ t('history.from', { date: showDate(one.date) }) }}
            <span v-if="one.state && one.state !== 'past'" class="rounded px-2 py-0.5 text-sm" :class="one.state === 'current' ? 'bg-selected text-selected-ink' : 'bg-tag'">{{ t(`history.${one.state}`) }}</span>
          </p>
          <dl class="flex flex-wrap gap-x-6 gap-y-1">
            <div v-for="v in values(of, one.values)" :key="v.name" class="min-w-0"><dt class="text-sm text-muted">{{ v.label }}</dt><dd class="wrap-anywhere"><bdi>{{ v.text }}</bdi></dd></div>
          </dl>
        </div>
        <div v-if="of.canAdd" class="flex shrink-0">
          <IconButton icon="edit" :label="of.kind === 'grid' ? t('customFields.editRow') : t('history.correct', { date: showDate(one.date) })" @click="edit(of, one)" />
          <IconButton icon="trash" :label="of.kind === 'grid' ? t('customFields.removeRow') : t('history.remove', { date: showDate(one.date) })" @click="remove(of, one)" />
        </div>
      </li>
    </ol>
    <details v-if="of.changes.length" class="mt-2">
      <summary class="min-h-6 cursor-pointer py-1 text-muted">{{ t('history.before', of.changes.length) }}</summary>
      <ul class="grid gap-3 py-2 ps-4">
        <li v-for="(c, i) in of.changes" :key="i">
          <p class="text-sm text-muted">{{ t(c.removed ? 'history.removedBy' : 'history.correctedBy', { name: c.by ?? t('history.someone'), time: showTime(c.at) }) }}</p>
          <p class="wrap-anywhere"><bdi>{{ [...(c.before.date ? [t('history.from', { date: showDate(c.before.date) })] : []), ...values(of, c.before).map((v) => `${v.label}: ${v.text}`)].join(' · ') }}</bdi></p>
        </li>
      </ul>
    </details>
  </section>
  <RowDialog v-if="table" v-model:open="editing" :employee="employee" :table="table" :row="row" @saved="saved" />
  <RemoveDialog v-if="table && row" v-model:open="removing" :title="t('history.removeTitle')" :text="table.kind === 'grid' ? t('customFields.removeRowText') : t('history.removeText', { date: showDate(row.date) })"
    :remove="() => api.DELETE('/api/v1/employees/{id}/tables/{table}/{rowId}', { params: { path: { id: employee, table: table!.name, rowId: row!.id } } })" @removed="saved" />
</template>
