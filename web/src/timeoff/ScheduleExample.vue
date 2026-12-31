<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'
import { showAmount, showRange, type Units } from './amounts'
import type { Schedule } from './schedules'

// What a made-up person earns with a schedule. The server works it out as for real people.
const props = defineProps<{ schedule?: Schedule; units: Units }>()
const { t } = useI18n()
const start = ref(`${new Date().getFullYear()}-03-16`)
const data = ref<Schemas['TimeOffExample']>()
const failed = ref(false)
const byHours = computed(() => props.schedule?.every === 'hour')
const first = computed(() => props.schedule?.levels[0])
const worked = computed(() => (first.value?.perHours ? showAmount(String((80 * Number(first.value.amount)) / Number(first.value.perHours)), props.units) : ''))
let latest = 0
let timer = 0
async function look() {
  const mine = ++latest
  if (!props.schedule || !start.value || byHours.value) return
  const reply = await api.POST('/api/serenehr/1/time-off/example', { body: { start: start.value, schedule: props.schedule } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  failed.value = !reply?.data
}
watch(() => JSON.stringify([props.schedule, start.value]), () => {
  window.clearTimeout(timer)
  timer = window.setTimeout(look, 300)
})
void look()
onUnmounted(() => {
  window.clearTimeout(timer)
  latest++
})
</script>

<template>
  <section class="min-w-0">
    <h3 class="mb-2 font-bold">{{ t('accrual.example') }}</h3>
    <p v-if="!schedule" class="text-muted">{{ t('accrual.exampleEmpty') }}</p>
    <p v-else-if="byHours">{{ t('accrual.exampleHours', { hours: showAmount('80', 'hours'), amount: worked }) }}</p>
    <template v-else>
      <FormField :label="t('accrual.exampleStart')"><TextInput v-model="start" type="date" /></FormField>
      <p v-if="failed" role="alert" class="font-bold text-accent">{{ t('accrual.exampleFailed') }}</p>
      <template v-else-if="data">
        <div class="max-h-96 overflow-auto rounded border border-hair" tabindex="0" role="region" :aria-label="t('accrual.example')">
          <table class="w-full text-sm">
            <thead><tr class="border-b border-hair text-start"><th v-for="column in ['date', 'what', 'amount', 'balance']" :key="column" scope="col" class="px-2 py-2 text-start">{{ t(`column.${column}`) }}</th></tr></thead>
            <tbody class="divide-y divide-hair">
              <tr v-for="(e, i) in data.entries" :key="i">
                <td class="px-2 py-2 whitespace-nowrap">{{ showDate(e.date) }}</td>
                <td class="px-2 py-2"><template v-if="e.kind === 'accrued'">{{ t('accrual.earned') }}<span v-if="e.from && e.to" class="sr-only"> {{ showRange(t, e.from, e.to) }}</span></template><template v-else>{{ t(`entryKind.${e.kind}`) }}</template></td>
                <td class="px-2 py-2 whitespace-nowrap"><bdi>{{ showAmount(e.amount, units, true) }}</bdi></td>
                <td class="px-2 py-2 whitespace-nowrap"><bdi>{{ showAmount(e.balance, units) }}</bdi></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!data.entries.length" class="mt-2 text-muted">{{ t('accrual.exampleNothing') }}</p>
        <p v-if="data.hasMore" class="mt-2 text-sm text-muted">{{ t('accrual.exampleMore') }}</p>
      </template>
    </template>
  </section>
</template>
