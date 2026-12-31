<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import CommentDialog from './CommentDialog.vue'

// What people wrote about a goal, newest first.
const props = defineProps<{ goal: Schemas['GoalDetails'] }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const data = ref<Schemas['CommentPage']>()
const failed = ref(false)
const page = ref(1)
let latest = 0
async function load(to = page.value) {
  const mine = ++latest
  page.value = to
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/goals/{id}/comments', { params: { path: { id: props.goal.id }, query: { page: to } } }).catch(() => undefined)
  if (mine !== latest) return
  if (reply?.data && !reply.data.comments.length && to > 1) return void load(to - 1)
  data.value = reply?.data
  failed.value = !reply?.data
}
void load()
function done(to?: number) {
  void load(to)
  emit('changed')
}
const adding = ref(false)
const changing = ref(false)
const removing = ref(false)
const chosen = ref<Schemas['WrittenComment']>()
</script>

<template>
  <section class="max-w-3xl">
    <div class="mb-2 flex flex-wrap items-center gap-4">
      <h3 class="grow text-lg font-bold">{{ t('goals.comments') }}</h3>
      <AppButton v-if="goal.rights.canComment" @click="adding = true">{{ t('goals.addComment') }}</AppButton>
    </div>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!data" />
    <p v-else-if="!data.comments.length" class="text-muted">{{ t('goals.noComments') }}</p>
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('goals.comments')">
      <li v-for="one in data.comments" :key="one.id" class="flex flex-wrap items-start gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-64 wrap-anywhere">
          <p class="text-muted"><bdi class="font-bold text-ink">{{ one.author ?? t('goals.someone') }}</bdi> · {{ showTime(one.at) }}</p>
          <p class="whitespace-pre-line"><bdi>{{ one.text }}</bdi></p>
        </div>
        <div v-if="one.canEdit || one.canDelete" class="flex items-center gap-2">
          <AppButton v-if="one.canEdit" :aria-label="t('goals.changeCommentOf', { when: showTime(one.at) })" @click="((chosen = one), (changing = true))">{{ t('goals.changeShort') }}</AppButton>
          <AppButton v-if="one.canDelete" :aria-label="t('goals.deleteCommentOf', { when: showTime(one.at) })" @click="((chosen = one), (removing = true))">{{ t('goals.deleteShort') }}</AppButton>
        </div>
      </li>
    </ul>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-4 flex gap-2">
      <AppButton :disabled="page === 1" @click="load(page - 1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="load(page + 1)">{{ t('pager.next') }}</AppButton>
    </nav>
    <CommentDialog v-model:open="adding" :goal="goal" @saved="done(1)" />
    <template v-if="chosen">
      <CommentDialog v-model:open="changing" :goal="goal" :comment="chosen" @saved="done()" />
      <RemoveDialog v-model:open="removing" :title="t('goals.deleteComment')" :text="t('goals.deleteCommentText')" :action="t('goals.deleteShort')"
        :remove="() => api.DELETE('/api/v1/performance/employees/{employeeId}/goals/{goalId}/comments/{commentId}', { params: { path: { employeeId: goal.employeeId, goalId: goal.id, commentId: chosen!.id } } })" @removed="done()" />
    </template>
  </section>
</template>
