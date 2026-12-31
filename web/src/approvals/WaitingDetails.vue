<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { fieldLabel, showValue } from '../people/fields'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import DecideDialog from './DecideDialog.vue'

// Changes that people asked for in their own records and that wait for the person. It takes no
// room if there are none, because few people approve them.
const { t } = useI18n()
const session = useSessionStore()
type Request = Schemas['ChangeRequest']
const data = ref<{ requests: Request[]; count: number; hasMore: boolean }>()
const failed = ref(false)
const page = ref(1)
let latest = 0
async function load(to = page.value) {
  const mine = ++latest
  page.value = to
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/change-requests/waiting', { params: { query: { page: to } } }).catch(() => undefined)
  if (mine !== latest) return
  // The last one of the last page was decided.
  if (reply?.data && !reply.data.requests.length && to > 1) return load(to - 1)
  data.value = reply?.data
  failed.value = !reply?.data
}
void load()
const chosen = ref<Request>()
const approve = ref(true)
const deciding = ref(false)
function decide(one: Request, yes: boolean) {
  chosen.value = one
  approve.value = yes
  deciding.value = true
}
const send = (note: string) => api.PUT('/api/serenehr/1/change-requests/{id}', { params: { path: { id: chosen.value!.id } }, body: { status: approve.value ? 'approved' : 'refused', note } })
function saved() {
  void load()
  void session.countWaiting()
  void session.countUnread()
}
</script>

<template>
  <section v-if="failed || data?.requests.length">
    <h2 class="mb-2 text-lg">{{ t('details.title') }}</h2>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <ul v-else-if="data" class="divide-y divide-hair border-y border-hair" :aria-label="t('details.title')">
      <li v-for="one in data.requests" :key="one.id" class="flex flex-wrap items-start gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-64 wrap-anywhere">
          <h3 class="font-bold"><bdi>{{ one.name }}</bdi></h3>
          <dl class="grid gap-x-6 gap-y-2 py-1 sm:grid-cols-2">
            <div v-for="f in one.fields" :key="f.name" class="min-w-0">
              <dt class="text-sm text-muted">{{ fieldLabel(t, f) }}</dt>
              <dd><bdi class="font-bold">{{ showValue(t, f.type, f.asked) }}</bdi></dd>
              <dd class="text-sm text-muted"><bdi>{{ t('details.now', { value: showValue(t, f.type, f.now) }) }}</bdi></dd>
            </div>
          </dl>
          <p v-if="one.note" class="whitespace-pre-line"><bdi>{{ one.note }}</bdi></p>
        </div>
        <div class="flex items-center gap-2">
          <AppButton variant="primary" :aria-label="t('details.approveOf', { name: one.name })" @click="decide(one, true)">{{ t('waiting.approve') }}</AppButton>
          <AppButton :aria-label="t('details.refuseOf', { name: one.name })" @click="decide(one, false)">{{ t('waiting.refuse') }}</AppButton>
        </div>
      </li>
    </ul>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="load(page - 1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="load(page + 1)">{{ t('pager.next') }}</AppButton>
    </nav>
    <DecideDialog v-if="chosen" v-model:open="deciding" :send="send" :approve="approve" :title="t(approve ? 'details.approveOf' : 'details.refuseOf', { name: chosen.name })" :impossible="t('details.notPossible')" @saved="saved" />
  </section>
</template>
