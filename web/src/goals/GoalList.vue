<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import GoalDialog from './GoalDialog.vue'
import GoalForm from './GoalForm.vue'
import ProgressBar from './ProgressBar.vue'

// The goals of an employee, or without one those that others share with the person.
const props = defineProps<{ employee?: string }>()
const { t } = useI18n()
const states = ['inProgress', 'completed', 'closed'] as const
const state = ref<(typeof states)[number]>('inProgress')
const page = ref(1)
const data = ref<Schemas['SharedGoals'] & Partial<Schemas['GoalPage']>>()
const loading = ref(true)
const hidden = ref(false)
let latest = 0
// `quiet` keeps what is shown until the answer is here.
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) loading.value = true
  const query = { state: state.value, page: page.value }
  const reply = await (props.employee
    ? api.GET('/api/serenehr/1/employees/{id}/goals', { params: { path: { id: props.employee }, query } })
    : api.GET('/api/serenehr/1/goals/shared', { params: { query } })
  ).catch(() => undefined)
  if (mine !== latest) return
  // The last goal of a page can go away.
  if (reply?.data && !reply.data.goals.length && page.value > 1) return void page.value--
  data.value = reply?.data
  hidden.value = !!reply && [403, 404].includes(reply.response.status)
  loading.value = false
}
watch(() => props.employee, () => {
  state.value = 'inProgress'
  page.value = 1
})
watch([() => props.employee, state, page], () => load(), { immediate: true })
function choose(one: (typeof states)[number]) {
  state.value = one
  page.value = 1
}

const adding = ref(false)
const showing = ref(false)
const chosen = ref('')
function show(id: string) {
  chosen.value = id
  showing.value = true
}
const total = computed(() => (data.value ? states.reduce((n, s) => n + data.value!.counts[s], 0) : 0))
</script>

<template>
  <section>
    <div v-if="data" class="mb-4 flex flex-wrap items-center gap-4">
      <div role="group" :aria-label="t('goals.show')" class="flex grow flex-wrap gap-1">
        <AppButton v-for="one in states" :key="one" variant="tab" :aria-pressed="state === one" @click="choose(one)">{{ t(`goalState.${one}Count`, { n: data.counts[one] }) }}</AppButton>
      </div>
      <AppButton v-if="data.canCreate" variant="primary" @click="adding = true">{{ t('goals.add') }}</AppButton>
    </div>
    <LoadingSpinner v-if="loading" />
    <EmptyState v-else-if="hidden" quiet :title="t('goals.hidden')" />
    <EmptyState v-else-if="!data" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!data.goals.length" quiet :title="t('goals.none')" :text="employee || total ? undefined : t('goals.noneShared')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('goals.title')">
      <li v-for="goal in data.goals" :key="goal.id" class="grid gap-x-6 gap-y-2 py-3 sm:grid-cols-[minmax(0,1fr)_14rem] sm:items-center">
        <div class="min-w-0 wrap-anywhere">
          <p><button type="button" class="min-h-8 cursor-pointer text-start font-bold underline underline-offset-4 hover:text-accent" @click="show(goal.id)"><bdi>{{ goal.title }}</bdi></button></p>
          <p class="text-muted">
            <template v-if="!employee"><bdi>{{ goal.employeeName }}</bdi> · </template>
            {{ goal.completedOn ? t('goals.completedOn', { day: showDate(goal.completedOn) }) : t('goals.dueOn', { day: showDate(goal.dueDate) }) }}
            <template v-if="goal.milestones"> · {{ t('goals.steps', { done: goal.milestonesDone, n: goal.milestones }, goal.milestones) }}</template>
            <template v-if="goal.comments"> · {{ t('goals.commentCount', { n: goal.comments }, goal.comments) }}</template>
          </p>
        </div>
        <ProgressBar :percent="goal.percentComplete" />
      </li>
    </ul>
    <nav v-if="!loading && data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
    <GoalForm v-if="employee && data?.canCreate" v-model:open="adding" :employee="employee" :align="!!data.canAlign" @saved="load(true)" />
    <GoalDialog v-if="chosen" v-model:open="showing" :goal="chosen" @changed="load(true)" />
  </section>
</template>
