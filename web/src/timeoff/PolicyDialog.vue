<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import FormDialog from '../ui/FormDialog.vue'
import { showDate } from '../people/fields'
import { readBelow } from './amounts'
import ScheduleExample from './ScheduleExample.vue'
import ScheduleFields from './ScheduleFields.vue'
import { readSchedule, toForm } from './schedules'

// Adds, renames or archives a policy of a category.
const props = defineProps<{ type: Schemas['TimeOffType']; today: string; policy?: Schemas['TimeOffPolicy'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
const name = ref('')
const kind = ref<string>('accruing')
const archived = ref(false)
const below = ref('0')
const error = ref('')
const belowError = ref('')
const form = ref(toForm())
const initial = ref('')
const from = ref('')
const fromError = ref('')
const refusedText = ref('')
/** What is wrong is only shown after someone tried to save. */
const tried = ref(false)
const accruing = computed(() => (props.policy?.kind ?? kind.value) === 'accruing')
const read = computed(() => readSchedule(form.value))
const changed = computed(() => accruing.value && JSON.stringify(form.value) !== initial.value)
const limited = computed(() => (props.policy?.kind ?? kind.value) !== 'discretionary')
watch(open, (shown) => {
  if (!shown) return
  name.value = props.policy?.name ?? ''
  kind.value = 'accruing'
  form.value = toForm(props.policy?.schedule)
  initial.value = JSON.stringify(form.value)
  from.value = props.today
  fromError.value = refusedText.value = ''
  tried.value = false
  archived.value = props.policy?.archived ?? false
  below.value = props.policy?.below ?? '0'
  error.value = ''
  belowError.value = ''
}, { immediate: true })
const dirty = computed(() => name.value !== (props.policy?.name ?? '') || kind.value !== 'accruing' || changed.value || archived.value !== (props.policy?.archived ?? false) || below.value !== (props.policy?.below ?? '0'))
const kinds = computed(() => (['accruing', 'manual', 'discretionary'] as const).map((value) => ({ value, label: t(`timeOff.${value}`) })))
function save() {
  error.value = name.value.trim() ? '' : t('wrong.required')
  const limit = limited.value ? readBelow(below.value) : undefined
  belowError.value = limit === '' ? t('timeOff.wrongBelow') : ''
  tried.value = true
  refusedText.value = ''
  const sends = accruing.value && (!props.policy || changed.value)
  fromError.value = sends && props.policy && !(from.value >= props.today) ? t('accrual.wrongFrom') : ''
  if (error.value || belowError.value || fromError.value || (sends && !read.value.schedule)) return
  const schedule = sends ? read.value.schedule : undefined
  return props.policy
    ? api.PUT('/api/serenehr/1/time-off/policies/{id}', { params: { path: { id: props.policy.id } }, body: { name: name.value.trim(), archived: archived.value, below: limit, schedule, from: schedule && from.value } })
    : api.POST('/api/serenehr/1/time-off/types/{id}/policies', { params: { path: { id: props.type.id } }, body: { name: name.value.trim(), kind: kind.value as 'manual', below: limit, schedule } })
}
function refused(status: number) {
  if (status === 409) error.value = t('lists.taken')
  if (status === 400 && accruing.value) refusedText.value = t('accrual.refused')
  return status === 409 || !!refusedText.value
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(policy ? 'timeOff.editPolicy' : 'timeOff.addPolicyTo', { type: type.name })" :dirty="dirty" :save="save" :refused="refused" :large="accruing" @saved="$emit('saved')">
    <FormField :label="t('holidays.name')" :error="error"><TextInput v-model="name" maxlength="100" dir="auto" autocomplete="off" /></FormField>
    <FormField v-if="!policy" :label="t('timeOff.kind')" :hint="t('timeOff.kindHint')"><SelectInput v-model="kind" :options="kinds" /></FormField>
    <FormField v-if="limited" :label="t('timeOff.below')" :hint="t('timeOff.belowHint', { units: t(`timeOff.${type.units}`) })" :error="belowError"><TextInput v-model="below" inputmode="decimal" autocomplete="off" /></FormField>
    <div v-if="accruing" class="grid gap-x-8 gap-y-4 lg:grid-cols-[3fr_2fr]">
      <div class="min-w-0">
        <ScheduleFields v-model="form" :units="type.units" :wrong="tried ? read.wrong : {}" />
        <template v-if="policy && changed">
          <FormField :label="t('accrual.from')" :hint="t('accrual.fromHint')" :error="fromError"><TextInput v-model="from" type="date" :min="today" /></FormField>
          <p v-if="policy.planned" class="mb-4">{{ t('accrual.replacesPlan', { date: showDate(policy.planned.from) }) }}</p>
        </template>
        <div role="alert"><p v-if="refusedText" class="mb-4 font-bold text-accent">{{ refusedText }}</p></div>
      </div>
      <ScheduleExample :schedule="read.schedule" :units="type.units" />
    </div>
    <CheckBox v-if="policy" v-model="archived" :label="t('lists.archive')" :hint="t('timeOff.archiveHint')" />
  </FormDialog>
</template>
