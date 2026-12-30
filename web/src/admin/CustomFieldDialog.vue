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

// Creates or edits a standalone custom field. New fields default to sensitive = true.
const props = defineProps<{ field?: Schemas['CustomField']; types: string[]; groups: string[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const label = ref('')
const type = ref('text')
const group = ref('custom')
const required = ref(false)
const sensitive = ref(true)
const optionsText = ref('')
const before = ref('')
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref(false)

const state = () => JSON.stringify([label.value, type.value, group.value, required.value, sensitive.value, optionsText.value])
const dirty = computed(() => state() !== before.value)
const isList = computed(() => type.value === 'list' || type.value === 'multilist')

watch(open, (shown) => {
  if (!shown) return
  label.value = props.field?.label ?? ''
  type.value = props.field?.type ?? 'text'
  group.value = props.field?.group ?? 'custom'
  required.value = props.field?.required ?? false
  sensitive.value = props.field ? props.field.sensitive : true
  optionsText.value = ''
  errors.value = {}
  failed.value = false
  before.value = state()
}, { immediate: true })

const typeOptions = computed(() => props.types.map((k) => ({ value: k, label: t(`fieldType.${k}`) })))
const groupOptions = computed(() => props.groups.map((k) => ({ value: k, label: t(`group.${k}`) })))

async function save() {
  if (busy.value) return
  const nextErrors: Record<string, string> = {}
  const trimmedLabel = label.value.trim()
  if (!trimmedLabel) nextErrors.label = t('wrong.required')
  else if ([...trimmedLabel].length > 100) nextErrors.label = t('customFields.wrongName')
  const options = optionsText.value.split('\n').map((s) => s.trim()).filter(Boolean)
  if (!props.field && isList.value && options.some((o) => [...o].length > 100)) {
    nextErrors.options = t('customFields.wrongOption')
  }
  if (Object.keys(nextErrors).length) {
    errors.value = nextErrors
    return focusError(`#${form}`)
  }
  errors.value = {}
  busy.value = true
  failed.value = false
  const reply = await (props.field
    ? api.PUT('/api/serenehr/1/custom-fields/{id}', {
        params: { path: { id: props.field.id } },
        body: { label: trimmedLabel, group: group.value, required: required.value, sensitive: sensitive.value },
      })
    : api.POST('/api/serenehr/1/custom-fields', {
        body: { label: trimmedLabel, type: type.value, group: group.value, required: required.value, sensitive: sensitive.value, ...(isList.value ? { options } : {}) },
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
      if (key === 'label' || key === 'name') mapped.label = t('customFields.wrongName')
      else if (key === 'options' || key === 'values') mapped.options = t('customFields.wrongOption')
      else mapped[key] = t('wrong.other')
    }
    errors.value = mapped
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="field ? t('customFields.editField') : t('customFields.addField')" :dirty="dirty" wide>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow>
        <FormField :label="t('customFields.label')" :error="errors.label"><TextInput v-model="label" maxlength="100" dir="auto" autocomplete="off" /></FormField>
        <FormField v-if="!field" :label="t('customFields.fieldType')" :error="errors.type"><SelectInput v-model="type" :options="typeOptions" /></FormField>
        <FormField :label="t('customFields.section')" :error="errors.group"><SelectInput v-model="group" :options="groupOptions" /></FormField>
      </FormRow>
      <FormField v-if="!field && isList" :label="t('customFields.options')" :hint="t('customFields.optionsHint')" :error="errors.options">
        <TextArea v-model="optionsText" />
      </FormField>
      <CheckBox v-model="sensitive" :label="t('customFields.sensitive')" :hint="t('customFields.sensitiveHint')" />
      <CheckBox v-model="required" :label="t('customFields.required')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
