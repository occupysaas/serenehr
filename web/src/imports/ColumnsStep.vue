<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../app/focus'
import { collator } from '../i18n'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { targetLabel, type Columns } from './imports'

// Which field each column of the file is.
const props = defineProps<{ info: Columns; busy: boolean }>()
const columns = defineModel<string[]>('columns', { required: true })
const day = defineModel<string>('day', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const form = useId()
const error = ref('')

const targets = computed(() => props.info.fields.map((f) => ({ value: f.name, label: targetLabel(t, props.info.fields, f.name) }))
  .sort((a, b) => collator.value.compare(a.label, b.label)))
const optionsOf = (at: number) => [
  { value: '', label: t('imports.leaveColumn') },
  ...targets.value.map((o) => ({ ...o, disabled: columns.value.some((c, i) => i !== at && c === o.value) })),
]
function match(at: number, to: string) {
  columns.value = columns.value.map((c, i) => (i === at ? to : c))
  error.value = ''
}
// Job, pay and status have days. The one here is for what has none in the file.
const dated = computed(() => ['jobTitle', 'department', 'division', 'location', 'manager', 'payRate', 'employmentHistoryStatus', 'workWeek'].some((f) => columns.value.includes(f)))
const dayError = computed(() => (dated.value && !day.value ? t('wrong.date') : ''))

function next() {
  if (props.busy) return
  // Without one of them a second import couldn't find the person again.
  if (!columns.value.includes('employeeNumber') && !columns.value.includes('workEmail')) return void (error.value = t('imports.needsKey'))
  if (dayError.value) return focusError(`#${CSS.escape(form)}`)
  emit('next')
}
</script>

<template>
  <form :id="form" novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose">{{ t('imports.columnsText') }}</p>
    <FormRow>
      <FormField v-for="(c, i) in info.columns" :key="i" :label="c.name || t('imports.noName', { n: i + 1 })" :hint="c.values.join(' · ') || t('imports.noValues')">
        <SelectInput :model-value="columns[i]" :options="optionsOf(i)" @update:model-value="match(i, $event)" />
      </FormField>
    </FormRow>
    <p v-if="session.user?.administrator" class="mb-4"><RouterLink to="/custom-fields" class="text-accent underline">{{ t('imports.newField') }}</RouterLink></p>
    <div v-if="dated" class="max-w-md">
      <FormField :label="t('imports.day')" :hint="t('imports.dayHint')" :error="dayError"><TextInput v-model="day" type="date" /></FormField>
    </div>
    <div role="alert"><p v-if="error" class="mb-4 font-bold text-accent">{{ error }}</p></div>
    <div class="flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
