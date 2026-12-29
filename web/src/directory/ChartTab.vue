<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import ChartPeople from './ChartPeople.vue'
import { above, chartOf, type Person } from './chart'

// Who reports to whom, as lists in lists that open and close. That works the same with a
// keyboard, a screen reader and on a phone, without moving a picture around.
const props = defineProps<{ people: Person[]; photos: boolean }>()
const { t } = useI18n()
const chart = computed(() => chartOf(props.people))
const opened = ref(new Set<string>())
// Starts with the top and who reports to them.
watch(chart, (c) => (opened.value = new Set(c.top.map((p) => p.id))), { immediate: true })
function toggle(id: string) {
  if (!opened.value.delete(id)) opened.value.add(id)
}
const chosen = ref('')
const options = computed(() => props.people.map((p) => ({ value: p.id, label: [p.name, p.values.jobTitle].filter(Boolean).join(' · ') })))
async function find(id: string) {
  if (!id) return
  for (const one of above(chart.value, id)) opened.value.add(one)
  await nextTick()
  document.getElementById(`chart-${id}`)?.scrollIntoView({ block: 'center' })
}
watch(chosen, find)
</script>

<template>
  <div class="max-w-xl"><FormField :label="t('directory.find')"><SearchInput v-model="chosen" :options="options" clearable /></FormField></div>
  <EmptyState v-if="!people.length" quiet :title="t('people.none')" />
  <ChartPeople v-else :people="chart.top" :chart="chart" :opened="opened" :chosen="chosen" :photos="photos" @toggle="toggle" />
</template>
