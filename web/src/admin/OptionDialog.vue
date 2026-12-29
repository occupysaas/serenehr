<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'

// Adds a choice to a list, or renames or archives one.
const props = defineProps<{ list: Schemas['ListFieldDetail']; option?: Schemas['ListFieldOption'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const name = ref('')
const archived = ref(false)
const error = ref('')
const busy = ref(false)
const failed = ref(false)
watch(open, (shown) => {
  if (!shown) return
  name.value = props.option?.name ?? ''
  archived.value = props.option?.archived === 'yes'
  error.value = ''
  failed.value = false
}, { immediate: true })
const dirty = computed(() => name.value !== (props.option?.name ?? '') || archived.value !== (props.option?.archived === 'yes'))
async function save() {
  if (busy.value) return
  error.value = name.value.trim() ? '' : t('wrong.required')
  if (error.value) return focusError(`#${form}`)
  busy.value = true
  failed.value = false
  const reply = await api.PUT('/api/v1/meta/lists/{listFieldId}', {
    params: { path: { listFieldId: String(props.list.fieldId) } },
    body: { options: [{ ...(props.option && { id: props.option.id, archived: archived.value ? 'yes' as const : 'no' as const }), value: name.value.trim() }] },
  }).catch(() => undefined)
  busy.value = false
  if (reply?.data) {
    open.value = false
    emit('saved')
  } else if (reply?.response.status === 409) {
    error.value = t('lists.taken')
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(option ? 'lists.edit' : 'lists.add')" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :label="t(`field.${list.alias}`)" :error="error" :hint="option ? t('lists.renameHint') : undefined"><TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
      <CheckBox v-if="option" v-model="archived" :label="t('lists.archive')" :hint="t('lists.archiveHint')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
