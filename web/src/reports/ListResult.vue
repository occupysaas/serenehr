<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { fieldLabel } from '../people/fields'
import { showCell, type Choices, type Field } from './choices'

// The people of a list, as a table that scrolls in a narrow window.
const props = defineProps<{ choices: Choices; fields: Field[] }>()
const { t } = useI18n()
const data = ref<Schemas['ReportRows']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
const page = ref(1)
let latest = 0
async function load() {
  const mine = ++latest
  state.value = 'loading'
  const reply = await api.POST('/api/serenehr/1/reports/run', { body: { choices: props.choices, page: page.value } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  state.value = reply?.data ? 'done' : 'failed'
}
watch(() => props.choices, () => {
  page.value = 1
  void load()
}, { immediate: true })
function turn(by: number) {
  page.value += by
  void load()
}
// A shared list can have fields that this reader sees for nobody.
const types = computed(() => props.choices.fields.map((name) => props.fields.find((f) => f.name === name)?.type ?? 'text'))
const labelOf = (name: string) => fieldLabel(t, props.fields.find((f) => f.name === name) ?? { name, label: data.value?.labels?.[name] })
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <template v-else-if="data">
    <p class="mb-4 text-muted" role="status">{{ t('reports.people', { n: data.total }, data.total) }}<template v-if="data.leftOut"> · {{ t('reports.leftOut', { n: data.leftOut }, data.leftOut) }}</template></p>
    <div v-if="data.rows.length" class="overflow-x-auto" role="region" :aria-label="t('reports.list')" tabindex="0">
      <table class="w-full border-collapse">
        <thead><tr class="border-b border-rule align-bottom"><th v-for="name in choices.fields" :key="name" scope="col" class="min-w-32 p-2 text-start">{{ labelOf(name) }}</th></tr></thead>
        <tbody>
          <tr v-for="r in data.rows" :key="r.id" class="border-b border-hair align-top">
            <td v-for="(value, i) in r.values" :key="i" class="max-w-80 p-2 wrap-anywhere">
              <span v-if="r.hidden.includes(i)" class="text-muted italic">{{ t('reports.hidden') }}</span>
              <span v-else-if="value === null" class="text-muted">{{ t('people.noValue') }}</span>
              <bdi v-else>{{ showCell(t, types[i]!, value) }}</bdi>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <nav v-if="page > 1 || data.hasMore" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="turn(-1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="turn(1)">{{ t('pager.next') }}</AppButton>
    </nav>
  </template>
</template>
