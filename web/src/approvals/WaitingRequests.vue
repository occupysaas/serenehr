<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useSessionStore } from '../stores/session'
import { showAmount, showDay, showRange } from '../timeoff/amounts'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import DecideDialog from './DecideDialog.vue'

// The requests that wait for the person, oldest first.
const { t, locale } = useI18n()
const session = useSessionStore()
type Request = Schemas['TimeOffAsked']
const data = ref<{ requests: Request[]; count: number; hasMore: boolean }>()
const failed = ref(false)
const page = ref(1)
let latest = 0
async function load(to = page.value) {
  const mine = ++latest
  page.value = to
  data.value = undefined
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/time-off/waiting', { params: { query: { page: to } } }).catch(() => undefined)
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
const send = (note: string) => api.PUT('/api/v1/time_off/requests/{requestId}/status', { params: { path: { requestId: chosen.value!.id } }, body: { status: approve.value ? 'approved' : 'denied', note: note || undefined } })
function saved() {
  void load()
  void session.countWaiting()
  void session.countUnread()
}
const nameOf = (one: Request) => ({ name: one.name, type: one.typeName, when: showRange(t, one.start, one.end) })
// Days that aren't taken in full, or not at all, are easy to miss in "from Monday to Friday".
const days = (one: Request) => one.days.map((day) => `${showDay(day.date)}: ${showAmount(day.amount, one.units)}`)
const alsoAway = ({ names, more }: NonNullable<Request['away']>) => {
  if (!names.length) return t('waiting.nobodyAway')
  const list = new Intl.ListFormat(locale.value, { type: more ? 'unit' : 'conjunction' }).format(names)
  return more ? t('waiting.alsoAwayMore', { names: list, n: more }, more) : t('waiting.alsoAway', { names: list })
}
</script>

<template>
  <section>
    <h2 class="mb-2 text-lg">{{ t('waiting.title') }}</h2>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!data" />
    <p v-else-if="!data.requests.length" class="text-muted">{{ t('waiting.none') }}</p>
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('waiting.title')">
      <li v-for="one in data.requests" :key="one.id" class="flex flex-wrap items-start gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-64 wrap-anywhere">
          <h3 class="font-bold"><bdi>{{ one.name }}</bdi></h3>
          <p><bdi>{{ one.typeName }}</bdi> · {{ showRange(t, one.start, one.end) }} · {{ showAmount(one.total, one.units) }}</p>
          <p v-if="one.before !== null && one.after !== null">{{ t('requests.balance', { before: showAmount(one.before, one.units), after: showAmount(one.after, one.units) }) }}</p>
          <p v-if="one.away">{{ alsoAway(one.away) }}</p>
          <p v-if="one.note" class="whitespace-pre-line"><bdi>{{ one.note }}</bdi></p>
          <details v-if="one.days.length > 1"><summary class="min-h-6 cursor-pointer text-muted">{{ t('waiting.eachDay') }}</summary><ul><li v-for="day in days(one)" :key="day">{{ day }}</li></ul></details>
        </div>
        <div class="flex items-center gap-2">
          <AppButton variant="primary" :aria-label="t('waiting.approveOf', nameOf(one))" @click="decide(one, true)">{{ t('waiting.approve') }}</AppButton>
          <AppButton :aria-label="t('waiting.refuseOf', nameOf(one))" @click="decide(one, false)">{{ t('waiting.refuse') }}</AppButton>
        </div>
      </li>
    </ul>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="load(page - 1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="load(page + 1)">{{ t('pager.next') }}</AppButton>
    </nav>
    <DecideDialog v-if="chosen" v-model:open="deciding" :send="send" :approve="approve" :impossible="t('waiting.notPossible')" :title="t(approve ? 'waiting.approveOf' : 'waiting.refuseOf', nameOf(chosen))" @saved="saved" />
  </section>
</template>
