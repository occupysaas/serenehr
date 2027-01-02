<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import { showDate, tableLabel } from '../people/fields'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import { problemText, shown, targetLabel, type Info, type Result } from './imports'
import ErasedNote from './ErasedNote.vue'
import { leftOutFile } from './leftOut'

// What an import would do, and afterwards what it did.
const props = defineProps<{ info: Info; result: Result; done: boolean; busy: boolean; account?: boolean }>()
const sameName = defineModel<boolean>('sameName', { required: true })
const emit = defineEmits<{ back: []; save: []; again: [] }>()
const { t } = useI18n()
const id = useId()
type Person = Schemas['ImportPerson']

const numbers = computed(() => [
  { what: 'added', n: props.result.added }, { what: 'changed', n: props.result.changed }, { what: 'same', n: props.result.same }, { what: 'leftOut', n: props.result.leftOut },
])
const words: Record<string, string> = { added: 'imports.added', changed: 'imports.changed', same: 'imports.same', leftOut: 'imports.leftOut',
  notReturned: 'imports.notReturned', onlyHere: 'imports.onlyHere', removed: 'imports.removed' }
const hasSameName = computed(() => sameName.value || props.result.people.some((p) => p.problems.some((q) => q.code === 'sameName')))

const only = ref('')
const options = computed(() => [{ value: '', label: t('people.everyone') }, ...numbers.value.map(({ what }) => ({ value: what, label: t(words[what]!) })), { value: 'problems', label: t('imports.withProblems') }])
const people = computed(() => props.result.people.filter((p) => !only.value || (only.value === 'problems' ? p.problems.length || p.rows?.some((r) => r.problems.length || !['added', 'changed', 'same'].includes(r.what)) : p.what === only.value)))
const size = 100
const page = ref(0)
watch([only, () => props.result], () => (page.value = 0))

const nameOfTable = (name: string) => tableLabel(t, { name, label: props.info.tables?.find((o) => o.name === name)?.label })
const made = computed(() => (props.result.made ?? []).map((m) => (m.table ? `${nameOfTable(m.table)}: ${m.label}` : m.label)))
const changesOf = (p: { what: string; changes: Person['changes'] }) => p.changes.map((c) => ({
  field: targetLabel(t, props.info.fields, c.field), from: p.what === 'added' || (c.from === null && ['jobDate', 'payDate', 'statusDate'].includes(c.field)) ? undefined : shown(t, props.info.fields, c.field, c.from), to: shown(t, props.info.fields, c.field, c.to),
}))
function saveLeftOut() {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(leftOutFile([...props.info.columns.map((c) => c.name), t('imports.reason')], props.result.people, (p) => problemText(t, props.info.fields, p)))
  link.download = `${t('imports.leftOutFile')}.csv`
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 60_000)
}
</script>

