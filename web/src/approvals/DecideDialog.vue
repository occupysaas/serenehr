<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextArea from '../ui/TextArea.vue'

// Approves a request, or refuses it with a note. `impossible` explains why it can't be approved
// anymore.
const props = defineProps<{ send: (note: string) => Promise<{ response: Response }>; approve: boolean; title: string; impossible: string }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const note = ref('')
const error = ref('')
watch(open, () => (note.value = error.value = ''))
function save() {
  error.value = props.approve || note.value.trim() ? '' : t('wrong.required')
  if (error.value) return
  return props.send(note.value.trim())
}
function refused(status: number) {
  // 400: what it is about changed. 403 and 409: it doesn't wait for this person anymore.
  if (status === 400) error.value = props.impossible
  if (status === 403 || status === 409) error.value = t('requests.over')
  return !!error.value
}
</script>

<template>
  <FormDialog v-model:open="open" :title="title" :dirty="!!note" :save="save" :refused="refused" :action="t(approve ? 'waiting.approve' : 'waiting.refuse')" @saved="$emit('saved')">
    <FormField :label="t('timeOff.note')" :hint="t(approve ? 'waiting.noteHint' : 'waiting.whyHint')" :error="error"><TextArea v-model="note" maxlength="1000" /></FormField>
  </FormDialog>
</template>
