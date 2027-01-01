<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import RequestDialog from './RequestDialog.vue'
import { anyOf, showAmount, showRange } from './amounts'

// Someone's requests for time off, newest first. `mayAsk` shows the button for another one.
const props = defineProps<{ employee: string; types: { typeId: string; name: string }[]; mayAsk: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
type Request = Schemas['TimeOffAsked']
const data = ref<{ requests: Request[]; hasMore: boolean }>()
const failed = ref(false)
const page = ref(1)
let latest = 0
async function load(to = page.value) {
  const mine = ++latest
  page.value = to
  data.value = undefined
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/employees/{id}/time-off/requests', { params: { path: { id: props.employee }, query: { page: to } } }).catch(() => undefined)
  if (mine !== latest) return
  data.value = reply?.data
  failed.value = !reply?.data
}
watch(() => props.employee, () => load(1), { immediate: true })
defineExpose({ reload: () => load(1) })
function done() {
  void load(1)
  emit('changed')
}
const asking = ref(false)
const changing = ref(false)
const cancelling = ref(false)
const chosen = ref<Request>()
const nameOf = (one: Request) => ({ type: one.typeName, when: showRange(t, one.start, one.end) })
</script>

<template>
  <section>
    <div class="mb-2 flex flex-wrap items-center gap-4">
      <h2 class="grow text-lg">{{ t('requests.title') }}</h2>
      <AppButton v-if="mayAsk && types.length" variant="primary" @click="asking = true">{{ t('requests.ask') }}</AppButton>
    </div>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!data" />
    <p v-else-if="!data.requests.length" class="text-muted">{{ t('requests.none') }}</p>
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('requests.title')">
      <li v-for="one in data.requests" :key="one.id" class="flex flex-wrap items-start gap-x-4 gap-y-2 py-3">
        <div class="min-w-0 grow basis-64 wrap-anywhere">
          <h3 class="flex flex-wrap items-center gap-x-3 font-bold"><bdi>{{ one.typeName }}</bdi><span class="rounded bg-tag px-2 py-0.5 text-sm">{{ t(`requestState.${one.state}`) }}</span></h3>
          <p>{{ showRange(t, one.start, one.end) }} · {{ showAmount(one.total, one.units) }}</p>
          <p v-if="one.waitingFor.length" class="text-muted">{{ t('requests.waitingFor', { names: anyOf(one.waitingFor) }) }}</p>
          <p v-if="one.imported" class="text-muted">{{ t('requests.imported') }}</p>
          <p v-if="one.note" class="whitespace-pre-line"><bdi>{{ one.note }}</bdi></p>
          <p v-if="one.answer" class="whitespace-pre-line">{{ t('requests.answer') }} <bdi>{{ one.answer }}</bdi></p>
        </div>
        <div v-if="one.canChange || one.canCancel" class="flex items-center gap-2">
          <AppButton v-if="one.canChange" :aria-label="t('requests.changeOf', nameOf(one))" @click="((chosen = one), (changing = true))">{{ t('requests.changeShort') }}</AppButton>
          <AppButton v-if="one.canCancel" :aria-label="t('requests.cancelOf', nameOf(one))" @click="((chosen = one), (cancelling = true))">{{ t('action.cancel') }}</AppButton>
        </div>
      </li>
    </ul>
    <nav v-if="data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
      <AppButton :disabled="page === 1" @click="load(page - 1)">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="!data.hasMore" @click="load(page + 1)">{{ t('pager.next') }}</AppButton>
    </nav>
    <RequestDialog v-model:open="asking" :employee="employee" :types="types" @saved="done" />
    <template v-if="chosen">
      <RequestDialog v-model:open="changing" :employee="employee" :types="types" :request="chosen" @saved="done" />
      <RemoveDialog v-model:open="cancelling" :title="t('requests.cancelOf', nameOf(chosen))" :text="t(chosen.state === 'approved' ? 'requests.cancelApproved' : 'requests.cancelWaiting')"
        :action="t('requests.cancel')" :keep="t('requests.keep')" :conflict="t('requests.over')"
        :remove="() => api.PUT('/api/v1/time_off/requests/{requestId}/status', { params: { path: { requestId: chosen!.id } }, body: { status: 'canceled' } })" @removed="done" />
    </template>
  </section>
</template>
