<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

// Sets a goal for an employee, or changes `goal`. `align` is for whoever may say which goal
// of a manager it helps with.
const props = defineProps<{ employee: string; goal?: Schemas['GoalDetails']; align: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const most = 10
const title = ref('')
const due = ref('')
const description = ref('')
const stepped = ref(false)
type Step = { key: number; id?: string; title: string }
const steps = ref<Step[]>([])
const helps = ref('')
const options = ref<{ id?: string; title?: string }[]>([])
const tried = ref(false)
const before = ref('')
const state = () => JSON.stringify([title.value, due.value, description.value, stepped.value, stepped.value && steps.value, helps.value])
let key = 0
watch(open, async (shown) => {
  if (!shown) return
  title.value = props.goal?.title ?? ''
  due.value = props.goal?.dueDate ?? ''
  description.value = props.goal?.description ?? ''
  steps.value = props.goal?.steps.map((s) => ({ key: key++, id: s.id, title: s.title })) ?? []
  stepped.value = steps.value.length > 0
  if (!stepped.value) steps.value = [{ key: key++, title: '' }]
  helps.value = props.goal?.alignedWith?.id ?? ''
  options.value = props.goal?.alignedWith ? [{ id: props.goal.alignedWith.id, title: props.goal.alignedWith.name }] : []
  tried.value = false
  before.value = state()
  if (!props.align) return
  const reply = await api.GET('/api/v1/performance/employees/{employeeId}/goals/alignmentOptions', {
    params: { path: { employeeId: props.employee }, query: { goalId: props.goal && Number(props.goal.id) } },
  }).catch(() => undefined)
  options.value = reply?.data?.alignsWithOptions ?? options.value
}, { immediate: true })

const length = (text: string) => [...text.trim()].length
const tooLong = (text: string, most: number) => (length(text) > most ? t('goals.tooLong', { n: most }) : undefined)
const wrong = computed(() => ({
  title: title.value.trim() ? tooLong(title.value, 1024) : t('wrong.required'),
  // The browser takes a year such as 26 for the year 26.
  due: !due.value ? t('wrong.required') : due.value < '1900' || due.value > '2200-12-31' ? t('goals.wrongYear') : undefined,
  description: tooLong(description.value, 65536),
  steps: stepped.value ? steps.value.map((s) => (s.title.trim() ? tooLong(s.title, 100) : t('wrong.required'))) : [],
}))
async function add() {
  const step = { key: key++, title: '' }
  steps.value.push(step)
  await nextTick()
  document.querySelector<HTMLElement>(`[data-step="${step.key}"] input`)?.focus()
}
function save() {
  tried.value = true
  const { title: a, due: b, description: c, steps: d } = wrong.value
  if (a || b || c || d.some(Boolean)) return
  const params = { path: { employeeId: props.employee, goalId: props.goal?.id ?? '' } }
  const basics = { title: title.value, dueDate: due.value, description: description.value }
  const owner = Number(props.employee)
  const goal = props.goal
  if (!goal)
    return api.POST('/api/v1/performance/employees/{employeeId}/goals', {
      params: { path: { employeeId: props.employee } },
      body: {
        ...basics, sharedWithEmployeeIds: [owner],
        ...(helps.value && { alignsWithOptionId: Number(helps.value) }), ...(stepped.value && { milestones: steps.value.map((s) => ({ title: s.title })) }),
      },
    })
  return api.PUT('/api/v1_1/performance/employees/{employeeId}/goals/{goalId}', {
    params,
    body: {
      // Without the list it stays as it is. BambooHR's description wants it, our server doesn't.
      ...(basics as typeof basics & { sharedWithEmployeeIds: number[] }),
      ...(helps.value !== (goal.alignedWith?.id ?? '') && { alignsWithOptionId: Number(helps.value) || null }),
      ...(stepped.value && {
        milestonesEnabled: true,
        milestones: steps.value.filter((s) => goal.steps.find((old) => old.id === s.id)?.title !== s.title).map((s) => ({ ...(s.id && { id: Number(s.id) }), title: s.title })),
        deletedMilestoneIds: goal.steps.filter((old) => !steps.value.some((s) => s.id === old.id)).map((old) => Number(old.id)),
      }),
      // How far it is stays, and is set by hand from now on.
      ...(!stepped.value && goal.steps.length > 0 && { milestonesEnabled: false, percentComplete: goal.percentComplete }),
    },
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(goal ? 'goals.change' : 'goals.add')" :dirty="state() !== before" :save="save" @saved="emit('saved')">
    <FormField :label="t('goals.goal')" :error="tried ? wrong.title : undefined"><TextInput v-model="title" dir="auto" autocomplete="off" aria-required="true" /></FormField>
    <FormRow>
      <FormField :label="t('goals.due')" :error="tried ? wrong.due : undefined"><TextInput v-model="due" type="date" min="1900-01-01" max="2200-12-31" aria-required="true" /></FormField>
      <FormField v-if="align && (options.length || helps)" :label="t('goals.helps')"><SelectInput v-model="helps" :options="[{ value: '', label: t('goals.helpsNone') }, ...options.map((o) => ({ value: o.id ?? '', label: o.title ?? '' }))]" /></FormField>
    </FormRow>
    <FormField :label="t('goals.description')" :error="tried ? wrong.description : undefined"><TextArea v-model="description" /></FormField>
    <CheckBox v-model="stepped" :label="t('goals.stepped')" :hint="t(goal?.steps.length && !stepped ? 'goals.steppedOff' : 'goals.steppedHint')" />
    <template v-if="stepped">
      <div v-for="(step, i) in steps" :key="step.key" :data-step="step.key" class="flex items-start gap-2">
        <FormField :label="t('goals.step', { n: i + 1 })" :error="tried ? wrong.steps[i] : undefined" class="grow"><TextInput v-model="step.title" dir="auto" autocomplete="off" aria-required="true" /></FormField>
        <IconButton v-if="steps.length > 1" icon="close" :label="t('goals.takeStep', { n: i + 1 })" class="mt-7" @click="steps.splice(i, 1)" />
      </div>
      <AppButton v-if="steps.length < most" @click="add">{{ t('goals.addStep') }}</AppButton>
    </template>
  </FormDialog>
</template>
