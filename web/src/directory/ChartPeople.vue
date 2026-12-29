<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PersonPhoto from '../people/PersonPhoto.vue'
import AppIcon from '../ui/AppIcon.vue'
import type { Chart, Person } from './chart'

// People at one level of the chart, each with those below.
defineProps<{ people: Person[]; chart: Chart; opened: Set<string>; chosen: string; photos: boolean }>()
defineEmits<{ toggle: [id: string] }>()
const { t } = useI18n()
</script>

<template>
  <ul class="grid gap-1">
    <li v-for="p in people" :key="p.id">
      <div :id="`chart-${p.id}`" :aria-current="p.id === chosen || undefined" class="flex min-h-14 items-center gap-2 rounded border border-transparent pe-2 aria-[current=true]:border-selected-rule aria-[current=true]:bg-selected aria-[current=true]:text-selected-ink">
        <button v-if="chart.reports.get(p.id)?.length" type="button" class="inline-flex size-11 shrink-0 cursor-pointer items-center justify-center rounded hover:bg-tag" :aria-expanded="opened.has(p.id)"
          :aria-label="t('directory.reports', { name: p.name, n: chart.reports.get(p.id)!.length }, chart.reports.get(p.id)!.length)" @click="$emit('toggle', p.id)">
          <AppIcon name="chevron" :class="{ 'rotate-90 rtl:-rotate-90': opened.has(p.id) }" />
        </button>
        <span v-else class="size-11 shrink-0" />
        <PersonPhoto v-if="photos" :name="p.name" :url="p.values.photoUrl" />
        <div class="min-w-0 wrap-anywhere">
          <p class="font-bold"><RouterLink v-if="p.profile" :to="`/people?employee=${p.id}`" class="inline-block min-h-6 underline"><bdi>{{ p.name }}</bdi></RouterLink><bdi v-else>{{ p.name }}</bdi></p>
          <p v-if="p.values.jobTitle" class="text-sm" :class="p.id === chosen ? '' : 'text-muted'"><bdi>{{ p.values.jobTitle }}</bdi></p>
        </div>
      </div>
      <ChartPeople v-if="opened.has(p.id) && chart.reports.get(p.id)?.length" class="ms-3 mt-1 border-s border-hair ps-1 sm:ms-5 sm:ps-4"
        :people="chart.reports.get(p.id)!" :chart="chart" :opened="opened" :chosen="chosen" :photos="photos" @toggle="$emit('toggle', $event)" />
    </li>
  </ul>
</template>
