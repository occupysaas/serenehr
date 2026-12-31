<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import { useCursorList } from '../ui/cursorList'
import ApprovalRules from './ApprovalRules.vue'
import StandInDialog from './StandInDialog.vue'
import WaitingDetails from './WaitingDetails.vue'
import WaitingRequests from './WaitingRequests.vue'

// What waits for the person. Then who decides on requests: the rules, for administrators, and
// who stands in for whom.
const { t } = useI18n()
const session = useSessionStore()
type StandIn = Schemas['StandIn']
const hidden = ref(false)
const list = useCursorList<StandIn>(async (cursor) => {
  const reply = await api.GET('/api/serenehr/1/stand-ins', { params: { query: { cursor } } })
  hidden.value = reply.response.status === 403
  return reply.data
})
void list.restart()
// The number in the menu can be old by now.
void session.countWaiting()
void session.countUnread()
const own = session.access?.employeeId ?? ''
const mayRemove = (s: StandIn) => session.user?.administrator || s.employee.id === own
const when = (s: StandIn) => (s.starts === s.ends ? showDate(s.starts) : t('holidays.range', { from: showDate(s.starts), to: showDate(s.ends) }))
const adding = ref(false)
const removing = ref(false)
const chosen = ref<StandIn>()
function remove(one: StandIn) {
  chosen.value = one
  removing.value = true
}
</script>

<template>
  <PageHeader :title="t('approvals.title')" />
  <div class="max-w-3xl">
    <WaitingRequests class="mb-10" />
    <WaitingDetails class="mb-10" />
    <ApprovalRules v-if="session.user?.administrator" class="mb-10" />
    <section v-if="!hidden">
      <div class="mb-2 flex flex-wrap items-center gap-4">
        <h2 class="grow text-lg">{{ t('standIns.title') }}</h2>
        <AppButton variant="primary" @click="adding = true">{{ t('standIns.add') }}</AppButton>
      </div>
      <p class="mb-4 max-w-prose text-muted">{{ t('standIns.text') }}</p>
      <LoadingSpinner v-if="list.state === 'loading'" />
      <EmptyState v-else-if="list.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
      <EmptyState v-else-if="!list.items.length" quiet :title="t('standIns.none')" />
      <template v-else>
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('standIns.title')">
          <li v-for="s in list.items" :key="s.id" class="flex min-h-14 items-center gap-2 py-2">
            <div class="min-w-0 grow wrap-anywhere">
              <p class="font-bold">{{ t('standIns.for', { standIn: s.standIn.name, name: s.employee.name }) }}</p>
              <p class="text-muted">{{ when(s) }}</p>
            </div>
            <IconButton v-if="mayRemove(s)" icon="trash" :label="t('standIns.remove', { standIn: s.standIn.name, name: s.employee.name })" @click="remove(s)" />
          </li>
        </ul>
        <ListPager :list="list" />
      </template>
    </section>
    <StandInDialog v-model:open="adding" :own="own" :anyone="!!session.user?.administrator" @saved="list.restart()" />
    <RemoveDialog v-if="chosen" v-model:open="removing" :title="t('standIns.remove', { standIn: chosen.standIn.name, name: chosen.employee.name })" :text="t('standIns.removeText')"
      :remove="() => api.DELETE('/api/serenehr/1/stand-ins/{id}', { params: { path: { id: String(chosen!.id) } } })" @removed="list.restart()" />
  </div>
</template>
