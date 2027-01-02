<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import { useCursorList } from '../ui/cursorList'

const { t } = useI18n()
const session = useSessionStore()
type Item = Schemas['Notification']

const kindKey: Record<Item['kind'], string> = {
  approvalWaiting: 'notifications.approvalWaiting',
  approvalReminder: 'notifications.approvalReminder',
  requestApproved: 'notifications.requestApproved',
  requestRefused: 'notifications.requestRefused',
  deadline: 'notifications.deadline',
  reviewToWrite: 'notifications.reviewToWrite',
  reviewDue: 'notifications.reviewDue',
  reviewOpen: 'notifications.reviewOpen',
  reviewsLate: 'notifications.reviewsLate',
  recordsDue: 'notifications.recordsDue',
  recordsRequestDue: 'notifications.recordsRequestDue',
}

const unread = ref(0)
const readLocally = ref<Set<string>>(new Set())
const isRead = (item: Item) => item.read || readLocally.value.has(item.id)
const list = useCursorList<Item>(async (cursor) => {
  const reply = await api.GET('/api/serenehr/1/notifications', { params: { query: { cursor } } })
  if (reply.data) {
    readLocally.value = new Set()
    unread.value = reply.data.unread
    session.unread = reply.data.unread
  }
  return reply.data
})
void list.restart()

const emailEnabled = ref(true)
const emailLoaded = ref(false)
const savingPref = ref(false)
const prefFailed = ref(false)

const remindersEnabled = ref(true)
const remindersLoaded = ref(false)
const savingSettings = ref(false)
const settingsFailed = ref(false)

async function loadPrefs() {
  const reply = await api.GET('/api/serenehr/1/notification-preferences').catch(() => undefined)
  if (reply?.data) {
    emailEnabled.value = reply.data.email
    emailLoaded.value = true
  }
  if (session.user?.administrator) {
    const sReply = await api.GET('/api/serenehr/1/notification-settings').catch(() => undefined)
    if (sReply?.data) {
      remindersEnabled.value = sReply.data.reminders
      remindersLoaded.value = true
    }
  }
}
void loadPrefs()

async function saveEmail(next: boolean) {
  savingPref.value = true
  prefFailed.value = false
  const prev = !next
  const reply = await api.PUT('/api/serenehr/1/notification-preferences', { body: { email: next } }).catch(() => undefined)
  if (reply?.data) {
    emailEnabled.value = reply.data.email
  } else {
    emailEnabled.value = prev
    prefFailed.value = true
  }
  savingPref.value = false
}

async function saveReminders(next: boolean) {
  savingSettings.value = true
  settingsFailed.value = false
  const prev = !next
  const reply = await api.PUT('/api/serenehr/1/notification-settings', { body: { reminders: next } }).catch(() => undefined)
  if (reply?.data) {
    remindersEnabled.value = reply.data.reminders
  } else {
    remindersEnabled.value = prev
    settingsFailed.value = true
  }
  savingSettings.value = false
}

async function markRead(item: Item) {
  if (isRead(item)) return
  const reply = await api.POST('/api/serenehr/1/notifications/{id}/read', { params: { path: { id: item.id } } }).catch(() => undefined)
  if (reply?.response.ok) {
    readLocally.value = new Set([...readLocally.value, item.id])
    unread.value = Math.max(0, unread.value - 1)
    session.unread = unread.value
  }
}

async function markAllRead() {
  const reply = await api.POST('/api/serenehr/1/notifications/read-all').catch(() => undefined)
  if (reply?.response.ok) {
    readLocally.value = new Set([...readLocally.value, ...list.items.map((item) => item.id)])
    unread.value = 0
    session.unread = 0
  }
}
</script>

<template>
  <PageHeader :title="t('notifications.title')">
    <AppButton v-if="unread > 0" @click="markAllRead">{{ t('notifications.markAllRead') }}</AppButton>
  </PageHeader>
  <div class="max-w-3xl">
    <section class="mb-10">
      <LoadingSpinner v-if="list.state === 'loading'" />
      <EmptyState v-else-if="list.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')">
        <AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton>
      </EmptyState>
      <EmptyState v-else-if="!list.items.length" quiet :title="t('notifications.none')" />
      <template v-else>
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('notifications.title')">
          <li
            v-for="item in list.items"
            :key="item.id"
            class="flex min-h-14 flex-wrap items-center gap-3 py-3"
          >
            <div class="min-w-0 grow wrap-anywhere">
              <p :class="isRead(item) ? 'text-muted' : 'font-bold'">{{ t(kindKey[item.kind]) }}</p>
              <p class="text-sm text-muted">{{ showTime(item.createdAt) }}</p>
            </div>
            <div class="flex items-center gap-2">
              <RouterLink
                v-if="item.link"
                :to="item.link"
                class="inline-flex min-h-11 items-center rounded px-3 font-bold text-accent underline hover:bg-tag"
                @click="markRead(item)"
              >{{ t('notifications.open') }}</RouterLink>
              <AppButton v-if="!isRead(item)" @click="markRead(item)">{{ t('notifications.markRead') }}</AppButton>
            </div>
          </li>
        </ul>
        <ListPager :list="list" />
      </template>
    </section>

    <section v-if="emailLoaded" class="border-t border-hair pt-6">
      <h2 class="mb-2 text-lg">{{ t('notifications.preferences') }}</h2>
      <div role="alert">
        <p v-if="prefFailed || settingsFailed" class="mb-2 font-bold text-accent">{{ t('error.text') }}</p>
      </div>
      <CheckBox
        :model-value="emailEnabled"
        :disabled="savingPref"
        :label="t('notifications.email')"
        :hint="t('notifications.emailHint')"
        @update:model-value="saveEmail"
      />
      <CheckBox
        v-if="session.user?.administrator && remindersLoaded"
        :model-value="remindersEnabled"
        :disabled="savingSettings"
        :label="t('notifications.reminders')"
        :hint="t('notifications.remindersHint')"
        @update:model-value="saveReminders"
      />
    </section>
  </div>
</template>
