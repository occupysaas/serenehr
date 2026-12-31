<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { lengths, newLevel, periods, type ScheduleForm, type Wrong } from './schedules'

// How a balance grows. `wrong` has what to say at each field.
const props = defineProps<{ units: 'hours' | 'days'; wrong: Record<string, Wrong> }>()
const form = defineModel<ScheduleForm>({ required: true })
const { t, locale } = useI18n()
const every = computed(() => periods.map((value) => ({ value, label: t(`period.${value}`) })))
const unit = computed(() => lengths.map((value) => ({ value, label: t(`length.${value}`) })))
const when = computed(() => [{ value: 'late', label: t('accrual.late') }, { value: 'early', label: t('accrual.early') }])
const timing = computed<string>({ get: () => (form.value.early ? 'early' : 'late'), set: (value) => (form.value.early = value === 'early') })
const months = computed(() => Array.from({ length: 12 }, (_, i) => ({
  value: String(i + 1).padStart(2, '0'), label: new Intl.DateTimeFormat(locale.value, { month: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2001, i, 1))),
})))
const byHours = computed(() => form.value.every === 'hour')
const error = (field: string) => (props.wrong[field] ? t(`wrongSchedule.${props.wrong[field]}`) : undefined)
</script>

<template>
  <FormRow>
    <FormField :label="t('accrual.every')"><SelectInput v-model="form.every" :options="every" /></FormField>
    <FormField v-if="form.every === 'twoWeeks'" :label="t('accrual.anchor')" :error="error('anchor')"><TextInput v-model="form.anchor" type="date" /></FormField>
    <FormField v-if="!byHours" :label="t('accrual.when')"><SelectInput v-model="timing" :options="when" /></FormField>
  </FormRow>
  <fieldset v-for="(level, i) in form.levels" :key="i" class="mb-4 min-w-0 rounded border border-hair p-4">
    <legend class="px-2 font-bold">{{ t('accrual.level', { n: i + 1 }) }}</legend>
    <div v-if="form.levels.length > 1" class="-mt-4 mb-1 flex justify-end"><IconButton icon="trash" :label="t('accrual.removeLevel', { n: i + 1 })" @click="form.levels.splice(i, 1)" /></div>
    <FormRow>
      <FormField :label="t('accrual.amount')" :hint="t('accrual.amountHint', { units: t(`timeOff.${units}`) })" :error="error(`${i}.amount`)"><TextInput v-model="level.amount" inputmode="decimal" autocomplete="off" /></FormField>
      <FormField v-if="byHours" :label="t('accrual.perHours')" :error="error(`${i}.perHours`)"><TextInput v-model="level.perHours" inputmode="decimal" autocomplete="off" /></FormField>
      <FormField :label="t('accrual.after')" :hint="t('accrual.afterHint')" :error="error(`${i}.after`)"><TextInput v-model="level.after" inputmode="numeric" autocomplete="off" /></FormField>
      <FormField :label="t('accrual.unit')"><SelectInput v-model="level.unit" :options="unit" /></FormField>
      <FormField :label="t('accrual.carry')" :hint="t('accrual.carryHint')" :error="error(`${i}.carry`)"><TextInput v-model="level.carry" inputmode="decimal" autocomplete="off" /></FormField>
      <FormField :label="t('accrual.most')" :hint="t('accrual.mostHint')" :error="error(`${i}.most`)"><TextInput v-model="level.most" inputmode="decimal" autocomplete="off" /></FormField>
    </FormRow>
  </fieldset>
  <AppButton class="mb-4" @click="form.levels.push({ ...newLevel(), unit: 'years' })">{{ t('accrual.addLevel') }}</AppButton>
  <details class="mb-4" :open="!!wrong.day || undefined">
    <summary class="min-h-11 cursor-pointer py-2 font-bold">{{ t('accrual.more') }}</summary>
    <FormRow class="mt-2">
      <FormField :label="t('accrual.month')"><SelectInput v-model="form.month" :options="months" /></FormField>
      <FormField :label="t('accrual.day')" :error="error('day')"><TextInput v-model="form.day" inputmode="numeric" autocomplete="off" /></FormField>
    </FormRow>
    <CheckBox v-model="form.reset" :label="t('accrual.reset')" :hint="t('accrual.resetHint')" />
    <CheckBox v-if="!byHours" v-model="form.fullFirst" :label="t('accrual.fullFirst')" :hint="t('accrual.fullFirstHint')" />
    <CheckBox v-if="!byHours" v-model="form.nextPeriod" :label="t('accrual.nextPeriod')" :hint="t('accrual.nextPeriodHint')" />
  </details>
</template>
