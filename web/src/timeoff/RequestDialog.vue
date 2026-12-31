<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { datesBetween, readPart, showAmount, showDay, writePart } from './amounts'

// Asks for time off, or for a change of a request. While someone types, it shows what each day
// takes and what would remain.
const props = defineProps<{ employee: string; types: { typeId: string; name: string }[]; request?: Schemas['TimeOffAsked'] }>()
const open = defineModel<boolean>('open', { required: true })
defineEmits<{ saved: [] }>()
const { t } = useI18n()
type Preview = Schemas['TimeOffPreview']
// More fields than this are no help. All of the days are taken then.
const mostFields = 31

const type = ref('')
const start = ref('')
const end = ref('')
const note = ref('')
/** What someone typed for a day, by date, in the units below. Other days are taken in full. */
const typed = ref<Record<string, string>>({})
let units: string | undefined
const preview = ref<Preview>()
const looking = ref(false)
/** Why the server doesn't take it, if that isn't about the days. */
const answer = ref('')
const wrong = ref<{ type?: string; start?: string; end?: string }>({})
const initial = ref('')
const everything = () => JSON.stringify([type.value, start.value, end.value, note.value, typed.value])
const dirty = computed(() => everything() !== initial.value)
const options = computed(() => {
  const all = props.types.map((one) => ({ value: one.typeId, label: one.name }))
  const old = props.request
  return !old || all.some((one) => one.value === old.typeId) ? all : [...all, { value: old.typeId, label: old.typeName }]
})

const working = computed(() => preview.value?.days.filter((day) => Number(day.full) > 0) ?? [])
const holidays = computed(() => preview.value?.days.filter((day) => day.holiday) ?? [])
const fields = computed(() => (working.value.length <= mostFields ? working.value : []))
const part = (day: Preview['days'][number]) => (day.date in typed.value ? readPart(typed.value[day.date]!, day.full) : day.full)
const wrongDays = computed(() => fields.value.some((day) => part(day) === ''))
const changed = computed(() => working.value.some((day) => day.date in typed.value && part(day) !== day.full))

// What the server says is wrong stands at a field, so that Save can lead there.
const problems = computed(() => {
  const { problem, problemDay } = preview.value ?? {}
  const date = problemDay ? showDate(problemDay) : ''
  return {
    type: answer.value || (problem === 'noPolicy' ? t('requestProblem.noPolicy') : undefined),
    end: problem === 'tooMuch' ? t('requestProblem.tooMuch', { date }) : problem === 'nothing' ? t('requestProblem.nothing') : problem === 'taken' ? t('requestProblem.taken', { date }) : undefined,
    ...wrong.value,
  }
})

let latest = 0
let timer = 0
async function ask(mine: number, days?: { date: string; amount: string }[]) {
  const reply = await api.POST('/api/serenehr/1/employees/{id}/time-off/preview', {
    params: { path: { id: props.employee } }, body: { typeId: type.value, start: start.value, end: end.value, days, replaces: props.request?.id },
  }).catch(() => undefined)
  if (mayAnswer(mine) && reply && !reply.data) refusedWith(reply.response.status)
  return reply?.data
}
const mayAnswer = (mine: number) => mine === latest
function refusedWith(status: number) {
  if (status === 400) answer.value = t('requestProblem.refused')
  if (status === 403 || status === 409) answer.value = t('requests.over')
}
const amounts = (days: Preview['days']) => days.filter((day) => Number(day.full) > 0).map((day) => ({ date: day.date, amount: part(day) || '0' }))
async function look() {
  window.clearTimeout(timer)
  const mine = ++latest
  answer.value = ''
  if (!type.value || !start.value || !end.value || end.value < start.value) {
    preview.value = undefined
    looking.value = false
    return
  }
  looking.value = true
  // First what the days are, then what is left of them.
  let found = await ask(mine)
  if (mine !== latest) return
  if (found && found.units !== units) {
    // 1 day isn't 1 hour. Only a day that was left out stays that way.
    if (units) typed.value = Object.fromEntries(Object.entries(typed.value).filter(([, text]) => readPart(text, '0') === '0'))
    units = found.units
  }
  if (found?.days.some((day) => day.date in typed.value)) found = await ask(mine, amounts(found.days))
  if (mine !== latest) return
  preview.value = found
  looking.value = false
}
function lookSoon() {
  window.clearTimeout(timer)
  looking.value = true
  timer = window.setTimeout(look, 300)
}
watch(open, (shown) => {
  window.clearTimeout(timer)
  latest++
  if (!shown) return
  const old = props.request
  type.value = old?.typeId ?? props.types[0]?.typeId ?? ''
  start.value = old?.start ?? ''
  end.value = old?.end ?? ''
  note.value = old?.note ?? ''
  // Days that were left out before are 0, and not taken in full now.
  typed.value = old ? { ...Object.fromEntries(datesBetween(old.start, old.end).map((day) => [day, '0'])), ...Object.fromEntries(old.days.map((day) => [day.date, writePart(day.amount)])) } : {}
  units = old?.units
  wrong.value = {}
  preview.value = undefined
  initial.value = everything()
  void look()
}, { immediate: true })
onUnmounted(() => window.clearTimeout(timer))
watch([type, start, end], () => {
  wrong.value = {}
  if (open.value) lookSoon()
})
watch(typed, () => {
  if (open.value && !wrongDays.value) lookSoon()
}, { deep: true })

