<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import PersonPhoto from '../people/PersonPhoto.vue'
import { on, type Day, type Person } from './month'

// A month as a list for narrow windows: the days on which anyone is away.
const props = defineProps<{ people: Person[]; days: Day[]; label: string }>()
const { t, locale } = useI18n()
const name = (date: string) => new Intl.DateTimeFormat(locale.value, { weekday: 'long', month: 'long', day: 'numeric', timeZone: 'UTC' }).format(new Date(`${date}T00:00:00Z`))
const shown = computed(() => props.days.map((day) => ({ ...day, people: props.people.filter((p) => on(p, day.date)) })).filter((day) => day.people.length))
</script>

<template>
  <ul :aria-label="label" class="divide-y divide-hair border-y border-hair">
    <li v-for="day in shown" :key="day.date" :aria-current="day.today ? 'date' : undefined" class="py-3">
      <h3 class="mb-2 font-bold">{{ name(day.date) }}<span v-if="day.today" class="ms-2 rounded bg-selected px-2 py-0.5 text-sm text-selected-ink">{{ t('away.today') }}</span></h3>
      <p v-if="day.holiday" class="mb-2 text-muted"><bdi>{{ day.holiday }}</bdi></p>
      <ul class="grid gap-2">
        <li v-for="person in day.people" :key="person.id" class="flex items-center gap-3">
          <PersonPhoto :name="person.name" :url="person.photo" />
          <div class="min-w-0 wrap-anywhere">
            <p><bdi>{{ person.name }}</bdi></p>
            <p v-if="on(person, day.date) === 'part'" class="text-sm text-muted">{{ t('away.part') }}</p>
          </div>
        </li>
      </ul>
    </li>
  </ul>
</template>
