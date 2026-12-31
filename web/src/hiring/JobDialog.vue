<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import JobForm from './JobForm.vue'
import { experienceKey, statusKey } from './jobs'
import TextBlocks from './TextBlocks.vue'

// One opening, and what the person may do with it.
const props = defineProps<{ job: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const job = ref<Schemas['JobDetails']>()
const state = ref<'loading' | 'failed' | 'gone' | 'done'>('loading')
const problem = ref('')
const thanks = ref(false)
let latest = 0
async function load() {
  const mine = ++latest
  const reply = await api.GET('/api/serenehr/1/jobs/{id}', { params: { path: { id: props.job } } }).catch(() => undefined)
  if (mine !== latest) return
  job.value = reply?.data
  state.value = reply?.data ? 'done' : reply?.response.status === 404 ? 'gone' : 'failed'
}
watch([() => props.job, open], ([, shown]) => {
  if (!shown) return
  state.value = 'loading'
  job.value = undefined
  problem.value = ''
  thanks.value = false
  void load()
}, { immediate: true })
const status = useTemplateRef<HTMLElement>('status')
async function changed() {
  problem.value = ''
  thanks.value = false
  await load()
  emit('changed')
  // The button that was used can be gone. The new status is read out, and the keyboard goes on from there.
  await nextTick()
  if (document.activeElement === document.body) status.value?.focus()
}

const params = computed(() => ({ path: { id: props.job } }))
const patch = (status: Schemas['JobStatus']) => () => api.PATCH('/api/serenehr/1/jobs/{id}', { params: params.value, body: { status } })
const busy = ref('')
async function run(what: string, send: () => Promise<{ response: Response }>) {
  if (busy.value) return
  busy.value = what
  problem.value = ''
  thanks.value = false
  const reply = await send().catch(() => undefined)
  if (reply?.response.ok) {
    await changed()
    thanks.value = what === 'confirm'
  } else {
    const code = reply?.response.status ?? 0
    // Someone else changed it, so show how it is now.
    if ([403, 404, 409].includes(code)) await changed()
    problem.value = t([403, 409].includes(code) ? 'hiring.changedSince' : code === 400 ? 'hiring.refused' : 'error.connection')
  }
  busy.value = ''
}
const asking = ref(false)
function publish() {
  problem.value = ''
  if (!job.value!.description) problem.value = t('hiring.needsText')
  else if (!job.value!.compensation) asking.value = true
  else void run('publish', patch('Open'))
}
const confirm = () => run('confirm', () => api.POST('/api/serenehr/1/jobs/{id}/still-hiring', { params: params.value }))
const restore = () => run('restore', () => api.POST('/api/serenehr/1/jobs/{id}/restore', { params: params.value }))
function removed() {
  open.value = false
  emit('changed')
}
const editing = ref(false)
const removing = ref(false)
const facts = computed(() => {
  const one = job.value!
  return [
    [t('hiring.place'), t(`jobPlace.${one.place}`)], [t('field.location'), one.location], [t('field.department'), one.department], [t('hiring.employment'), one.employmentType],
    [t('hiring.experience'), one.experience && t(`jobExperience.${experienceKey[one.experience]}`)], [t('hiring.pay'), one.compensation], [t('hiring.code'), one.internalCode],
    [t('hiring.lead'), one.lead?.name], [t('hiring.team'), one.team.map((p) => p.name).join(', ')], [t('hiring.lastActive'), showDate(one.activeOn)],
  ].filter(([, value]) => value)
})
</script>

<template>
  <AppDialog v-model:open="open" :title="job?.title ?? t('hiring.opening')" large>
    <template #title><bdi class="tracking-normal normal-case">{{ job?.title ?? t('hiring.opening') }}</bdi></template>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'gone'" :title="t('hiring.gone')" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="job">
      <p class="mb-3 flex flex-wrap items-center gap-3">
        <span ref="status" tabindex="-1" class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`jobStatus.${statusKey[job.status]}`) }}</span>
        <a v-if="job.publicPath" :href="job.publicPath" class="font-bold underline underline-offset-4">{{ t('hiring.publicPage') }}</a>
      </p>
      <p v-if="job.onHoldOn" class="mb-3 font-bold text-accent">{{ t('hiring.holdSoon', { day: showDate(job.onHoldOn) }) }}</p>
      <p v-if="job.expired" class="mb-3 font-bold text-accent">{{ t('hiring.expired') }}</p>
      <p v-if="job.leadMissing" class="mb-3 font-bold text-accent">{{ t('hiring.leadMissing') }}</p>
      <div class="mb-4 flex flex-wrap gap-2 empty:hidden">
        <template v-if="job.status === 'Deleted'">
          <AppButton v-if="job.rights.manage" :aria-busy="busy === 'restore'" @click="restore">{{ t('hiring.restore') }}</AppButton>
        </template>
        <template v-else>
          <AppButton v-if="job.rights.confirm && (job.status === 'Open' || job.expired)" :aria-busy="busy === 'confirm'" @click="confirm">{{ t('hiring.stillHiring') }}</AppButton>
          <AppButton v-if="job.rights.manage && job.status !== 'Open'" variant="primary" :aria-busy="busy === 'publish'" @click="publish">{{ t('hiring.publish') }}</AppButton>
          <AppButton v-if="job.rights.edit" @click="editing = true">{{ t('goals.changeShort') }}</AppButton>
          <AppButton v-if="job.rights.pause && (job.status === 'Open' || job.expired)" :aria-busy="busy === 'hold'" @click="run('hold', patch('On Hold'))">{{ t('hiring.hold') }}</AppButton>
          <AppButton v-if="job.rights.pause && ['Open', 'On Hold'].includes(job.status)" :aria-busy="busy === 'fill'" @click="run('fill', patch('Filled'))">{{ t('hiring.fill') }}</AppButton>
          <AppButton v-if="job.rights.manage && ['Open', 'On Hold'].includes(job.status)" :aria-busy="busy === 'cancel'" @click="run('cancel', patch('Canceled'))">{{ t('hiring.cancel') }}</AppButton>
          <AppButton v-if="job.rights.manage" variant="danger" @click="removing = true">{{ t('goals.deleteShort') }}</AppButton>
        </template>
      </div>
      <div role="alert"><p v-if="problem" class="mb-3 font-bold text-accent">{{ problem }}</p></div>
      <div role="status"><p v-if="thanks" class="mb-3 font-bold">{{ t('hiring.thanks') }}</p></div>
      <dl class="mb-6 grid gap-x-6 gap-y-3 sm:grid-cols-2">
        <div v-for="[name, value] in facts" :key="name!" class="min-w-0 wrap-anywhere"><dt class="text-sm text-muted">{{ name }}</dt><dd><bdi>{{ value }}</bdi></dd></div>
      </dl>
      <TextBlocks v-if="job.blocks.length" :blocks="job.blocks" />
      <p v-else class="text-muted">{{ t('hiring.noText') }}</p>

      <JobForm v-if="job.rights.edit" v-model:open="editing" :job="job" :manage="job.rights.manage" @saved="changed" />
      <RemoveDialog v-model:open="asking" :title="t('hiring.noPay')" :text="t('hiring.noPayText')" :action="t('hiring.publishAnyway')" :keep="t('hiring.back')" :remove="patch('Open')" @removed="changed" />
      <RemoveDialog v-model:open="removing" :title="t('hiring.delete')" :text="t('hiring.deleteText')" :action="t('goals.deleteShort')"
        :remove="() => api.DELETE('/api/serenehr/1/jobs/{id}', { params })" @removed="removed" />
    </template>
  </AppDialog>
</template>
