<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import { showRange } from '../timeoff/amounts'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import AwayDays from './AwayDays.vue'
import AwayMonth from './AwayMonth.vue'
import AwaySettingsDialog from './AwaySettingsDialog.vue'
import FeedDialog from './FeedDialog.vue'
import { daysOf, next } from './month'

// Who is away in a month, without the reason. The month and the choices are in the address.
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const text = (name: string) => (typeof route.query[name] === 'string' ? route.query[name] : '')
const page = computed(() => Math.max(1, Math.trunc(Number(text('page'))) || 1))
const data = ref<Schemas['Away']>()
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
// Without one in the address it is the month of the company's today, which the server knows.
const month = computed(() => (/^\d{4}-(0[1-9]|1[0-2])$/.test(text('month')) ? text('month') : data.value?.today.slice(0, 7)))
let latest = 0
async function load() {
  const mine = ++latest
  state.value = 'loading'
  const query = { month: month.value, who: text('show') === 'reports' ? ('reports' as const) : undefined, department: text('department') || undefined, location: text('location') || undefined, page: page.value }
  const reply = await api.GET('/api/serenehr/1/away', { params: { query } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data ?? data.value
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
// Leaving the page changes the address too, before the page is gone.
watch(() => route.query, () => route.path === '/away' && void load(), { immediate: true })
const go = (change: Record<string, string>) =>
  void router.push({ query: Object.fromEntries(Object.entries({ ...route.query, page: '', ...change }).filter(([, value]) => value)) })
const choice = (name: string) => computed({ get: () => text(name), set: (value: string) => go({ [name]: value }) })
const show = choice('show')
const department = choice('department')
const location = choice('location')
const options = (all: Schemas['AwayOption'][]) => [{ value: '', label: t('away.any') }, ...all.map((o) => ({ value: o.id, label: o.name }))]

const title = computed(() => month.value && new Intl.DateTimeFormat(locale.value, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${month.value}-01T00:00:00Z`)))
const days = computed(() => (data.value && month.value ? daysOf(month.value, data.value.holidays, data.value.today) : []))
const outside = computed(() => !!data.value && days.value.length > 0 && (days.value[0]!.date < data.value.first || days.value.at(-1)!.date > data.value.last))
const subscribing = ref(false)
const changing = ref(false)
</script>

<template>
  <PageHeader :title="t('away.title')">
    <template v-if="data && state !== 'hidden'">
      <AppButton v-if="data.feeds" @click="subscribing = true">{{ t('away.feed') }}</AppButton>
      <AppButton v-if="data.settings" @click="changing = true">{{ t('away.settings') }}</AppButton>
    </template>
  </PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('away.hidden')" :text="t('directory.hiddenText')" />
  <template v-else>
    <template v-if="data && month">
      <FormRow class="max-w-3xl">
        <FormField :label="t('away.show')"><SelectInput v-model="show" :options="[{ value: '', label: t('away.everyone') }, ...(data.reports ? [{ value: 'reports', label: t('away.reports') }] : [])]" /></FormField>
        <FormField v-if="data.departments.length > 1 || department" :label="t('field.department')"><SelectInput v-model="department" :options="options(data.departments)" /></FormField>
        <FormField v-if="data.locations.length > 1 || location" :label="t('field.location')"><SelectInput v-model="location" :options="options(data.locations)" /></FormField>
      </FormRow>
      <div class="mb-4 flex flex-wrap items-center gap-2">
        <IconButton icon="chevron" class="rotate-180" :label="t('away.previousMonth')" @click="go({ month: next(month, -1) })" />
        <h2 class="min-w-44 text-center text-lg" aria-live="polite">{{ title }}</h2>
        <IconButton icon="chevron" :label="t('away.nextMonth')" @click="go({ month: next(month, 1) })" />
        <AppButton v-if="month !== data.today.slice(0, 7)" @click="go({ month: '' })">{{ t('away.today') }}</AppButton>
      </div>
    </template>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="data && title">
      <ul v-if="data.holidays.length" :aria-label="t('holidays.title')" class="mb-4 text-muted">
        <li v-for="h in data.holidays" :key="h.name + h.start" class="wrap-anywhere"><span aria-hidden="true">★ </span><bdi>{{ h.name }}</bdi> · {{ showRange(t, h.start, h.end) }}</li>
      </ul>
      <EmptyState v-if="!data.people.length" :title="t('away.nobody')" />
      <template v-else>
        <AwayMonth class="max-md:hidden" :people="data.people" :days="days" :label="title" />
        <AwayDays class="md:hidden" :people="data.people" :days="days" :label="title" />
      </template>
      <p v-if="outside" class="mt-4 text-muted">{{ t('away.window', { from: showDate(data.first), to: showDate(data.last) }) }}</p>
      <nav v-if="page > 1 || data.hasMore" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
        <AppButton :disabled="page === 1" @click="go({ page: String(page - 1) })">{{ t('pager.previous') }}</AppButton>
        <AppButton :disabled="!data.hasMore" @click="go({ page: String(page + 1) })">{{ t('pager.next') }}</AppButton>
      </nav>
    </template>
    <FeedDialog v-model:open="subscribing" />
    <AwaySettingsDialog v-if="data?.settings" v-model:open="changing" :settings="data.settings" @saved="load" />
  </template>
</template>
