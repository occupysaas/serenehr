<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../app/focus'
import type { Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { fieldLabel } from '../people/fields'
import { complete, newFilter, toDraft, toFilter, type Choices, type FilterDraft } from './choices'
import FilterRow from './FilterRow.vue'

// Chooses the fields of a list, their order, who is in it and how it is sorted.
const props = defineProps<{ title: string; catalog: Schemas['ReportFields']; choices: Choices }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ choose: [choices: Choices] }>()
const { t } = useI18n()
const form = useId()
const fields = ref<string[]>([])
const who = ref('')
const day = ref('')
const sort = ref('')
const down = ref('')
const filters = ref<FilterDraft[]>([])
const adding = ref('')
const tried = ref(false)
const result = computed<Choices>(() => ({
  fields: fields.value, who: who.value === 'all' ? 'all' : 'working', day: day.value === props.catalog.today ? '' : day.value,
  filters: filters.value.map(toFilter), sort: sort.value, down: down.value === 'down',
}))
const before = ref('')
watch(open, (isOpen) => {
  if (!isOpen) return
  const c = props.choices
  fields.value = [...c.fields]
  who.value = c.who
  day.value = c.day || props.catalog.today
  sort.value = c.sort ?? ''
  down.value = c.down ? 'down' : 'up'
  filters.value = (c.filters ?? []).map(toDraft)
  adding.value = ''
  tried.value = false
  before.value = JSON.stringify(result.value)
}, { immediate: true })
const all = computed(() => props.catalog.fields.map((f) => ({ value: f.name, label: fieldLabel(t, f) })))
const labelOf = (name: string) => fieldLabel(t, props.catalog.fields.find((f) => f.name === name) ?? { name })
const left = computed(() => all.value.filter((f) => !fields.value.includes(f.value)))
function add(option: { value: string }) {
  if (option.value) fields.value.push(option.value)
  queueMicrotask(() => (adding.value = ''))
}
function move(index: number, by: number) {
  const [name] = fields.value.splice(index, 1)
  fields.value.splice(index + by, 0, name!)
}
const wrongDay = computed(() => (!day.value || day.value > props.catalog.today ? t('reports.wrongDay') : undefined))
async function show() {
  tried.value = true
  if (!fields.value.length || wrongDay.value || !filters.value.every(complete)) return focusError(`#${form}`)
  open.value = false
  emit('choose', result.value)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" :dirty="JSON.stringify(result) !== before" large>
    <form :id="form" novalidate @submit.prevent="show">
      <FormField :label="t('reports.addField')" :error="tried && !fields.length ? t('reports.noField') : undefined"><SearchInput v-model="adding" :options="left" @choose="add" /></FormField>
      <ol :aria-label="t('reports.fields')" class="mb-6 divide-y divide-hair border-y border-hair empty:hidden">
        <li v-for="(name, i) in fields" :key="name" class="flex items-center">
          <span class="min-w-0 grow wrap-anywhere">{{ labelOf(name) }}</span>
          <IconButton icon="up" :disabled="!i" :label="t('reports.moveUp', { name: labelOf(name) })" @click="move(i, -1)" />
          <IconButton icon="down" :disabled="i === fields.length - 1" :label="t('reports.moveDown', { name: labelOf(name) })" @click="move(i, 1)" />
          <IconButton icon="close" :label="t('picker.remove', { name: labelOf(name) })" @click="fields.splice(i, 1)" />
        </li>
      </ol>
      <FormRow>
        <FormField :label="t('reports.who')"><SelectInput v-model="who" :options="[{ value: 'working', label: t('reports.working') }, { value: 'all', label: t('reports.everyone') }]" /></FormField>
        <FormField :label="t('reports.asOf')" :hint="t('reports.asOfHint')" :error="tried ? wrongDay : undefined"><TextInput v-model="day" type="date" /></FormField>
      </FormRow>
      <FormRow>
        <FormField :label="t('reports.sortBy')"><SelectInput v-model="sort" :options="[{ value: '', label: t('reports.unsorted') }, ...all]" /></FormField>
        <FormField :label="t('reports.order')"><SelectInput v-model="down" :options="[{ value: 'up', label: t('reports.up') }, { value: 'down', label: t('reports.down') }]" /></FormField>
      </FormRow>
      <h3 class="mb-2 text-lg font-bold">{{ t('reports.filters') }}</h3>
      <p v-if="filters.length > 1" class="mb-2 text-muted">{{ t('reports.allFit') }}</p>
      <FilterRow v-for="(f, i) in filters" :key="f.key" v-model="filters[i]!" :number="i + 1" :fields="catalog.fields" :names="all" :tried="tried" @remove="filters.splice(i, 1)" />
      <AppButton v-if="filters.length < 20" @click="filters.push(newFilter())">{{ t('reports.addFilter') }}</AppButton>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary">{{ t('reports.show') }}</AppButton>
    </template>
  </AppDialog>
</template>
