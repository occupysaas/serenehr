<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import { showDate } from '../people/fields'
import { showWeek } from '../people/week'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import HolidayDialog from './HolidayDialog.vue'
import WeekDialog from './WeekDialog.vue'

// The holidays of a year, and which of them the person has.
const { t } = useI18n()
type Holiday = Schemas['YearHoliday']
const data = ref<Schemas['Holidays']>()
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
const year = ref<number>()
let latest = 0
async function load() {
  const mine = ++latest
  const reply = await api.GET('/api/serenehr/1/holidays', { params: { query: { year: year.value } } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  year.value = reply?.data?.year ?? year.value
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
void load()
function go(step: number) {
  year.value = data.value!.year + step
  state.value = 'loading'
  void load()
}
const when = (h: Holiday) => (h.endDate ? t('holidays.range', { from: showDate(h.startDate), to: showDate(h.endDate) }) : showDate(h.startDate))
const editing = ref(false)
const removing = ref(false)
const changingWeek = ref(false)
const holiday = ref<Holiday>()
function edit(one?: Holiday) {
  holiday.value = one
  editing.value = true
}
function remove(one: Holiday) {
  holiday.value = one
  removing.value = true
}
</script>

<template>
  <PageHeader :title="t('holidays.title')"><AppButton v-if="data?.canManage" variant="primary" @click="edit()">{{ t('holidays.add') }}</AppButton></PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('holidays.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="state === 'loading' || !data" />
  <div v-else class="max-w-3xl">
    <div class="mb-4 flex items-center gap-4">
      <AppButton @click="go(-1)">{{ data.year - 1 }}</AppButton>
      <h2 class="text-lg">{{ data.year }}</h2>
      <AppButton @click="go(1)">{{ data.year + 1 }}</AppButton>
    </div>
    <EmptyState v-if="!data.holidays.length" quiet :title="t('holidays.none')" />
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="h in data.holidays" :key="h.id" class="flex min-h-14 items-center gap-2 py-2">
        <div class="min-w-0 grow wrap-anywhere">
          <p class="font-bold"><bdi>{{ h.name }}</bdi></p>
          <p class="text-muted">{{ when(h) }}</p>
        </div>
        <span v-if="h.applies === false" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('holidays.notYours') }}</span>
        <template v-if="data.canManage">
          <IconButton icon="edit" :label="t('people.editGroup', { group: h.name })" @click="edit(h)" />
          <IconButton icon="trash" :label="t('holidays.remove', { name: h.name })" @click="remove(h)" />
        </template>
      </li>
    </ul>
    <section class="mt-8">
      <div class="mb-2 flex flex-wrap items-center gap-4">
        <h2 class="grow text-lg">{{ t('week.company') }}</h2>
        <AppButton v-if="data.canManage" :aria-label="t('people.editGroup', { group: t('week.company') })" @click="changingWeek = true">{{ t('action.edit') }}</AppButton>
      </div>
      <p>{{ showWeek(data.workWeek) }}</p>
      <p class="text-sm text-muted">{{ t('week.companyText') }}</p>
    </section>
    <template v-if="data.canManage">
      <HolidayDialog v-model:open="editing" :holiday="holiday" :options="data.options" @saved="load" />
      <WeekDialog v-model:open="changingWeek" :hours="data.workWeek" @saved="load" />
      <RemoveDialog v-if="holiday" v-model:open="removing" :title="t('holidays.remove', { name: holiday.name })" :text="t('holidays.removeText')"
        :remove="() => api.DELETE('/api/v1/holidays/{id}', { params: { path: { id: Number(holiday!.id) } } })" @removed="load" />
    </template>
  </div>
</template>
