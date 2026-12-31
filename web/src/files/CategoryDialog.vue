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

// Adds or updates a file category. Only administrators may mark or unmark medical categories.
const props = defineProps<{ category?: Schemas['FileCategory']; canMedical: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const name = ref('')
const isMedical = ref(false)
const archived = ref(false)
const error = ref('')
const conflict = ref('')
const busy = ref(false)
const failed = ref(false)

watch(open, (shown) => {
  if (!shown) return
  name.value = props.category?.name ?? ''
  isMedical.value = props.category?.isMedical ?? false
  archived.value = props.category?.archived ?? false
  error.value = ''
  conflict.value = ''
  failed.value = false
}, { immediate: true })

const dirty = computed(() =>
  name.value !== (props.category?.name ?? '')
  || isMedical.value !== (props.category?.isMedical ?? false)
  || archived.value !== (props.category?.archived ?? false),
)

async function save() {
  if (busy.value) return
  error.value = name.value.trim() ? '' : t('wrong.required')
  conflict.value = ''
  if (error.value) return focusError(`#${form}`)
  busy.value = true
  failed.value = false
  const reply = await (props.category
    ? api.PUT('/api/serenehr/1/file-categories/{id}', {
        params: { path: { id: props.category.id } },
        body: { name: name.value.trim(), ...(props.canMedical ? { isMedical: isMedical.value } : {}), archived: archived.value },
      })
    : api.POST('/api/serenehr/1/file-categories', {
        body: { name: name.value.trim(), isMedical: props.canMedical ? isMedical.value : false },
      })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else if (reply?.response.status === 409) {
    conflict.value = t('files.medicalHasFiles')
  } else if (reply?.error?.error.fields?.name) {
    error.value = t('lists.taken')
    await focusError(`#${form}`)
  } else {
    failed.value = true
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(category ? 'files.editCategory' : 'files.addCategory')" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :label="t('files.categoryName')" :error="error">
        <TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" />
      </FormField>
      <CheckBox v-if="canMedical" v-model="isMedical" :label="t('files.isMedical')" :hint="t('files.isMedicalHint')" />
      <CheckBox v-if="category" v-model="archived" :label="t('lists.archive')" :hint="t('lists.archiveHint')" />
      <div role="alert">
        <p v-if="conflict" class="font-bold text-accent">{{ conflict }}</p>
        <p v-else-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p>
      </div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
