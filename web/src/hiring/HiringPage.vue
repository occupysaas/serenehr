<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import CareersDialog from './CareersDialog.vue'
import JobDialog from './JobDialog.vue'
import JobForm from './JobForm.vue'
import { statuses, statusKey } from './jobs'

// The openings that the person manages, or is on the team of.
const { t } = useI18n()
const status = ref('')
const page = ref(1)
const data = ref<Schemas['JobPage']>()
const loading = ref(true)
let latest = 0
// `quiet` keeps what is shown until the answer is here.
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) loading.value = true
  const query = { page: page.value, status: (status.value || undefined) as Schemas['JobStatus'] | undefined }
  const reply = await api.GET('/api/serenehr/1/jobs', { params: { query } }).catch(() => undefined)
  if (mine !== latest) return
  // The last opening of a page can go away.
  if (reply?.data && !reply.data.jobs.length && page.value > 1) return void page.value--
  data.value = reply?.data
  loading.value = false
}
watch(status, () => (page.value = 1))
watch([status, page], () => load(), { immediate: true })
const choices = computed(() => [{ value: '', label: t('hiring.all') }, ...statuses.filter((s) => s !== 'Deleted' || data.value?.canCreate || status.value === s).map((s) => ({ value: s, label: t(`jobStatus.${statusKey[s]}`) }))])

const adding = ref(false)
const careers = ref(false)
const showing = ref(false)
const chosen = ref('')
function show(id: string) {
  chosen.value = id
  showing.value = true
}
function added(id: string) {
  void load(true)
  if (id) show(id)
}
</script>

<template>
  <PageHeader :title="t('hiring.title')">
    <template v-if="data?.canCreate">
      <AppButton @click="careers = true">{{ t('careers.title') }}</AppButton>
      <AppButton variant="primary" @click="adding = true">{{ t('hiring.add') }}</AppButton>
    </template>
  </PageHeader>
  <section class="max-w-4xl">
    <div class="max-w-xs"><FormField :label="t('hiring.show')"><SelectInput v-model="status" :options="choices" /></FormField></div>
    <LoadingSpinner v-if="loading" />
    <EmptyState v-else-if="!data" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!data.jobs.length" quiet :title="t('hiring.nothing')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('hiring.title')">
      <li v-for="job in data.jobs" :key="job.id" class="py-3 wrap-anywhere">
        <div class="flex flex-wrap items-center gap-x-3">
          <button type="button" class="min-h-8 cursor-pointer text-start font-bold underline underline-offset-4 hover:text-accent" @click="show(job.id)"><bdi>{{ job.title }}</bdi></button>
          <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`jobStatus.${statusKey[job.status]}`) }}</span>
        </div>
        <p class="flex flex-wrap gap-x-3 text-muted">
          <span>{{ t(`jobPlace.${job.place}`) }}</span>
          <bdi v-if="job.location">{{ job.location }}</bdi>
          <bdi v-if="job.department">{{ job.department }}</bdi>
          <span v-if="job.lead">{{ t('hiring.lead') }}: <bdi>{{ job.lead.name }}</bdi></span>
          <span>{{ t('hiring.lastActive') }}: {{ showDate(job.activeOn) }}</span>
        </p>
        <p v-if="job.onHoldOn" class="font-bold text-accent">{{ t('hiring.holdSoon', { day: showDate(job.onHoldOn) }) }}</p>
        <p v-if="job.expired" class="font-bold text-accent">{{ t('hiring.expired') }}</p>
        <p v-if="job.leadMissing && job.status !== 'Deleted'" class="font-bold text-accent">{{ t('hiring.leadMissing') }}</p>
      </li>
    </ul>
    <nav v-if="!loading && data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
    <JobForm v-if="data?.canCreate" v-model:open="adding" manage @saved="added" />
    <CareersDialog v-if="data?.canCreate" v-model:open="careers" />
    <JobDialog v-if="chosen" v-model:open="showing" :job="chosen" @changed="load(true)" />
  </section>
</template>
