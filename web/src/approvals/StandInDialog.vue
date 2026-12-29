<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SearchInput from '../ui/SearchInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'

// Chooses who decides while someone is away: oneself, or for administrators anyone.
const props = defineProps<{ own: string; anyone: boolean }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const people = ref<Choice[]>([])
const employee = ref('')
const standIn = ref('')
const starts = ref('')
const ends = ref('')
const wrong = ref<Record<string, string>>({})
watch(open, async (shown) => {
  if (!shown) return
  employee.value = props.own
  standIn.value = starts.value = ends.value = ''
  wrong.value = {}
  const reply = await api.GET('/api/serenehr/1/directory').catch(() => undefined)
  people.value = (reply?.data?.people ?? []).map((p) => ({ value: p.id, label: p.name, name: p.name }))
}, { immediate: true })
const others = computed(() => people.value.filter((p) => p.value !== employee.value))
const dirty = computed(() => employee.value !== props.own || !!(standIn.value || starts.value || ends.value))
async function send() {
  const reply = await api.POST('/api/serenehr/1/stand-ins', { body: { employeeId: employee.value, standInId: standIn.value, starts: starts.value, ends: ends.value } })
  const fields = reply.error?.error.fields
  if (fields?.standInId) wrong.value.standIn = t('standIns.noAccount')
  if (fields?.ends) wrong.value.ends = t('standIns.endsHint')
  return reply
}
function save() {
  wrong.value = {}
  if (!employee.value) wrong.value.employee = t('wrong.required')
  if (!standIn.value) wrong.value.standIn = t('wrong.required')
  if (!starts.value) wrong.value.starts = t('wrong.date')
  if (!ends.value) wrong.value.ends = t('wrong.date')
  else if (ends.value < starts.value) wrong.value.ends = t('standIns.endsHint')
  if (!Object.keys(wrong.value).length) return send()
}
function refused(status: number) {
  if (status === 409) wrong.value.starts = t('standIns.taken')
  return Object.keys(wrong.value).length > 0
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('standIns.add')" :dirty="dirty" :save="save" :refused="refused" @saved="$emit('saved')">
    <FormField v-if="anyone" :label="t('standIns.away')" :error="wrong.employee"><SearchInput v-model="employee" :options="people" people /></FormField>
    <FormField :label="t('standIns.who')" :hint="t('standIns.whoHint')" :error="wrong.standIn"><SearchInput v-model="standIn" :options="others" people /></FormField>
    <FormRow>
      <FormField :label="t('holidays.first')" :error="wrong.starts"><TextInput v-model="starts" type="date" /></FormField>
      <FormField :label="t('holidays.last')" :error="wrong.ends"><TextInput v-model="ends" type="date" /></FormField>
    </FormRow>
  </FormDialog>
</template>
