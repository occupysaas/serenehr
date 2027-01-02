<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Renames, moves, or updates sharing on an existing employee file.
const props = defineProps<{
  employee: string
  file: Schemas['EmployeeFileItem']
  categories: Schemas['EmployeeFileFolder'][]
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const name = ref('')
const categoryId = ref('')
const share = ref(false)
const error = ref('')
const busy = ref(false)
const failed = ref('')

const targets = computed(() =>
  props.categories.filter((c) => c.id === props.file.categoryId || c.canUpload)
    .map((c) => ({ value: c.id, label: c.isMedical ? `${c.name} (${t('files.medicalBadge')})` : c.name })),
)

watch(open, (shown) => {
  if (!shown) return
  name.value = props.file.name
  categoryId.value = props.file.categoryId
  share.value = props.file.shareWithEmployee
  error.value = ''
  failed.value = ''
}, { immediate: true })

const dirty = computed(() => name.value !== props.file.name || categoryId.value !== props.file.categoryId || share.value !== props.file.shareWithEmployee)

async function save() {
  if (busy.value) return
  const trimmed = name.value.trim()
  error.value = trimmed ? '' : t('wrong.required')
  if (error.value) return focusError(`#${form}`)
  const body: Schemas['EmployeeFilePatch'] = {}
  if (trimmed !== props.file.name) body.name = trimmed
  if (categoryId.value !== props.file.categoryId) body.categoryId = categoryId.value
  if (share.value !== props.file.shareWithEmployee) body.shareWithEmployee = share.value
  if (!Object.keys(body).length) {
    open.value = false
    return
  }
  busy.value = true
  failed.value = ''
  const reply = await api.PATCH('/api/serenehr/1/employees/{id}/files/{fileId}', {
    params: { path: { id: props.employee, fileId: props.file.id } },
    body,
  }).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else {
    failed.value = keepingText(t, reply)
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('files.editFile')" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :label="t('files.name')" :error="error">
        <TextInput v-model="name" maxlength="200" dir="auto" autocomplete="off" />
      </FormField>
      <FormField :label="t('files.category')">
        <SelectInput v-model="categoryId" :options="targets" />
      </FormField>
      <CheckBox v-model="share" :label="t('files.shareWithEmployee')" :hint="t('files.shareHint')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
