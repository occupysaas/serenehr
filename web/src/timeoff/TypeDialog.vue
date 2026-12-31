<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import FormDialog from '../ui/FormDialog.vue'
import type { Units } from './amounts'

// Adds, renames or archives a category of time off.
const props = defineProps<{ type?: Schemas['TimeOffType'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const name = ref('')
const units = ref<string>('days')
const archived = ref(false)
const error = ref('')
watch(open, (shown) => {
  if (!shown) return
  name.value = props.type?.name ?? ''
  units.value = props.type?.units ?? 'days'
  archived.value = props.type?.archived ?? false
  error.value = ''
}, { immediate: true })
const dirty = computed(() => name.value !== (props.type?.name ?? '') || units.value !== (props.type?.units ?? 'days') || archived.value !== (props.type?.archived ?? false))
function save() {
  error.value = name.value.trim() ? '' : t('wrong.required')
  if (error.value) return
  const body = { name: name.value.trim(), units: units.value as Units, archived: archived.value }
  return props.type ? api.PUT('/api/serenehr/1/time-off/types/{id}', { params: { path: { id: props.type.id } }, body }) : api.POST('/api/serenehr/1/time-off/types', { body })
}
function refused(status: number) {
  if (status === 409) error.value = t('lists.taken')
  return status === 409
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(type ? 'timeOff.editType' : 'timeOff.addType')" :dirty="dirty" :save="save" :refused="refused" @saved="$emit('saved')">
    <FormField :label="t('holidays.name')" :error="error"><TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
    <FormField v-if="!type?.unitsFixed" :label="t('timeOff.units')" :hint="t('timeOff.unitsHint')"><SelectInput v-model="units" :options="[{ value: 'days', label: t('timeOff.days') }, { value: 'hours', label: t('timeOff.hours') }]" /></FormField>
    <CheckBox v-if="type" v-model="archived" :label="t('lists.archive')" :hint="t('timeOff.archiveHint')" />
  </FormDialog>
</template>
