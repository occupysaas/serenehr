<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import CustomFieldDialog from './CustomFieldDialog.vue'
import CustomTableDialog from './CustomTableDialog.vue'
import TableColumnDialog from './TableColumnDialog.vue'

// Administrator settings for custom employee fields and custom tables (grid & history).
const { t } = useI18n()
const fieldsData = ref<Schemas['CustomFieldsList']>()
const tablesData = ref<Schemas['CustomTablesList']>()
const failed = ref(false)
const tab = ref('fields')
useTabs(() => [{ key: 'fields', label: t('customFields.fieldsTab') }, { key: 'tables', label: t('customFields.tablesTab') }], tab)

async function load() {
  failed.value = false
  const [f, tb] = await Promise.all([
    api.GET('/api/serenehr/1/custom-fields'),
    api.GET('/api/serenehr/1/custom-tables'),
  ]).catch(() => [])
  if (f?.data && tb?.data) {
    fieldsData.value = f.data
    tablesData.value = tb.data
  } else failed.value = true
}
void load()

const activeFields = computed(() => (fieldsData.value?.fields ?? []).filter((f) => !f.archived))
const archivedFields = computed(() => (fieldsData.value?.fields ?? []).filter((f) => f.archived))
const activeTables = computed(() => (tablesData.value?.tables ?? []).filter((tb) => !tb.archived))
const archivedTables = computed(() => (tablesData.value?.tables ?? []).filter((tb) => tb.archived))
const activeColumns = (tb: Schemas['CustomTable']) => tb.columns.filter((c) => !c.archived)
const archivedColumns = (tb: Schemas['CustomTable']) => tb.columns.filter((c) => c.archived)

const fieldDialog = ref(false)
const currentField = ref<Schemas['CustomField']>()
function editField(f?: Schemas['CustomField']) {
  currentField.value = f
  fieldDialog.value = true
}

