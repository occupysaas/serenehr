<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PersonPhoto from '../people/PersonPhoto.vue'
import { on, type Day, type Person } from './month'

// A month as a table: a row for each person, a column for each day.
defineProps<{ people: Person[]; days: Day[]; label: string }>()
const { t, locale } = useI18n()
const show = (date: string, options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(locale.value, { ...options, timeZone: 'UTC' }).format(new Date(`${date}T00:00:00Z`))
</script>

<template>
  <!-- In a narrow window the days scroll, and the names stay. -->
  <div class="relative overflow-x-auto" role="region" :aria-label="label" tabindex="0">
    <table class="w-full border-collapse">
      <thead>
        <tr class="border-b border-rule align-bottom">
          <th scope="col" class="sticky start-0 z-10 bg-bg p-2 text-start">{{ t('account.name') }}</th>
          <th v-for="day in days" :key="day.date" scope="col" :aria-current="day.today ? 'date' : undefined" :class="{ 'bg-tag': day.weekend }" class="min-w-6 px-0 py-1 text-center text-sm font-normal">
            <span class="sr-only">{{ show(day.date, { dateStyle: 'full' }) }}{{ day.holiday ? `, ${day.holiday}` : '' }}</span>
            <span aria-hidden="true" class="grid justify-items-center" :title="day.holiday">
              <span class="h-4 leading-4 font-bold">{{ day.holiday ? '★' : '' }}</span>
              <span class="text-muted">{{ show(day.date, { weekday: 'narrow' }) }}</span>
              <span :class="day.today ? 'border-selected-rule font-bold' : 'border-transparent'" class="min-w-6 border-b-4">{{ show(day.date, { day: 'numeric' }) }}</span>
            </span>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="person in people" :key="person.id" class="border-b border-hair">
          <th scope="row" class="sticky start-0 z-10 max-w-56 min-w-40 bg-bg p-2 text-start">
            <span class="flex items-center gap-2"><PersonPhoto :name="person.name" :url="person.photo" /><bdi class="min-w-0 wrap-anywhere">{{ person.name }}</bdi></span>
          </th>
          <td v-for="day in days" :key="day.date" :class="{ 'bg-tag': day.weekend }" class="p-0">
            <template v-if="on(person, day.date)">
              <span class="sr-only">{{ t(on(person, day.date) === 'part' ? 'away.partOfDay' : 'away.away') }}</span>
              <span aria-hidden="true" class="flex h-6 items-end"><span :class="on(person, day.date) === 'part' ? 'h-3' : 'h-6'" class="block w-full bg-ink" /></span>
            </template>
          </td>
        </tr>
      </tbody>
    </table>
    <p aria-hidden="true" class="mt-3 flex flex-wrap items-center gap-x-6 gap-y-1 text-sm text-muted">
      <span class="flex items-center gap-2"><span class="size-4 bg-ink" />{{ t('away.away') }}</span>
      <span class="flex items-center gap-2"><span class="flex size-4 items-end border border-hair"><span class="h-2 w-full bg-ink" /></span>{{ t('away.part') }}</span>
    </p>
  </div>
</template>
