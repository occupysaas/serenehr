<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import type { Schemas } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import FileInput from '../ui/FileInput.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { MAX_FILE_BYTES } from './format'

// Uploads one file into a category the viewer may edit.
const props = defineProps<{ employee: string; categories: Schemas['EmployeeFileFolder'][]; defaultCategory?: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const category = ref('')
const fileName = ref('')
const autoName = ref('')
const share = ref(false)
const chosen = ref<File>()
const round = ref(0)
const errors = ref<Record<string, string>>({})
const busy = ref(false)
const failed = ref('')

const uploadable = computed(() => props.categories.filter((c) => c.canUpload))
const options = computed(() => uploadable.value.map((c) => ({ value: c.id, label: c.isMedical ? `${c.name} (${t('files.medicalBadge')})` : c.name })))

watch(open, (shown) => {
  if (!shown) return
  round.value++
  category.value = props.defaultCategory && uploadable.value.some((c) => c.id === props.defaultCategory)
    ? props.defaultCategory
    : uploadable.value[0]?.id ?? ''
  fileName.value = ''
  autoName.value = ''
  share.value = false
  chosen.value = undefined
  errors.value = {}
  failed.value = ''
}, { immediate: true })

function choose(file: File | undefined) {
  chosen.value = file
  errors.value.file = ''
  if (file && (!fileName.value.trim() || fileName.value === autoName.value)) {
    fileName.value = file.name
    autoName.value = file.name
  }
}

async function save() {
  if (busy.value) return
  errors.value = {}
  failed.value = ''
  if (!category.value) errors.value.category = t('wrong.required')
  if (!chosen.value) errors.value.file = t('files.chooseFile')
  else if (chosen.value.size === 0) errors.value.file = t('files.emptyFile')
  else if (chosen.value.size > MAX_FILE_BYTES) errors.value.file = t('files.tooLarge')
  if (Object.keys(errors.value).length) return focusError(`#${form}`)

  const data = new FormData()
  data.set('category', category.value)
  if (fileName.value.trim()) data.set('fileName', fileName.value.trim())
  data.set('share', share.value ? 'yes' : 'no')
  data.set('file', chosen.value!)

  busy.value = true
  const reply = await fetch(`/api/serenehr/1/employees/${encodeURIComponent(props.employee)}/files`, {
    method: 'POST',
    body: data,
    credentials: 'same-origin',
  }).catch(() => undefined)
  busy.value = false
  if (reply?.ok) {
    open.value = false
    emit('saved')
  } else if (reply?.status === 413) {
    errors.value.file = t('files.tooLarge')
    await focusError(`#${form}`)
  } else {
    failed.value = keepingText(t, { error: await reply?.json().catch(() => undefined) })
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('files.upload')" :dirty="!!chosen || !!fileName">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :label="t('files.category')" :error="errors.category">
        <SelectInput v-model="category" :options="options" />
      </FormField>
      <FormField :key="round" :label="t('files.file')" :hint="t('files.sizeHint')" :error="errors.file">
        <FileInput @choose="choose" />
      </FormField>
      <FormField :label="t('files.name')" :hint="t('files.nameHint')">
        <TextInput v-model="fileName" maxlength="200" dir="auto" autocomplete="off" />
      </FormField>
      <CheckBox v-model="share" :label="t('files.shareWithEmployee')" :hint="t('files.shareHint')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'files.upload') }}</AppButton>
    </template>
  </AppDialog>
</template>
