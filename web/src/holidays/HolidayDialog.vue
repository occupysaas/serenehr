<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import { choiceName } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'

// Adds or changes a holiday: when it is and who has it.
type Mode = 'ALL_EMPLOYEES' | 'FILTERED' | 'SPECIFIC_EMPLOYEES'
const props = defineProps<{ holiday?: Schemas['YearHoliday']; options: Schemas['HolidayOption'][] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const empty = () => ({ name: '', start: '', end: '', isPublic: true, mode: 'ALL_EMPLOYEES' as string, lists: [] as string[], specific: [] as string[], additional: [] as string[], exempt: [] as string[], countries: '' })
const values = ref(empty())
const before = ref('')
const people = ref<Choice[]>([])
const errors = ref<Record<string, string>>({})
const state = ref<'loading' | 'failed' | 'done'>('loading')
const busy = ref(false)
const failed = ref(false)
async function load() {
  state.value = 'loading'
  values.value = empty()
  before.value = JSON.stringify(values.value)
  const holiday = props.holiday
  const [full, directory] = await Promise.all([
    holiday && api.GET('/api/v1/holidays/{id}', { params: { path: { id: Number(holiday.id) } } }).catch(() => undefined),
    api.GET('/api/serenehr/1/directory').catch(() => undefined),
  ])
  if (holiday !== props.holiday) return
  people.value = (directory?.data?.people ?? []).map((p) => ({ value: p.id, label: p.name }))
  if (holiday && !full?.data) return void (state.value = 'failed')
  const h = full?.data
  const texts = (ids?: number[]) => (ids ?? []).map(String)
  if (h) values.value = {
    name: h.name!, start: h.startDate!, end: h.endDate ?? '', isPublic: h.isPublic!, mode: h.audience!.mode as string, countries: h.countryCodes!.join(', '),
    lists: texts(h.audience!.filterListValueIds), specific: texts(h.audience!.specificEmployeeIds), additional: texts(h.audience!.additionalEmployeeIds), exempt: texts(h.audience!.exemptEmployeeIds),
  }
  before.value = JSON.stringify(values.value)
  state.value = 'done'
}
watch(open, (shown) => {
  if (!shown) return
  errors.value = {}
  failed.value = false
  void load()
}, { immediate: true })
const choices = computed(() => props.options.map((o) => ({ value: String(o.id), label: `${t(`field.${o.list}`)}: ${choiceName(t, o.name)}` })))
const modes = computed(() => (['ALL_EMPLOYEES', 'FILTERED', 'SPECIFIC_EMPLOYEES'] as const).map((value) => ({ value, label: t(`holidays.${value}`) })))

async function save() {
  if (busy.value) return
  const v = values.value
  const wrong: Record<string, string> = {}
  if (!v.name.trim()) wrong.name = t('wrong.required')
  if (!v.start) wrong.start = t('wrong.date')
  if (v.end && v.end < v.start) wrong.end = t('holidays.endFirst')
  if (v.mode === 'FILTERED' && !v.lists.length || v.mode === 'SPECIFIC_EMPLOYEES' && !v.specific.length) wrong.who = t('holidays.chooseOne')
  errors.value = wrong
  if (Object.keys(wrong).length) return focusError(`#${form}`)
  busy.value = true
  failed.value = false
  const body = {
    name: v.name.trim(), startDate: v.start, endDate: v.end || null, isPublic: v.isPublic, countryCodes: v.countries.split(/[\s,]+/).filter(Boolean),
    audience: {
      mode: v.mode as Mode, additionalEmployeeIds: v.additional.map(Number), exemptEmployeeIds: v.exempt.map(Number),
      filterListValueIds: v.mode === 'FILTERED' ? v.lists.map(Number) : [], specificEmployeeIds: v.mode === 'SPECIFIC_EMPLOYEES' ? v.specific.map(Number) : [],
    },
  }
  const reply = await (props.holiday
    ? api.PATCH('/api/v1/holidays/{id}', { params: { path: { id: Number(props.holiday.id) } }, body, headers: { 'Content-Type': 'application/merge-patch+json' } })
    : api.POST('/api/v1/holidays', { body })
  ).catch(() => undefined)
  busy.value = false
  if (reply?.data) {
    open.value = false
    emit('saved')
  } else if ((reply?.error as Schemas['Error'] | undefined)?.error.fields?.countryCodes) {
    errors.value = { countries: t('holidays.countriesWrong') }
    await focusError(`#${form}`)
  } else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(holiday ? 'holidays.edit' : 'holidays.add')" :dirty="JSON.stringify(values) !== before" wide>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <form v-else :id="form" novalidate @submit.prevent="save">
      <FormField :label="t('holidays.name')" :error="errors.name"><TextInput v-model="values.name" maxlength="255" dir="auto" autocomplete="off" /></FormField>
      <FormRow>
        <FormField :label="t('holidays.first')" :error="errors.start"><TextInput v-model="values.start" type="date" /></FormField>
        <FormField :label="t('holidays.last')" :hint="t('holidays.lastHint')" :error="errors.end"><TextInput v-model="values.end" type="date" /></FormField>
      </FormRow>
      <FormRow>
        <FormField :label="t('holidays.who')"><SelectInput v-model="values.mode" :options="modes" /></FormField>
        <FormField :label="t('holidays.countries')" :hint="t('holidays.countriesHint')" :error="errors.countries"><TextInput v-model="values.countries" autocomplete="off" /></FormField>
      </FormRow>
      <PickSeveral v-if="values.mode === 'FILTERED'" v-model="values.lists" :label="t('holidays.where')" :options="choices" :hint="t('holidays.whereHint')" :error="errors.who" />
      <PickSeveral v-if="values.mode === 'SPECIFIC_EMPLOYEES'" v-model="values.specific" :label="t('holidays.people')" :options="people" :error="errors.who" />
      <PickSeveral v-if="values.mode !== 'SPECIFIC_EMPLOYEES'" v-model="values.additional" :label="t('holidays.additional')" :options="people" />
      <PickSeveral v-model="values.exempt" :label="t('holidays.exempt')" :options="people" />
      <CheckBox v-model="values.isPublic" :label="t('holidays.public')" :hint="t('holidays.publicHint')" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :disabled="state !== 'done'" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
