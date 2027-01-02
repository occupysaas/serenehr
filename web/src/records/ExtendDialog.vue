<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

// Moves the day by which to answer, once.
const props = defineProps<{ request: Schemas['RecordsRequest'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const until = ref('')
const reason = ref('')
const tried = ref(false)
const over = ref(false)
watch(open, () => {
  until.value = props.request.mostUntil
  reason.value = ''
  tried.value = over.value = false
}, { immediate: true })
const wrong = () => until.value <= props.request.answerBy || until.value > props.request.mostUntil
function save() {
  tried.value = true
  over.value = false
  if (wrong() || !reason.value.trim()) return
  return api.POST('/api/serenehr/1/records/requests/{id}/extend', { params: { path: { id: props.request.id } }, body: { until: until.value, reason: reason.value.trim() } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('recordsRequest.extend')" :dirty="until !== request.mostUntil || !!reason" :save="save" :refused="(status) => (over = status === 409)" @saved="emit('saved')">
    <p class="mb-4">{{ t('recordsRequest.extendText') }}</p>
    <FormField :label="t('copy.extendedTo')" :hint="t('recordsRequest.atMost', { day: showDate(request.mostUntil) })" :error="tried && wrong() ? t('recordsRequest.wrongUntil') : undefined"><TextInput v-model="until" type="date" :max="request.mostUntil" /></FormField>
    <FormField :label="t('copy.reason')" :error="tried && !reason.trim() ? t('wrong.required') : undefined"><TextArea v-model="reason" maxlength="1000" /></FormField>
    <div role="alert"><p v-if="over" class="font-bold text-accent">{{ t('recordsRequest.over') }}</p></div>
  </FormDialog>
</template>
