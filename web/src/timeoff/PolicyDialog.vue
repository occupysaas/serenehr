<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import FormDialog from '../ui/FormDialog.vue'

// Adds, renames or archives a policy of a category.
const props = defineProps<{ type: Schemas['TimeOffType']; policy?: Schemas['TimeOffPolicy'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const name = ref('')
const kind = ref<string>('manual')
const archived = ref(false)
const error = ref('')
watch(open, (shown) => {
  if (!shown) return
  name.value = props.policy?.name ?? ''
  kind.value = 'manual'
  archived.value = props.policy?.archived ?? false
  error.value = ''
}, { immediate: true })
const dirty = computed(() => name.value !== (props.policy?.name ?? '') || kind.value !== 'manual' || archived.value !== (props.policy?.archived ?? false))
const kinds = computed(() => (['manual', 'discretionary'] as const).map((value) => ({ value, label: t(`timeOff.${value}`) })))
function save() {
  error.value = name.value.trim() ? '' : t('wrong.required')
  if (error.value) return
  return props.policy
    ? api.PUT('/api/serenehr/1/time-off/policies/{id}', { params: { path: { id: props.policy.id } }, body: { name: name.value.trim(), archived: archived.value } })
    : api.POST('/api/serenehr/1/time-off/types/{id}/policies', { params: { path: { id: props.type.id } }, body: { name: name.value.trim(), kind: kind.value as 'manual' } })
}
function refused(status: number) {
  if (status === 409) error.value = t('lists.taken')
  return status === 409
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(policy ? 'timeOff.editPolicy' : 'timeOff.addPolicyTo', { type: type.name })" :dirty="dirty" :save="save" :refused="refused" @saved="$emit('saved')">
    <FormField :label="t('holidays.name')" :error="error"><TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
    <FormField v-if="!policy" :label="t('timeOff.kind')" :hint="t('timeOff.kindHint')"><SelectInput v-model="kind" :options="kinds" /></FormField>
    <CheckBox v-else v-model="archived" :label="t('lists.archive')" :hint="t('timeOff.archiveHint')" />
  </FormDialog>
</template>
