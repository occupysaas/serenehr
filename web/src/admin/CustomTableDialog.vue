<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

// Creates or edits a custom table (either undated grid or dated history).
const props = defineProps<{ table?: Schemas['CustomTable']; types: string[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()

interface DraftColumn {
  key: number
  name: string
  type: string
  required: boolean
  sensitive: boolean
  optionsText: string
}

let seq = 0
const newCol = (): DraftColumn => ({ key: ++seq, name: '', type: 'text', required: false, sensitive: true, optionsText: '' })

const label = ref('')
const kind = ref<string>('grid')
const sortDirection = ref<string>('asc')
const allowEdits = ref(true)
const columns = ref<DraftColumn[]>([])
const before = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref(false)

const state = () => JSON.stringify([label.value, kind.value, sortDirection.value, allowEdits.value, columns.value.map(({ key: _, ...c }) => c)])
const dirty = computed(() => state() !== before.value)
const typeOptions = computed(() => props.types.map((k) => ({ value: k, label: t(`fieldType.${k}`) })))

watch(open, (shown) => {
  if (!shown) return
  label.value = props.table?.label ?? ''
  kind.value = props.table?.kind ?? 'grid'
  sortDirection.value = props.table?.sortDirection ?? 'asc'
  allowEdits.value = props.table ? props.table.allowEdits : true
  columns.value = props.table ? [] : [newCol()]
  errors.value = {}
  failed.value = false
  before.value = state()
}, { immediate: true })

async function save() {
  if (busy.value) return
  const nextErrors: Record<string, string> = {}
  const trimmedLabel = label.value.trim()
  if (!trimmedLabel) nextErrors.label = t('wrong.required')
  else if ([...trimmedLabel].length > 100) nextErrors.label = t('customFields.wrongName')
  if (!props.table) {
    if (!columns.value.length) nextErrors.columns = t('wrong.required')
    columns.value.forEach((c, i) => {
      const colName = c.name.trim()
      if (!colName) nextErrors[`col_${i}`] = t('wrong.required')
      else if ([...colName].length > 100) nextErrors[`col_${i}`] = t('customFields.wrongName')
      if (c.type === 'list' || c.type === 'multilist') {
        const opts = c.optionsText.split('\n').map((s) => s.trim()).filter(Boolean)
        if (opts.some((o) => [...o].length > 100)) nextErrors[`colOpts_${i}`] = t('customFields.wrongOption')
      }
    })
  }
  if (Object.keys(nextErrors).length) {
    errors.value = nextErrors
    return focusError(`#${form}`)
  }
  errors.value = {}
  busy.value = true
  failed.value = false
  const reply = await (props.table
    ? api.PUT('/api/serenehr/1/custom-tables/{id}', {
        params: { path: { id: props.table.id } },
        body: { label: trimmedLabel, sortDirection: sortDirection.value as 'asc' | 'desc', allowEdits: allowEdits.value },
      })
    : api.POST('/api/serenehr/1/custom-tables', {
        body: {
          label: trimmedLabel,
          kind: kind.value as 'grid' | 'history',
          sortDirection: sortDirection.value as 'asc' | 'desc',
          allowEdits: allowEdits.value,
          columns: columns.value.map((c) => ({
            name: c.name.trim(),
            type: c.type,
            required: c.required,
            sensitive: c.sensitive,
            ...(c.type === 'list' || c.type === 'multilist' ? { values: c.optionsText.split('\n').map((s) => s.trim()).filter(Boolean) } : {}),
          })),
        },
      })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
    return
  }
  const fields = (reply?.error as Schemas['Error'] | undefined)?.error.fields
  if (fields && Object.keys(fields).length) {
    const mapped: Record<string, string> = {}
    for (const key of Object.keys(fields)) {
      if (key === 'label') mapped.label = t('customFields.wrongName')
      else if (key === 'name') mapped.col_0 = t('customFields.wrongName')
      else if (key === 'values') {
        const idx = columns.value.findIndex((c) => c.type === 'list' || c.type === 'multilist')
        mapped[idx >= 0 ? `colOpts_${idx}` : 'label'] = t('customFields.wrongOption')
      } else mapped[key] = t('wrong.other')
    }
    errors.value = mapped
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="table ? t('customFields.editTable') : t('customFields.addTable')" :dirty="dirty" large>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow>
        <FormField :label="t('customFields.tableName')" :error="errors.label"><TextInput v-model="label" maxlength="100" dir="auto" autocomplete="off" /></FormField>
        <FormField v-if="!table" :label="t('customFields.tableKind')" :hint="t(`tableKindHint.${kind}`)">
          <SelectInput v-model="kind" :options="[{ value: 'grid', label: t('tableKind.grid') }, { value: 'history', label: t('tableKind.history') }]" />
        </FormField>
        <FormField :label="t('reports.order')">
          <SelectInput v-model="sortDirection" :options="[{ value: 'asc', label: t('reports.up') }, { value: 'desc', label: t('reports.down') }]" />
        </FormField>
      </FormRow>
      <CheckBox v-model="allowEdits" :label="t('customFields.allowEdits')" class="mb-4" />
      <template v-if="!table">
        <div class="mb-2 flex items-center justify-between gap-4">
          <h3 class="text-lg font-bold">{{ t('customFields.columns') }}</h3>
          <AppButton @click="columns.push(newCol())">{{ t('customFields.addColumn') }}</AppButton>
        </div>
        <fieldset v-for="(c, i) in columns" :key="c.key" class="mb-4 rounded border border-hair p-4">
          <legend class="px-1 font-bold">{{ t('customFields.columnNumber', { n: i + 1 }) }}</legend>
          <FormRow>
            <FormField :label="t('customFields.label')" :error="errors[`col_${i}`]"><TextInput v-model="c.name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
            <FormField :label="t('customFields.fieldType')"><SelectInput v-model="c.type" :options="typeOptions" /></FormField>
          </FormRow>
          <FormField v-if="c.type === 'list' || c.type === 'multilist'" :label="t('customFields.options')" :hint="t('customFields.optionsHint')" :error="errors[`colOpts_${i}`]">
            <TextArea v-model="c.optionsText" />
          </FormField>
          <div class="flex flex-wrap items-center justify-between gap-4">
            <div>
              <CheckBox v-model="c.sensitive" :label="t('customFields.sensitive')" />
              <CheckBox v-model="c.required" :label="t('customFields.required')" />
            </div>
            <IconButton v-if="columns.length > 1" icon="trash" :label="t('customFields.removeColumn', { n: i + 1 })" @click="columns.splice(i, 1)" />
          </div>
        </fieldset>
      </template>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
