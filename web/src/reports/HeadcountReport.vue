<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { choiceName, showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { useAddress } from './address'
import CountTable from './CountTable.vue'

// How many people work here on a day, split by where they work, and in the months before.
const { t } = useI18n()
const { text, go, choice } = useAddress()
const splits = ['department', 'division', 'location', 'jobTitle', 'employmentHistoryStatus'] as const
const by = choice('by')
const data = ref<Schemas['Headcount']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
const wrong = ref(false)
let latest = 0
async function load() {
  const mine = ++latest
  state.value = 'loading'
  const query = { day: text('day') || undefined, by: splits.find((name) => name === by.value) }
  const reply = await api.GET('/api/serenehr/1/reports/headcount', { params: { query } }).catch(() => undefined)
  if (mine !== latest) return
  wrong.value = reply?.response.status === 400
  data.value = reply?.data ?? data.value
  state.value = reply?.data || wrong.value ? 'done' : 'failed'
}
watch(() => [text('day'), by.value], () => void load(), { immediate: true })
const day = computed({ get: () => text('day') || data.value?.today || '', set: (value) => void go({ day: value === data.value?.today ? '' : value }) })
const split = computed(() => splits.find((name) => name === by.value))
const groups = computed(() => data.value?.groups.map((g) => ({ key: g.name ?? '', label: g.name === null ? t('people.noValue') : choiceName(t, g.name), count: g.count })) ?? [])
const months = computed(() => data.value?.months.map((m) => ({ key: m.day, label: showDate(m.day), count: m.count })) ?? [])
</script>

<template>
  <FormRow class="max-w-3xl">
    <FormField :label="t('reports.day')" :error="wrong ? t('reports.wrongDay') : undefined"><TextInput v-model.lazy="day" type="date" /></FormField>
    <FormField :label="t('reports.splitBy')"><SelectInput v-model="by" :options="[{ value: '', label: t('reports.noSplit') }, ...splits.map((name) => ({ value: name, label: t(`field.${name}`) }))]" /></FormField>
  </FormRow>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else-if="data && !wrong" class="max-w-3xl">
    <p class="text-2xl font-bold" role="status">{{ t('reports.people', { n: data.total }, data.total) }}</p>
    <p class="mb-6 text-muted">{{ t('reports.ofVisible') }}<template v-if="data.leftOut"> {{ t('reports.notCounted', { n: data.leftOut }, data.leftOut) }}</template></p>
    <CountTable v-if="split && groups.length" class="mb-8" :title="t(`field.${split}`)" :rows="groups" />
    <CountTable :title="t('reports.months')" :rows="months" choose @choose="(key) => go({ day: key })" />
  </div>
</template>
