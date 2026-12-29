<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormRow from '../ui/FormRow.vue'
import FieldInput from './FieldInput.vue'
import { problem, type ProfileField } from './fields'

// Changes the fields of one group, or without an employee adds one.
const props = defineProps<{ title: string; fields: ProfileField[]; employee?: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()
const values = ref<Record<string, string>>({})
const before = ref<Record<string, string>>({})
const errors = ref<Record<string, string>>({})
// Several of these dialogs can be on a page, and a button submits the form with its id.
const form = useId()
const busy = ref(false)
const failed = ref(false)
watch(open, (shown) => {
  if (!shown) return
  before.value = Object.fromEntries(props.fields.map((f) => [f.name, f.value ?? '']))
  values.value = { ...before.value }
  errors.value = {}
  failed.value = false
}, { immediate: true })
const changed = computed(() => props.fields.filter((f) => values.value[f.name] !== before.value[f.name]))

async function refuse(names: string[]) {
  errors.value = Object.fromEntries(props.fields.filter((f) => names.includes(f.name)).map((f) => [f.name, problem(t, f, values.value[f.name] ?? '')]))
  await focusError(`#${form}`)
}
async function save() {
  if (busy.value) return
  const empty = props.fields.filter((f) => f.required && !values.value[f.name]?.trim()).map((f) => f.name)
  if (empty.length) return refuse(empty)
  if (props.employee && !changed.value.length) return void (open.value = false)
  busy.value = true
  failed.value = false
  const body = Object.fromEntries(changed.value.map((f) => [f.name, values.value[f.name] || null])) as Record<string, string>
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
  const wrong = Object.keys(reply?.error?.error.fields ?? {}).filter((name) => props.fields.some((f) => f.name === name))
  if (wrong.length) await refuse(wrong)
  else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" :dirty="changed.length > 0" wide>
    <form :id="form" novalidate @submit.prevent="save">
      <FormRow><FieldInput v-for="f in fields" :key="f.name" v-model="values[f.name]!" :field="f" :error="errors[f.name]" /></FormRow>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : employee ? 'action.save' : 'people.add') }}</AppButton>
    </template>
  </AppDialog>
</template>
