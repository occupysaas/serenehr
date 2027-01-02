<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import { findPeople } from '../people/search'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import { useCursorList } from '../ui/cursorList'

// Who changed what, and who opened sensitive fields of others.
const { t, te } = useI18n()
type Entry = Schemas['LogEntry']
const about = ref('')
const by = ref('')
const kind = ref('')
const hidden = ref(false)
const labels = ref<Record<string, string>>({})
const list = useCursorList<Entry>(async (cursor) => {
  const query = { cursor, employee: about.value || undefined, by: by.value || undefined, kind: (kind.value || undefined) as 'changes' | undefined }
  const reply = await api.GET('/api/serenehr/1/log', { params: { query } })
  hidden.value = reply.response.status === 403
  if (reply.data?.labels) labels.value = { ...labels.value, ...reply.data.labels }
  return reply.data
})
void list.restart()
watch([about, by, kind], () => void list.restart())

const tables = ['jobInfo', 'compensation', 'employmentStatus', 'workWeek']
const subject = (e: Entry) => t(`log.${e.action}`, { what: !e.subject ? '' : labels.value[e.subject] ?? t(tables.includes(e.subject) ? `table.${e.subject}` : `log.subject.${e.subject}`) })
function field(name: string, subject?: string | null) {
  // Kinds of records have names like those of fields.
  if ((subject === 'records' || subject === 'recordRules') && te(`recordKind.${name}`, 'en')) return t(`recordKind.${name}`)
  const [scope, of] = name.split('.')
  if (of) {
    if (of === '*') return `${t(`scope.${scope}`)}: ${t('roles.everything')}`
    if (of.startsWith('fileCategory:')) return `${t(`scope.${scope}`)}: ${t('files.categoryGrant', { id: of.slice('fileCategory:'.length) })}`
    return `${t(`scope.${scope}`)}: ${labels.value[of] ?? (te(`field.${of}`, 'en') ? t(`field.${of}`) : of)}`
  }
  if (name.startsWith('fileCategory:')) return t('files.categoryGrant', { id: name.slice('fileCategory:'.length) })
  if (labels.value[name]) return labels.value[name]
  return te(`log.field.${name}`, 'en') ? t(`log.field.${name}`) : te(`field.${name}`, 'en') ? t(`field.${name}`) : name
}
const people = (e: Entry) => e.people.map((p) => p.name ?? t('log.hiddenPerson', { id: p.id }))
</script>

<template>
  <PageHeader :title="t('log.title')" />
  <EmptyState v-if="hidden" :title="t('log.hidden')" :text="t('directory.hiddenText')" />
  <div v-else class="max-w-4xl">
    <p class="mb-4 max-w-prose text-muted">{{ t('log.text') }}</p>
    <FormRow>
      <FormField :label="t('log.about')"><SearchInput v-model="about" :search="findPeople" people clearable /></FormField>
      <FormField :label="t('log.by')"><SearchInput v-model="by" :search="findPeople" people clearable /></FormField>
      <FormField :label="t('log.kind')"><SelectInput v-model="kind" :options="[{ value: '', label: t('log.everything') }, { value: 'changes', label: t('log.changes') }, { value: 'views', label: t('log.views') }]" /></FormField>
    </FormRow>
    <LoadingSpinner v-if="list.state === 'loading'" />
    <EmptyState v-else-if="list.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!list.items.length" quiet :title="t('log.none')" />
    <template v-else>
      <ol class="divide-y divide-hair border-y border-hair" :aria-label="t('log.title')">
        <li v-for="e in list.items" :key="e.id" class="py-3 wrap-anywhere">
          <p class="flex flex-wrap items-baseline gap-x-3">
            <span class="font-bold">{{ subject(e) }}</span>
            <bdi v-if="e.label">{{ e.label }}</bdi>
            <bdi v-for="(name, i) in people(e)" :key="i">{{ name }}</bdi>
            <span v-if="e.peopleCount > e.people.length">{{ t('log.more', { n: e.peopleCount - e.people.length }, e.peopleCount - e.people.length) }}</span>
            <bdi v-if="e.account">{{ e.account }}</bdi>
          </p>
          <p v-if="e.fields.length">{{ e.fields.map((f) => field(f, e.subject)).join(', ') }}</p>
          <p class="text-sm text-muted"><bdi>{{ e.by ?? t('log.server') }}</bdi> · {{ showTime(e.at) }}</p>
        </li>
      </ol>
      <ListPager :list="list" />
    </template>
  </div>
</template>
