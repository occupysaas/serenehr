<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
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
const multiValues = ref<Record<string, string[]>>({})
const beforeMulti = ref<Record<string, string[]>>({})
const note = ref('')
const errors = ref<Record<string, string>>({})
// Several of these dialogs can be on a page, and a button submits the form with its id.
const form = useId()
const busy = ref(false)
const failed = ref('')
const sameList = (a: string[] = [], b: string[] = []) => a.length === b.length && a.every((v, i) => v === b[i])

watch(open, (shown) => {
  if (!shown) return
  before.value = Object.fromEntries(
    props.fields.map((f) => {
      if (f.type === 'multilist') return [f.name, '']
      const asked = f.asks && props.asked && f.name in props.asked ? props.asked[f.name] : undefined
      if (asked !== undefined) return [f.name, asked ?? '']
      if (f.type === 'employee' || f.type === 'person') return [f.name, f.employeeId ?? f.value ?? '']
      return [f.name, f.value ?? '']
    }),
  )
  beforeMulti.value = Object.fromEntries(
    props.fields.filter((f) => f.type === 'multilist').map((f) => [f.name, [...(f.selected ?? [])]]),
  )
  note.value = props.note ?? ''
  values.value = { ...before.value }
  multiValues.value = Object.fromEntries(Object.entries(beforeMulti.value).map(([k, v]) => [k, [...v]]))
  errors.value = {}
  failed.value = ''
}, { immediate: true })

const changed = computed(() =>
  props.fields.filter((f) =>
    f.type === 'multilist' ? !sameList(multiValues.value[f.name], beforeMulti.value[f.name]) : values.value[f.name] !== before.value[f.name],
  ),
)
const asks = computed(() => changed.value.some((f) => f.asks))
const personOption = (f: ProfileField) =>
  (f.type === 'employee' || f.type === 'person') && f.employeeId && f.value ? { value: f.employeeId, label: f.value } : undefined

async function refuse(names: string[]) {
  errors.value = Object.fromEntries(
    props.fields
      .filter((f) => names.includes(f.name))
      .map((f) => [f.name, problem(t, f, f.type === 'multilist' ? (multiValues.value[f.name]?.join(' ') ?? '') : String(values.value[f.name] ?? ''))]),
  )
  await focusError(`#${form}`)
}
async function ask(id: string, fields: Record<string, string | string[] | null>) {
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
  else failed.value = keepingText(t, { error: { error: { fields } } })
}
async function save() {
  if (busy.value) return
  const empty = props.fields
    .filter((f) => f.required && (f.type === 'multilist' ? !(multiValues.value[f.name]?.length) : !String(values.value[f.name] ?? '').trim()))
    .map((f) => f.name)
  if (empty.length) return refuse(empty)
  if (props.employee && !changed.value.length) return void (open.value = false)
  busy.value = true
  failed.value = ''
  const body = Object.fromEntries(
    changed.value.map((f) => {
      if (f.type === 'multilist') {
        const list = multiValues.value[f.name] ?? []
        return [f.name, list.length ? list : null]
      }
      const raw = String(values.value[f.name] ?? '')
      return [f.name, raw === '' ? null : raw]
    }),
  ) as Record<string, string | string[] | null>
  if (props.employee && asks.value) return ask(props.employee, body)
  const reply = await (props.employee
    ? api.POST('/api/v1/employees/{id}', { params: { path: { id: props.employee } }, body: body as Record<string, string> })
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
      <FormRow>
        <FieldInput
          v-for="f in fields"
          :key="f.name"
          v-model="values[f.name]!"
          :selected="multiValues[f.name]"
          @update:selected="multiValues[f.name] = $event ?? []"
          :field="f"
          :person-option="personOption(f)"
          :hint="f.asks ? t('details.needsApproval') : undefined"
          :error="errors[f.name]"
        />
      </FormRow>
      <FormField v-if="asks" :label="t('timeOff.note')" :hint="t('details.noteHint')"><TextArea v-model="note" maxlength="1000" /></FormField>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : employee ? 'action.save' : 'people.add') }}</AppButton>
    </template>
  </AppDialog>
</template>
