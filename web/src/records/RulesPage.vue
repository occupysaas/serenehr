<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { focusError } from '../app/focus'
import { useUnsaved } from '../app/unsaved'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import PresetChoice from './PresetChoice.vue'
import { kindName, months, namesIn, reasonOf, sourceLink } from './records'

// How long each kind of record is kept. Nothing counts before an administrator confirms it.
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
type Preset = 'us' | 'other'
const rules = ref<Schemas['RecordRules']>()
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
const preset = ref<Preset>('us')
const rows = ref<{ kind: string; required: string; kept: string }[]>([])
const before = ref('')
const wanted = () => (['us', 'other'] as const).find((one) => one === route.query.preset)
const choosing = computed(() => !!rules.value && !rules.value.confirmed && !wanted())
const now = () => JSON.stringify([preset.value, rows.value])
const dirty = computed(() => state.value === 'done' && !choosing.value && now() !== before.value)
useUnsaved(() => dirty.value)
function fill(how: Preset | 'saved') {
  rows.value = rules.value!.periods.map((p) => {
    const from = how === 'us' ? p.us : how === 'saved' ? p : { required: null, kept: null }
    return { kind: p.kind, required: `${from.required ?? ''}`, kept: `${from.kept ?? ''}` }
  })
}
async function load() {
  state.value = 'loading'
  const reply = await api.GET('/api/serenehr/1/records/rules').catch(() => undefined)
  rules.value = reply?.data
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
  if (!reply?.data) return
  preset.value = reply.data.confirmed ? (reply.data.preset as Preset) : (wanted() ?? 'us')
  fill(reply.data.confirmed ? 'saved' : preset.value)
  before.value = now()
}
void load()
// One of the two was chosen on this page.
watch(() => route.query.preset, () => {
  const to = wanted()
  if (!to || !rules.value || rules.value.confirmed) return
  choose(to)
  before.value = now()
})
function choose(to: string) {
  preset.value = to as Preset
  fill(preset.value)
}
const names = computed(() => namesIn(rules.value))
const period = (kind: string) => rules.value!.periods.find((p) => p.kind === kind)!

const errors = ref<Record<string, { required?: string; kept?: string }>>({})
const number = (text: string) => (/^\d{1,4}$/.test(text.trim()) ? Number(text) : NaN)
const hint = (text: string) => (Number.isNaN(number(text)) ? t('records.inMonths') : months(t, number(text)))
function check() {
  errors.value = {}
  for (const row of rows.value) {
    const [required, kept] = [number(`${row.required}`), number(`${row.kept}`)]
    const wrong = (n: number, text: string) => (!`${text}`.trim() ? t('wrong.required') : Number.isNaN(n) || n > 1200 ? t('records.wrongMonths') : undefined)
    const one = { required: wrong(required, row.required), kept: wrong(kept, row.kept) ?? (kept < required ? t('records.tooShort') : undefined) }
    if (one.required || one.kept) errors.value[row.kind] = one
  }
  return !Object.keys(errors.value).length
}
const body = (): Schemas['RecordRulesChange'] => ({ version: rules.value!.version, preset: preset.value, periods: rows.value.map((r) => ({ kind: r.kind, required: number(`${r.required}`), kept: number(`${r.kept}`) })) })

const asking = ref(false)
// What the question is about, also if the page changes meanwhile.
let checked: Schemas['RecordRulesChange'] | undefined
const busy = ref(false)
const failed = ref('')
const more = ref(0)
async function ask() {
  if (busy.value) return
  failed.value = ''
  if (!check()) return focusError('#rules')
  busy.value = true
  checked = body()
  const reply = await api.POST('/api/serenehr/1/records/rules/check', { body: checked }).catch(() => undefined)
  busy.value = false
  if (!reply?.data) return void (failed.value = t('error.connection'))
  more.value = reply.data.more
  asking.value = true
}
async function confirm() {
  if (busy.value || !checked) return
  busy.value = true
  failed.value = ''
  const reply = await api.PUT('/api/serenehr/1/records/rules', { body: checked }).catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = t(reasonOf(reply) === 'changed' ? 'records.rulesChanged' : 'error.connection'))
  before.value = now()
  asking.value = false
  await router.push('/records')
}
</script>

<template>
  <PageHeader :title="t('records.rules')"><AppButton to="/records">{{ t('records.back') }}</AppButton></PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('records.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="state === 'loading' || !rules" />
  <PresetChoice v-else-if="choosing" />
  <form v-else id="rules" novalidate class="max-w-4xl" @submit.prevent="ask">
    <p v-if="rules.confirmed && rules.at" class="mb-4 text-muted">{{ t('records.confirmedBy', { name: rules.by ?? '', day: showTime(rules.at) }) }}</p>
    <div class="max-w-xs"><FormField :label="t('records.startFrom')"><SelectInput :model-value="preset" :options="[{ value: 'us', label: t('recordsPreset.us') }, { value: 'other', label: t('recordsPreset.other') }]" @update:model-value="choose" /></FormField></div>
    <p class="mb-4 max-w-prose">{{ t(`recordsPreset.${preset}Text`) }}</p>
    <ul class="mb-6 max-w-prose list-disc ps-6 text-muted">
      <li>{{ t('records.counted') }}</li>
      <li><b>{{ t('records.requiredFor') }}:</b> {{ t('records.requiredText') }}</li>
      <li><b>{{ t('records.keptFor') }}:</b> {{ t('records.keptText') }}</li>
    </ul>
    <fieldset v-for="row in rows" :key="row.kind" class="min-w-0 border-t border-hair pt-3">
      <legend class="pe-3 font-bold wrap-anywhere">{{ kindName(t, row.kind, names) }}</legend>
      <p class="mb-2 text-sm text-muted">{{ t(row.kind.startsWith('file:') ? 'recordKindText.file' : `recordKindText.${row.kind}`) }}</p>
      <p v-if="preset === 'us' && period(row.kind).us.sources.length" class="mb-2 flex flex-wrap gap-x-4 text-sm">
        <a v-for="source in period(row.kind).us.sources" :key="source" :href="sourceLink(source)" target="_blank" rel="noopener noreferrer" class="py-1 underline underline-offset-4"><bdi>{{ source }}</bdi></a>
      </p>
      <FormRow>
        <FormField :label="t('records.requiredFor')" :hint="hint(`${row.required}`)" :error="errors[row.kind]?.required"><TextInput v-model="row.required" inputmode="numeric" autocomplete="off" maxlength="4" /></FormField>
        <FormField :label="t('records.keptFor')" :hint="hint(`${row.kept}`)" :error="errors[row.kind]?.kept"><TextInput v-model="row.kept" inputmode="numeric" autocomplete="off" maxlength="4" /></FormField>
      </FormRow>
    </fieldset>
    <p class="mb-4 max-w-prose text-muted">{{ t('records.noAdvice') }}</p>
    <div role="alert"><p v-if="failed && !asking" class="mb-4 font-bold text-accent">{{ failed }}</p></div>
    <AppButton type="submit" variant="primary" :aria-busy="busy">{{ busy ? t('state.loading') : t('records.confirm') }}</AppButton>
  </form>
  <AppDialog v-model:open="asking" :title="t('records.confirmTitle')">
    <p>{{ more ? t('records.more', { n: more }, more) : t('records.noMore') }}</p>
    <p class="pt-2">{{ t('records.never') }}</p>
    <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ failed }}</p></div>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton variant="primary" :aria-busy="busy" @click="confirm">{{ busy ? t('state.loading') : t('records.confirm') }}</AppButton>
    </template>
  </AppDialog>
</template>