async function archiveField(f: Schemas['CustomField']) {
  const reply = await api.POST('/api/serenehr/1/custom-fields/{id}/archive', { params: { path: { id: f.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

async function unarchiveField(f: Schemas['CustomField']) {
  const reply = await api.POST('/api/serenehr/1/custom-fields/{id}/unarchive', { params: { path: { id: f.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

const tableDialog = ref(false)
const currentTable = ref<Schemas['CustomTable']>()
function editTable(tb?: Schemas['CustomTable']) {
  currentTable.value = tb
  tableDialog.value = true
}

async function archiveTable(tb: Schemas['CustomTable']) {
  const reply = await api.POST('/api/serenehr/1/custom-tables/{id}/archive', { params: { path: { id: tb.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

async function unarchiveTable(tb: Schemas['CustomTable']) {
  const reply = await api.POST('/api/serenehr/1/custom-tables/{id}/unarchive', { params: { path: { id: tb.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

const colDialog = ref(false)
const colTable = ref<Schemas['CustomTable']>()
const currentCol = ref<Schemas['CustomTableColumn']>()
function editColumn(tb: Schemas['CustomTable'], c?: Schemas['CustomTableColumn']) {
  colTable.value = tb
  currentCol.value = c
  colDialog.value = true
}

async function archiveColumn(tb: Schemas['CustomTable'], c: Schemas['CustomTableColumn']) {
  const reply = await api.DELETE('/api/serenehr/1/custom-tables/{id}/fields/{fieldId}', { params: { path: { id: tb.id, fieldId: c.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

async function unarchiveColumn(tb: Schemas['CustomTable'], c: Schemas['CustomTableColumn']) {
  const reply = await api.POST('/api/serenehr/1/custom-tables/{id}/fields/{fieldId}/unarchive', { params: { path: { id: tb.id, fieldId: c.id } } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}

async function moveColumn(tb: Schemas['CustomTable'], index: number, by: number) {
  const ids = activeColumns(tb).map((c) => Number(c.id))
  const [moved] = ids.splice(index, 1)
  ids.splice(index + by, 0, moved!)
  const reply = await api.PATCH('/api/serenehr/1/custom-tables/{id}/fields/reorder', { params: { path: { id: tb.id } }, body: { columns: ids } }).catch(() => undefined)
  if (reply?.response.ok) await load()
}
</script>

<template>
  <PageHeader :title="t('customFields.title')" />
  <p class="mb-4 max-w-prose text-muted">{{ t('customFields.text') }}</p>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!fieldsData || !tablesData" />
  <template v-else>
    <TabList :label="t('customFields.title')" />
    <TabPanel tab="fields" class="max-w-3xl pt-4">
      <div class="mb-4"><AppButton variant="primary" @click="editField()">{{ t('customFields.addField') }}</AppButton></div>
      <EmptyState v-if="!activeFields.length" quiet :title="t('customFields.noFields')" :text="t('customFields.noFieldsText')" />
      <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('customFields.fieldsTab')">
        <li v-for="f in activeFields" :key="f.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
          <div class="min-w-0 grow wrap-anywhere">
            <p class="font-bold"><bdi>{{ f.label }}</bdi></p>
            <p class="text-sm text-muted">
              {{ t(`fieldType.${f.type}`) }} · {{ t(`group.${f.group}`) }}
              <template v-if="f.sensitive"> · {{ t('customFields.sensitiveBadge') }}</template>
              <template v-if="f.required"> · {{ t('customFields.required') }}</template>
            </p>
          </div>
          <AppButton :aria-label="t('people.editGroup', { group: f.label })" @click="editField(f)">{{ t('action.edit') }}</AppButton>
          <AppButton @click="archiveField(f)">{{ t('customFields.archive') }}</AppButton>
        </li>
      </ul>
      <section v-if="archivedFields.length" class="mt-8">
        <h2 class="mb-2 text-lg font-bold">{{ t('customFields.archived') }}</h2>
        <ul class="divide-y divide-hair border-y border-hair">
          <li v-for="f in archivedFields" :key="f.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
            <div class="min-w-0 grow wrap-anywhere">
              <p class="font-bold"><bdi>{{ f.label }}</bdi></p>
              <p class="text-sm text-muted">{{ t(`fieldType.${f.type}`) }} · {{ t(`group.${f.group}`) }}</p>
            </div>
            <AppButton @click="unarchiveField(f)">{{ t('customFields.unarchive') }}</AppButton>
          </li>
        </ul>
      </section>
    </TabPanel>

    <TabPanel tab="tables" class="max-w-3xl pt-4">
      <div class="mb-4"><AppButton variant="primary" @click="editTable()">{{ t('customFields.addTable') }}</AppButton></div>
      <EmptyState v-if="!activeTables.length" quiet :title="t('customFields.noTables')" :text="t('customFields.noTablesText')" />
      <section v-for="tb in activeTables" v-else :key="tb.id" class="mb-8">
        <div class="mb-2 flex min-h-11 flex-wrap items-center gap-3">
          <h2 class="min-w-0 grow text-lg font-bold wrap-anywhere"><bdi>{{ tb.label }}</bdi></h2>
          <span class="rounded bg-tag px-2 py-0.5 text-sm">{{ t(`tableKind.${tb.kind}`) }}</span>
          <span v-if="!tb.allowEdits" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('customFields.adminsOnly') }}</span>
          <AppButton :aria-label="t('people.editGroup', { group: tb.label })" @click="editTable(tb)">{{ t('action.edit') }}</AppButton>
          <AppButton @click="editColumn(tb)">{{ t('customFields.addColumn') }}</AppButton>
          <AppButton @click="archiveTable(tb)">{{ t('customFields.archive') }}</AppButton>
        </div>
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="tb.label">
          <li v-for="(c, i) in activeColumns(tb)" :key="c.id" class="flex flex-wrap items-center gap-x-2 gap-y-1 py-2">
            <div class="min-w-0 grow wrap-anywhere">
              <p class="font-bold"><bdi>{{ c.label }}</bdi></p>
              <p class="text-sm text-muted">
                {{ t(`fieldType.${c.type}`) }}
                <template v-if="c.sensitive"> · {{ t('customFields.sensitiveBadge') }}</template>
                <template v-if="c.required"> · {{ t('customFields.required') }}</template>
                <template v-if="c.sortField"> · {{ t('customFields.sortColumn') }}</template>
              </p>
            </div>
            <IconButton icon="up" :disabled="!i" :label="t('reports.moveUp', { name: c.label })" @click="moveColumn(tb, i, -1)" />
            <IconButton icon="down" :disabled="i === activeColumns(tb).length - 1" :label="t('reports.moveDown', { name: c.label })" @click="moveColumn(tb, i, 1)" />
            <IconButton icon="edit" :label="t('people.editGroup', { group: c.label })" @click="editColumn(tb, c)" />
            <IconButton icon="trash" :label="t('customFields.archiveColumn', { name: c.label })" @click="archiveColumn(tb, c)" />
          </li>
        </ul>
        <details v-if="archivedColumns(tb).length" class="mt-2">
          <summary class="min-h-6 cursor-pointer py-1 text-sm text-muted">{{ t('customFields.archivedColumns') }} ({{ archivedColumns(tb).length }})</summary>
          <ul class="divide-y divide-hair border-y border-hair">
            <li v-for="c in archivedColumns(tb)" :key="c.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
              <div class="min-w-0 grow wrap-anywhere">
                <p class="font-bold"><bdi>{{ c.label }}</bdi></p>
                <p class="text-sm text-muted">{{ t(`fieldType.${c.type}`) }}</p>
              </div>
              <AppButton @click="unarchiveColumn(tb, c)">{{ t('customFields.unarchive') }}</AppButton>
            </li>
          </ul>
        </details>
      </section>
      <section v-if="archivedTables.length" class="mt-8">
        <h2 class="mb-2 text-lg font-bold">{{ t('customFields.archivedTables') }}</h2>
        <ul class="divide-y divide-hair border-y border-hair">
          <li v-for="tb in archivedTables" :key="tb.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
            <div class="min-w-0 grow wrap-anywhere">
              <p class="font-bold"><bdi>{{ tb.label }}</bdi></p>
              <p class="text-sm text-muted">{{ t(`tableKind.${tb.kind}`) }}</p>
            </div>
            <AppButton @click="unarchiveTable(tb)">{{ t('customFields.unarchive') }}</AppButton>
          </li>
        </ul>
      </section>
    </TabPanel>

    <CustomFieldDialog v-model:open="fieldDialog" :field="currentField" :types="fieldsData.types" :groups="fieldsData.groups" @saved="load" />
    <CustomTableDialog v-model:open="tableDialog" :table="currentTable" :types="tablesData.types" @saved="load" />
    <TableColumnDialog v-if="colTable" v-model:open="colDialog" :table="colTable" :column="currentCol" :types="tablesData.types" @saved="load" />
  </template>
</template>
