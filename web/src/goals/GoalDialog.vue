<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import CloseDialog from './CloseDialog.vue'
import CommentList from './CommentList.vue'
import GoalForm from './GoalForm.vue'
import ProgressBar from './ProgressBar.vue'
import ProgressDialog from './ProgressDialog.vue'
import ShareDialog from './ShareDialog.vue'

// One goal with its milestones, people and comments, and what the person may do with it.
const props = defineProps<{ goal: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const goal = ref<Schemas['GoalDetails']>()
const state = ref<'loading' | 'failed' | 'gone' | 'done'>('loading')
const failed = ref('')
// Closing a goal can add a comment.
const comments = ref(0)
let latest = 0
async function load() {
  const mine = ++latest
  const reply = await api.GET('/api/serenehr/1/goals/{id}', { params: { path: { id: props.goal } } }).catch(() => undefined)
  if (mine !== latest) return
  goal.value = reply?.data
  state.value = reply?.data ? 'done' : reply?.response.status === 404 ? 'gone' : 'failed'
}
watch([() => props.goal, open], ([, shown]) => {
  if (!shown) return
  state.value = 'loading'
  goal.value = undefined
  failed.value = ''
  void load()
}, { immediate: true })
async function changed() {
  failed.value = ''
  comments.value++
  await load()
  emit('changed')
}
const params = computed(() => ({ path: { employeeId: goal.value!.employeeId, goalId: props.goal } }))

const ticking = ref('')
async function tick(step: Schemas['GoalStep'], complete: boolean) {
  if (ticking.value) return
  ticking.value = step.id
  failed.value = ''
  const reply = await api.PUT('/api/v1/performance/employees/{employeeId}/goals/{goalId}/milestones/{milestoneId}/progress', {
    params: { path: { ...params.value.path, milestoneId: step.id } }, body: { complete },
  }).catch(() => undefined)
  await load()
  ticking.value = ''
  // The box was replaced. Whoever uses the keyboard goes on from the same one.
  await nextTick()
  if (document.activeElement === document.body) document.querySelector<HTMLElement>(`[data-milestone="${step.id}"] input`)?.focus()
  if (reply?.response.ok) emit('changed')
  else failed.value = keepingText(t, reply)
}
const reopening = ref(false)
async function reopen() {
  if (reopening.value) return
  reopening.value = true
  failed.value = ''
  const reply = await api.POST('/api/v1/performance/employees/{employeeId}/goals/{goalId}/reopen', { params: params.value }).catch(() => undefined)
  if (reply?.response.ok) await changed()
  else failed.value = keepingText(t, reply)
  reopening.value = false
}
function removed() {
  open.value = false
  emit('changed')
}
const editing = ref(false)
const setting = ref(false)
const closing = ref(false)
const sharing = ref(false)
const removing = ref(false)
</script>

<template>
  <AppDialog v-model:open="open" :title="goal?.title ?? t('goals.goal')" large>
    <template #title><bdi class="tracking-normal normal-case">{{ goal?.title ?? t('goals.goal') }}</bdi></template>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'gone'" :title="t('goals.gone')" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="goal">
      <p class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-muted wrap-anywhere">
        <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold text-ink">{{ t(`goalState.${goal.state}`) }}</span>
        <bdi>{{ goal.employeeName }}</bdi>
        <span>{{ t('goals.dueOn', { day: showDate(goal.dueDate) }) }}</span>
        <span v-if="goal.completedOn">{{ t('goals.completedOn', { day: showDate(goal.completedOn) }) }}</span>
      </p>
      <div class="mb-4 flex flex-wrap gap-2 empty:hidden">
        <AppButton v-if="goal.rights.canEdit" @click="editing = true">{{ t('goals.changeShort') }}</AppButton>
        <AppButton v-if="goal.rights.canEdit" @click="closing = true">{{ t('goals.close') }}</AppButton>
        <AppButton v-if="goal.rights.canReopen" :aria-busy="reopening" @click="reopen">{{ t('goals.reopen') }}</AppButton>
        <AppButton v-if="goal.rights.canDelete" variant="danger" @click="removing = true">{{ t('goals.deleteShort') }}</AppButton>
      </div>
      <div role="alert"><p v-if="failed" class="mb-3 font-bold text-accent">{{ failed }}</p></div>
      <p v-if="goal.description" class="mb-4 max-w-prose whitespace-pre-line wrap-anywhere"><bdi>{{ goal.description }}</bdi></p>
      <p v-if="goal.alignedWith" class="mb-4 wrap-anywhere">{{ t('goals.helps') }}: <bdi class="font-bold">{{ goal.alignedWith.name }}</bdi></p>

      <section class="mb-6 max-w-3xl">
        <div class="mb-2 flex flex-wrap items-center gap-4">
          <h3 class="grow text-lg font-bold">{{ t('goals.progress') }}</h3>
          <AppButton v-if="goal.rights.canSetProgress && !goal.milestones" @click="setting = true">{{ t('goals.setProgress') }}</AppButton>
        </div>
        <ProgressBar :percent="goal.percentComplete" />
        <div v-if="goal.milestones" role="group" :aria-label="t('goals.milestones')" class="mt-2">
          <CheckBox v-for="step in goal.steps" :key="`${step.id}-${step.done}-${ticking}`" :data-milestone="step.id" :model-value="step.done" :label="step.title" :disabled="!goal.rights.canSetProgress || !!ticking" @update:model-value="tick(step, $event)"><bdi>{{ step.title }}</bdi></CheckBox>
        </div>
      </section>

      <section class="mb-6 max-w-3xl">
        <div class="mb-2 flex flex-wrap items-center gap-4">
          <h3 class="grow text-lg font-bold">{{ t('goals.sharedWith') }}</h3>
          <AppButton v-if="goal.rights.canShare" @click="sharing = true">{{ t('goals.shareShort') }}</AppButton>
        </div>
        <ul v-if="goal.sharedWith.length" class="flex flex-wrap gap-2" :aria-label="t('goals.sharedWith')">
          <li v-for="one in goal.sharedWith" :key="one.id" class="rounded bg-tag px-3 py-1 wrap-anywhere"><bdi>{{ one.name }}</bdi></li>
        </ul>
        <p v-else class="text-muted">{{ t('goals.sharedNobody') }}</p>
      </section>

      <CommentList :key="`${goal.id}-${comments}`" :goal="goal" @changed="emit('changed')" />

      <GoalForm v-if="goal.rights.canEdit" v-model:open="editing" :employee="goal.employeeId" :goal="goal" :align="goal.rights.canAlign" @saved="changed" />
      <CloseDialog v-model:open="closing" :goal="goal" @saved="changed" />
      <ProgressDialog v-model:open="setting" :goal="goal" @saved="changed" />
      <ShareDialog v-model:open="sharing" :goal="goal" @saved="changed" />
      <RemoveDialog v-model:open="removing" :title="t('goals.delete')" :text="t('goals.deleteText')" :action="t('goals.deleteShort')"
        :remove="() => api.DELETE('/api/v1/performance/employees/{employeeId}/goals/{goalId}', { params })" @removed="removed" />
    </template>
  </AppDialog>
</template>