async function send() {
  // Without the days nobody knows what would be sent. FormDialog says that the connection failed.
  if (!preview.value) throw new Error('no preview')
  const days = changed.value ? amounts(preview.value.days).filter((day) => Number(day.amount) > 0) : undefined
  const reply = await api.PUT('/api/v1/employees/{employeeId}/time_off/request', {
    params: { path: { employeeId: props.employee } },
    body: {
      status: 'requested', timeOffTypeId: type.value, start: start.value, end: end.value, previousRequest: props.request?.id,
      dates: days?.map((day) => ({ ymd: day.date, amount: Number(day.amount) })),
      notes: note.value.trim() ? [{ from: 'employee', note: note.value.trim() }] : undefined,
    },
  })
  // Something changed since the preview: say what.
  if (!reply.response.ok) {
    await look()
    if (!hasProblem()) refusedWith(reply.response.status)
  }
  return reply
}
const hasProblem = () => Object.values(problems.value).some(Boolean)
const blocked = () => hasProblem() || wrongDays.value
function save() {
  wrong.value = {}
  if (!type.value) wrong.value.type = t('wrong.required')
  if (!start.value) wrong.value.start = t('wrong.date')
  if (!end.value) wrong.value.end = t('wrong.date')
  else if (start.value && (end.value < start.value || Date.parse(end.value) - Date.parse(start.value) > 365 * 86_400_000)) wrong.value.end = t('requests.wrongEnd')
  if (Object.values(wrong.value).some(Boolean)) return
  // What is shown can be from before the last change. Look again before it is sent.
  if (looking.value || !preview.value) return look().then(() => (blocked() ? { response: new Response(null, { status: 400 }) } : send()))
  return blocked() ? undefined : send()
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(request ? 'requests.change' : 'requests.ask')" :dirty="dirty" :save="save" :refused="blocked" @saved="$emit('saved')">
    <p v-if="request?.state === 'approved'" class="mb-4">{{ t('requests.approvedStays') }}</p>
    <FormField :label="t('requests.category')" :error="problems.type"><SelectInput v-model="type" :options="options" /></FormField>
    <FormRow>
      <FormField :label="t('holidays.first')" :error="problems.start"><TextInput v-model="start" type="date" /></FormField>
      <FormField :label="t('holidays.last')" :error="problems.end"><TextInput v-model="end" type="date" /></FormField>
    </FormRow>
    <div :aria-busy="looking">
      <template v-if="preview">
        <ul v-if="holidays.length" class="mb-4"><li v-for="day in holidays" :key="day.date">{{ showDay(day.date) }}: <bdi>{{ day.holiday }}</bdi></li></ul>
        <fieldset v-if="fields.length">
          <legend class="mb-2 font-bold">{{ t(preview.units === 'days' ? 'requests.daysTaken' : 'requests.hoursTaken') }}</legend>
          <FormRow>
            <FormField v-for="day in fields" :key="day.date" :label="showDay(day.date)" :error="part(day) === '' ? t('requests.wrongPart', { most: writePart(day.full) }) : undefined">
              <TextInput :model-value="typed[day.date] ?? writePart(day.full)" inputmode="decimal" autocomplete="off" @update:model-value="(text) => (typed[day.date] = text)" />
            </FormField>
          </FormRow>
        </fieldset>
        <div v-if="!wrongDays" role="status" class="mb-4">
          <p class="font-bold">{{ t('requests.total', { amount: showAmount(preview.total, preview.units) }) }}</p>
          <p v-if="preview.before !== null && preview.after !== null">{{ t('requests.balance', { before: showAmount(preview.before, preview.units), after: showAmount(preview.after, preview.units) }) }}</p>
        </div>
      </template>
    </div>
    <FormField :label="t('timeOff.note')" :hint="t('requests.noteHint')"><TextArea v-model="note" maxlength="1000" /></FormField>
  </FormDialog>
</template>
