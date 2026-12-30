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
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

// Adds or edits a column on an existing custom table. New columns default to sensitive = true.
const props = defineProps<{ table: Schemas['CustomTable']; column?: Schemas['CustomTableColumn']; types: string[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const label = ref('')
const type = ref('text')
const required = ref(false)
const sensitive = ref(true)
const sortField = ref(false)
const optionsText = ref('')
const before = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref(false)

const state = () => JSON.stringify([label.value, type.value, required.value, sensitive.value, sortField.value, optionsText.value])
const dirty = computed(() => state() !== before.value)
const isList = computed(() => type.value === 'list' || type.value === 'multilist')
const typeOptions = computed(() => props.types.map((k) => ({ value: k, label: t(`fieldType.${k}`) })))

watch(open, (shown) => {
  if (!shown) return
  label.value = props.column?.label ?? ''
  type.value = props.column?.type ?? 'text'
  required.value = props.column?.required ?? false
  sensitive.value = props.column ? props.column.sensitive : true
  sortField.value = props.column?.sortField ?? false
  optionsText.value = ''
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
  const values = optionsText.value.split('\n').map((s) => s.trim()).filter(Boolean)
  if (!props.column && isList.value && values.some((o) => [...o].length > 100)) {
    nextErrors.values = t('customFields.wrongOption')
  }
  if (Object.keys(nextErrors).length) {
    errors.value = nextErrors
    return focusError(`#${form}`)
  }
  errors.value = {}
  busy.value = true
  failed.value = false
  const reply = await (props.column
    ? api.PUT('/api/serenehr/1/custom-tables/{id}/fields/{fieldId}', {
        params: { path: { id: props.table.id, fieldId: props.column.id } },
        body: { label: trimmedLabel, required: required.value, sensitive: sensitive.value, sortField: sortField.value },
      })
    : api.POST('/api/serenehr/1/custom-tables/{id}/fields', {
        params: { path: { id: props.table.id } },
        body: { name: trimmedLabel, type: type.value, required: required.value, sensitive: sensitive.value, sortField: sortField.value, ...(isList.value ? { values } : {}) },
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
      if (key === 'name' || key === 'label') mapped.label = t('customFields.wrongName')
      else if (key === 'values' || key === 'options') mapped.values = t('customFields.wrongOption')
      else mapped[key] = t('wrong.other')
    }
    errors.value = mapped
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="column ? t('customFields.editColumn') : t('customFields.addColumn')" :dirty="dirty" wide>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow>
        <FormField :label="t('customFields.label')" :error="errors.label"><TextInput v-model="label" maxlength="100" dir="auto" autocomplete="off" /></FormField>
        <FormField v-if="!column" :label="t('customFields.fieldType')" :error="errors.type"><SelectInput v-model="type" :options="typeOptions" /></FormField>
      </FormRow>
      <FormField v-if="!column && isList" :label="t('customFields.options')" :hint="t('customFields.optionsHint')" :error="errors.values">
        <TextArea v-model="optionsText" />
      </FormField>
      <CheckBox v-model="sensitive" :label="t('customFields.sensitive')" :hint="t('customFields.sensitiveHint')" />
      <CheckBox v-model="required" :label="t('customFields.required')" />
      <CheckBox v-model="sortField" :label="t('customFields.sortField')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
