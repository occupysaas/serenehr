<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextArea from '../ui/TextArea.vue'
import FieldInput from './FieldInput.vue'
import { problem, type ProfileField } from './fields'

// Changes the fields of one group, or without an employee adds one. Some fields of one's own
// record are only asked for: `asked` has what already waits, with its `note`.
const props = defineProps<{ title: string; fields: ProfileField[]; employee?: string; asked?: Record<string, string | null>; note?: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string, result?: { changed: string[]; asked: string[] }] }>()
const { t } = useI18n()
const values = ref<Record<string, string>>({})
const before = ref<Record<string, string>>({})
const note = ref('')
const errors = ref<Record<string, string>>({})
// Several of these dialogs can be on a page, and a button submits the form with its id.
const form = useId()
const busy = ref(false)
const failed = ref(false)
watch(open, (shown) => {
  if (!shown) return
  before.value = Object.fromEntries(props.fields.map((f) => [f.name, (f.asks && props.asked && f.name in props.asked ? props.asked[f.name] : f.value) ?? '']))
  note.value = props.note ?? ''
  values.value = { ...before.value }
  errors.value = {}
  failed.value = false
}, { immediate: true })
const changed = computed(() => props.fields.filter((f) => values.value[f.name] !== before.value[f.name]))
const asks = computed(() => changed.value.some((f) => f.asks))

async function refuse(names: string[]) {
  errors.value = Object.fromEntries(props.fields.filter((f) => names.includes(f.name)).map((f) => [f.name, problem(t, f, values.value[f.name] ?? '')]))
  await focusError(`#${form}`)
}
async function ask(id: string, fields: Record<string, string | null>) {
  const reply = await api.POST('/api/serenehr/1/employees/{id}/details', { params: { path: { id } }, body: { fields, note: note.value.trim() } }).catch(() => undefined)
  busy.value = false
  if (reply?.data) {
    open.value = false
    emit('saved', id, reply.data)
    return
  }
  await explain(reply?.error?.error.fields)
}
async function explain(fields: Record<string, string> = {}) {
  const wrong = Object.keys(fields).filter((name) => props.fields.some((f) => f.name === name))
  if (wrong.length) await refuse(wrong)
  else failed.value = true
}
async function save() {
  if (busy.value) return
  const empty = props.fields.filter((f) => f.required && !values.value[f.name]?.trim()).map((f) => f.name)
  if (empty.length) return refuse(empty)
  if (props.employee && !changed.value.length) return void (open.value = false)
  busy.value = true
  failed.value = false
  const body = Object.fromEntries(changed.value.map((f) => [f.name, values.value[f.name] || null])) as Record<string, string>
  if (props.employee && asks.value) return ask(props.employee, body)
  const reply = await (props.employee
    ? api.POST('/api/v1/employees/{id}', { params: { path: { id: props.employee } }, body })
    : api.POST('/api/v1/employees', { body: body as { firstName: string; lastName: string } })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.data) {
    open.value = false
    emit('saved', reply.data.id)
    return
  }
  await explain(reply?.error?.error.fields)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" :dirty="changed.length > 0" wide>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow><FieldInput v-for="f in fields" :key="f.name" v-model="values[f.name]!" :field="f" :hint="f.asks ? t('details.needsApproval') : undefined" :error="errors[f.name]" /></FormRow>
      <FormField v-if="asks" :label="t('timeOff.note')" :hint="t('details.noteHint')"><TextArea v-model="note" maxlength="1000" /></FormField>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : employee ? 'action.save' : 'people.add') }}</AppButton>
    </template>
  </AppDialog>
</template>