<template>
  <p class="mb-4 max-w-prose">{{ t(done ? 'imports.doneText' : 'imports.previewText') }}</p>
  <dl class="mb-4 grid grid-cols-2 gap-4 sm:max-w-2xl sm:grid-cols-4">
    <div v-for="{ what, n } in numbers" :key="what" class="rounded border border-hair p-3">
      <dt :id="`${id}-${what}`" class="text-sm text-muted">{{ t(words[what]!) }}</dt>
      <dd :aria-labelledby="`${id}-${what}`" class="text-2xl font-bold">{{ n }}</dd>
    </div>
  </dl>
  <ErasedNote :erased="result.erased" />
  <div v-if="made.length" class="mb-4 max-w-prose">
    <h3 :id="`${id}-made`" class="text-lg">{{ t('bamboohr.made') }}</h3>
    <ul :aria-labelledby="`${id}-made`" class="list-disc ps-6 wrap-anywhere"><li v-for="(m, i) in made" :key="i"><bdi>{{ m }}</bdi></li></ul>
    <p class="mt-1 text-sm text-muted">{{ t('bamboohr.madeText') }}</p>
  </div>
  <p v-if="result.linked && !done" class="mb-4 max-w-prose text-muted">{{ t('bamboohr.linked') }}</p>
  <CheckBox v-if="!done && hasSameName" v-model="sameName" :disabled="busy" :label="t('imports.sameName')" :hint="t('imports.sameNameHint')" class="mb-4" />
  <div class="mb-6 flex flex-wrap gap-2">
    <template v-if="done">
      <AppButton v-if="result.leftOut && !account" variant="primary" @click="saveLeftOut">{{ t('imports.saveLeftOut') }}</AppButton>
      <AppButton @click="emit('again')">{{ t(account ? 'bamboohr.again' : 'imports.another') }}</AppButton>
      <AppButton v-if="account" to="/people/import/bamboohr">{{ t('bamboohr.otherParts') }}</AppButton>
      <AppButton to="/people">{{ t('people.title') }}</AppButton>
    </template>
    <template v-else>
      <AppButton :disabled="busy" @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton v-if="result.leftOut && !account" @click="saveLeftOut">{{ t('imports.saveLeftOut') }}</AppButton>
      <AppButton variant="primary" :disabled="!result.people.some((p) => p.what === 'added' || p.what === 'changed') && !result.made?.length && !result.linked" :aria-busy="busy" @click="emit('save')">{{ t(busy ? 'state.loading' : 'imports.open') }}</AppButton>
    </template>
  </div>
  <div class="max-w-xs"><FormField :label="t('imports.show')"><SelectInput v-model="only" :options="options" /></FormField></div>
  <p v-if="!people.length" class="text-muted">{{ t('people.none') }}</p>
  <ul v-else :aria-label="t(account ? 'bamboohr.people' : 'imports.people')" class="max-w-4xl divide-y divide-hair border-y border-hair">
    <li v-for="p in people.slice(page * size, (page + 1) * size)" :key="p.line" class="py-3 wrap-anywhere">
      <p class="flex flex-wrap items-baseline gap-x-3">
        <bdi class="font-bold">{{ p.name || t('people.employee') }}</bdi>
        <span class="rounded bg-tag px-2 py-0.5 text-sm">{{ t(words[p.what]!) }}</span>
        <span class="text-sm text-muted">{{ account ? t('bamboohr.number', { n: p.source ?? '' }) : t('imports.line', { n: p.line }) }}</span>
      </p>
      <ul v-if="p.changes.length" class="mt-1 flex flex-wrap gap-x-5 text-sm">
        <li v-for="(c, i) in changesOf(p)" :key="i"><bdi class="text-muted">{{ c.field }}:</bdi>{{ ' ' }}<template v-if="c.from !== undefined"><bdi>{{ c.from }}</bdi>{{ ` ${t('imports.arrow')} ` }}</template><bdi>{{ c.to }}</bdi></li>
      </ul>
      <p v-for="q in p.problems" :key="q.field + q.code" class="mt-1 font-bold text-accent">{{ problemText(t, info.fields, q) }}</p>
      <ul v-if="p.rows?.length" class="mt-2 grid gap-2 border-s-2 border-hair ps-3 text-sm">
        <li v-for="(r, i) in p.rows" :key="i">
          <p class="flex flex-wrap items-baseline gap-x-2"><bdi class="font-bold">{{ nameOfTable(r.table) }}</bdi><span v-if="r.date">{{ showDate(r.date) }}</span><span class="rounded bg-tag px-2 py-0.5">{{ t(words[r.what]!) }}</span></p>
          <ul v-if="r.changes.length" class="flex flex-wrap gap-x-5">
            <li v-for="(c, j) in changesOf(r)" :key="j"><bdi class="text-muted">{{ c.field }}:</bdi>{{ ' ' }}<template v-if="c.from !== undefined"><bdi>{{ c.from }}</bdi>{{ ` ${t('imports.arrow')} ` }}</template><bdi>{{ c.to }}</bdi></li>
          </ul>
          <p v-for="q in r.problems" :key="q.field + q.code" class="font-bold text-accent">{{ problemText(t, info.fields, q) }}</p>
        </li>
      </ul>
    </li>
  </ul>
  <nav v-if="people.length > size" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
    <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
    <AppButton :disabled="(page + 1) * size >= people.length" @click="page++">{{ t('pager.next') }}</AppButton>
  </nav>
</template>
