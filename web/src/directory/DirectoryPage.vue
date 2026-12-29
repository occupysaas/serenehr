<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { lower } from '../i18n'
import PersonPhoto from '../people/PersonPhoto.vue'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import { useTabs } from '../ui/tabs'
import ChartTab from './ChartTab.vue'
import FieldsDialog from './FieldsDialog.vue'
import type { Person } from './chart'

// Everyone who works here: how to reach them, and who reports to whom.
const { t } = useI18n()
const directory = ref<Schemas['Directory']>()
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
async function load() {
  const reply = await api.GET('/api/serenehr/1/directory').catch(() => undefined)
  if (reply?.data) {
    const collator = new Intl.Collator()
    directory.value = { ...reply.data, people: reply.data.people.sort((a, b) => collator.compare(a.name, b.name)) }
  }
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
void load()
const tab = ref('people')
const reporting = computed(() => !!directory.value?.fields.includes('supervisor'))
useTabs(() => [{ key: 'people', label: t('directory.people') }, ...(reporting.value ? [{ key: 'chart', label: t('directory.chart') }] : [])], tab)

const search = ref('')
const about = (p: Person) => ['jobTitle', 'department', 'division', 'location'].map((f) => p.values[f]).filter(Boolean).join(' · ')
const phone = (p: Person) => [p.values.workPhone, p.values.workPhoneExtension && t('directory.extension', { number: p.values.workPhoneExtension })].filter(Boolean).join(' ')
const found = computed(() => {
  const words = lower(search.value).split(/\s+/).filter(Boolean)
  return (directory.value?.people ?? []).filter((p) => {
    const text = lower([p.name, about(p), p.values.workEmail].join(' '))
    return words.every((w) => text.includes(w))
  })
})
const size = 100
const list = useCursorList<Person>(async (cursor) => {
  const from = Number(cursor ?? 0)
  const next = from + size
  return { results: found.value.slice(from, next), _links: next < found.value.length ? { next: `/?cursor=${next}` } : {} }
})
watch(found, list.restart, { immediate: true })
const choosing = ref(false)
</script>

<template>
  <PageHeader :title="t('directory.title')"><AppButton v-if="directory?.choices.length" @click="choosing = true">{{ t('directory.choose') }}</AppButton></PageHeader>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'hidden'" :title="t('directory.hidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <template v-else-if="directory">
    <TabList :label="t('directory.title')" />
    <TabPanel tab="people" class="pt-4">
      <form role="search" class="max-w-xl" @submit.prevent>
        <FormField :label="t('directory.search')"><TextInput v-model="search" type="search" autocomplete="off" /></FormField>
      </form>
      <EmptyState v-if="!found.length" :title="t('people.none')" :text="t('directory.noneText')" />
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="p in list.items" :key="p.id" class="flex flex-wrap items-center gap-x-4 gap-y-1 px-2 py-2">
          <PersonPhoto v-if="directory.fields.includes('photoUrl')" :name="p.name" :url="p.values.photoUrl" />
          <div class="min-w-48 flex-1 wrap-anywhere">
            <p class="font-bold"><RouterLink v-if="p.profile" :to="`/people?employee=${p.id}`" class="inline-block min-h-6 underline"><bdi>{{ p.name }}</bdi></RouterLink><bdi v-else>{{ p.name }}</bdi> <span v-if="p.values.pronouns" class="font-normal text-muted"><bdi>{{ p.values.pronouns }}</bdi></span></p>
            <p class="text-muted"><bdi>{{ about(p) }}</bdi></p>
            <p v-if="p.values.supervisor" class="text-sm text-muted">{{ t('field.supervisor') }}: <bdi>{{ p.values.supervisor }}</bdi></p>
            <p v-if="p.values.hireDate" class="text-sm text-muted">{{ t('field.hireDate') }}: {{ showDate(p.values.hireDate) }}</p>
          </div>
          <div class="grid min-w-48 flex-1 justify-items-start wrap-anywhere">
            <a v-if="p.values.workEmail" :href="`mailto:${p.values.workEmail}`" class="min-h-6 text-accent underline"><bdi>{{ p.values.workEmail }}</bdi></a>
            <a v-if="p.values.workPhone" :href="`tel:${p.values.workPhone.replace(/[^\d+]/g, '')}`" class="min-h-6 text-accent underline"><bdi dir="ltr">{{ phone(p) }}</bdi></a>
            <a v-if="p.values.mobilePhone" :href="`tel:${p.values.mobilePhone.replace(/[^\d+]/g, '')}`" class="min-h-6 text-accent underline"><bdi dir="ltr">{{ p.values.mobilePhone }}</bdi></a>
            <a v-if="p.values.linkedinUrl" :href="p.values.linkedinUrl" target="_blank" rel="noopener noreferrer" class="min-h-6 text-accent underline">LinkedIn</a>
          </div>
        </li>
      </ul>
      <ListPager :list="list" />
    </TabPanel>
    <TabPanel v-if="reporting" tab="chart" class="pt-4"><ChartTab :people="directory.people" :photos="directory.fields.includes('photoUrl')" /></TabPanel>
    <FieldsDialog v-if="directory.choices.length" v-model:open="choosing" :fields="directory.fields" :choices="directory.choices" @saved="load" />
  </template>
</template>
