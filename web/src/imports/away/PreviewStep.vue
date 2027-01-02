<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { showDate } from '../../people/fields'
import { showAmount, showRange, type Units } from '../../timeoff/amounts'
import AppButton from '../../ui/AppButton.vue'
import FormField from '../../ui/FormField.vue'
import SelectInput from '../../ui/SelectInput.vue'
import ErasedNote from '../ErasedNote.vue'
import PagedList from '../PagedList.vue'
import { changes, problems, type Result } from './away'

// What an import would do, and afterwards what it did.
const props = defineProps<{ result: Result; day: string; done: boolean; busy: boolean }>()
const emit = defineEmits<{ back: []; save: []; again: [] }>()
const { t } = useI18n()
const id = useId()
type Person = Result['people'][number]
type Category = Person['categories'][number]

const numbers = computed(() => [
  { what: 'changed', label: t('imports.changed'), n: props.result.people.filter(changes).length },
  { what: 'problems', label: t('imports.withProblems'), n: props.result.people.filter(problems).length },
  { what: 'same', label: t('imports.same'), n: props.result.same },
])
const made = computed(() => props.result.made.map((m) => t(m.what === 'type' ? 'awayImport.madeType' : 'awayImport.madePolicy', { name: m.name })))
const kept = computed(() => props.result.made.filter((m) => m.what === 'keep').map((m) => m.name))
const nothing = computed(() => !props.result.linked && !props.result.made.length && !props.result.people.some(changes) && !props.result.holidays.some((h) => h.what !== 'leftOut'))
const holidays = computed(() => props.result.holidays.map((h) => `${showDate(h.date)} · ${h.name} · ${h.problem ? t(h.problem === 'audience' ? 'awayImport.noAudience' : 'awayImport.wrongHoliday') : t(h.what === 'added' ? 'imports.added' : 'imports.changed')}`))

const only = ref('')
const options = computed(() => [{ value: '', label: t('people.everyone') }, { value: 'problems', label: t('imports.withProblems') }])
const people = computed(() => props.result.people.filter((p) => !only.value || problems(p)))
const size = 100
const page = ref(0)
watch([only, () => props.result], () => (page.value = 0))

const amount = (c: Category, text: string) => showAmount(text, c.units as Units)
const policy = (c: Category) => (c.given ? t('awayImport.gets', { name: c.policy }) : c.kept ? t('awayImport.keeps', { name: c.policy }) : '')
const moved = (p: Person) => p.requests.filter((q) => q.what !== 'leftOut')
const left = (p: Person) => p.requests.filter((q) => q.what === 'leftOut')
</script>

<template>
  <p class="mb-4 max-w-prose">{{ t(done ? 'imports.doneText' : 'imports.previewText') }} {{ t('awayImport.onDay', { day: showDate(day) }) }}</p>
  <dl class="mb-4 grid grid-cols-2 gap-4 sm:max-w-2xl sm:grid-cols-3">
    <div v-for="n in numbers" :key="n.what" class="rounded border border-hair p-3">
      <dt :id="`${id}-${n.what}`" class="text-sm text-muted">{{ n.label }}</dt>
      <dd :aria-labelledby="`${id}-${n.what}`" class="text-2xl font-bold">{{ n.n }}</dd>
    </div>
  </dl>
  <ErasedNote :erased="result.erased" />
  <div v-if="kept.length" class="mb-4 max-w-prose rounded border border-rule p-3">
    <p class="font-bold">{{ t('awayImport.nobodyEarns') }}</p>
    <ul class="list-disc ps-6 wrap-anywhere"><li v-for="name in kept" :key="name"><bdi>{{ name }}</bdi></li></ul>
  </div>
  <PagedList :title="t('awayImport.made')" :items="made" />
  <p v-if="result.linked && !done" class="mb-4 max-w-prose text-muted">{{ t('awayImport.linked') }}</p>
  <div class="mb-6 flex flex-wrap gap-2">
    <template v-if="done">
      <AppButton @click="emit('again')">{{ t('bamboohr.again') }}</AppButton>
      <AppButton to="/people/import/bamboohr">{{ t('bamboohr.otherParts') }}</AppButton>
      <AppButton to="/people">{{ t('people.title') }}</AppButton>
    </template>
    <template v-else>
      <AppButton :disabled="busy" @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton variant="primary" :disabled="nothing" :aria-busy="busy" @click="emit('save')">{{ t(busy ? 'state.loading' : 'imports.open') }}</AppButton>
    </template>
  </div>
  <PagedList :title="t('holidays.title')" :items="holidays" />
  <div class="max-w-xs"><FormField :label="t('imports.show')"><SelectInput v-model="only" :options="options" /></FormField></div>
  <p v-if="!people.length" class="text-muted">{{ t('people.none') }}</p>
  <ul v-else :aria-label="t('bamboohr.people')" class="max-w-4xl divide-y divide-hair border-y border-hair">
    <li v-for="p in people.slice(page * size, (page + 1) * size)" :key="p.source" class="py-3 wrap-anywhere">
      <p class="flex flex-wrap items-baseline gap-x-3"><bdi class="font-bold">{{ p.name }}</bdi><span class="text-sm text-muted">{{ t('bamboohr.number', { n: p.source }) }}</span></p>
      <ul class="mt-1 grid gap-1 text-sm">
        <li v-for="(c, i) in p.categories" :key="i">
          <p v-if="c.type"><bdi class="font-bold">{{ c.type }}</bdi><template v-if="c.added">: <bdi>{{ amount(c, c.before) }}</bdi>{{ ` ${t('imports.arrow')} ` }}<bdi>{{ amount(c, c.after) }}</bdi></template><template v-if="policy(c)">{{ ' · ' }}<bdi>{{ policy(c) }}</bdi></template><template v-if="c.next">{{ ' · ' }}{{ t('awayImport.next', { amount: amount(c, c.next.amount), day: showDate(c.next.date) }) }}</template></p>
          <p v-if="c.problem" class="font-bold text-accent">{{ t(`awayProblem.${c.problem}`) }}</p>
        </li>
      </ul>
      <details v-if="moved(p).length" class="mt-1 text-sm">
        <summary class="cursor-pointer py-1">{{ t('awayImport.moved', { n: moved(p).length }, moved(p).length) }}</summary>
        <ul class="ps-6"><li v-for="(q, i) in moved(p)" :key="i"><bdi>{{ q.type }}</bdi> · {{ showRange(t, q.start, q.end) }} · {{ t(`requestState.${q.state}`) }} · {{ t(q.what === 'added' ? 'imports.added' : 'imports.changed') }}</li></ul>
      </details>
      <ul v-if="left(p).length" class="mt-1 grid gap-1 text-sm">
        <li v-for="(q, i) in left(p)" :key="i"><bdi>{{ q.type }}</bdi> · {{ showRange(t, q.start, q.end) }} · <span class="font-bold text-accent">{{ t(`awayProblem.${q.problem}`, { day: q.day ? showDate(q.day) : '' }) }}</span></li>
      </ul>
    </li>
  </ul>
  <nav v-if="people.length > size" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
    <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
    <AppButton :disabled="(page + 1) * size >= people.length" @click="page++">{{ t('pager.next') }}</AppButton>
  </nav>
</template>
