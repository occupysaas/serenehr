<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import RemoveDialog from '../people/RemoveDialog.vue'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import ChoiceMenu from '../ui/ChoiceMenu.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import ChooseWriterDialog from './ChooseWriterDialog.vue'
import MoreTimeDialog from './MoreTimeDialog.vue'
import PlacesForm from './PlacesForm.vue'
import { asks, choicesFor, menuFor, reasonOf, sentencesFor, standing, withoutText, writerOf, type Do, type Member, type Round } from './reviews'

// Who is in a round, who writes about them, and what somebody has to decide.
const props = defineProps<{ round: Round }>()
const emit = defineEmits<{ changed: []; load: [] }>()
const { t } = useI18n()
const search = ref('')
const show = ref<string>('all')
const page = ref(1)
const data = ref<Schemas['ReviewPeoplePage']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
let latest = 0
async function load(quiet = false) {
  const mine = ++latest
  if (!quiet) state.value = 'loading'
  const query = { page: page.value, show: show.value as 'all' | 'decisions' | 'unfinished', ...(search.value.trim() && { search: search.value.trim() }) }
  const reply = await api.GET('/api/serenehr/1/review-rounds/{id}/people', { params: { path: { id: props.round.id }, query } }).catch(() => undefined)
  if (mine !== latest) return
  if (reply?.data && !reply.data.people.length && page.value > 1) return void page.value--
  data.value = reply?.data
  state.value = reply?.data ? 'done' : 'failed'
}
watch([show, search], () => (page.value = 1))
watch(search, (_, __, cleanup) => {
  const timer = setTimeout(() => load(true), 300)
  cleanup(() => clearTimeout(timer))
})
watch([show, page], () => load())
watch(() => [props.round.id, props.round.version], () => load(data.value !== undefined), { immediate: true })

const form = computed(() => asks(props.round))
const session = useSessionStore()
const own = (m: Member) => m.id === session.access?.employeeId && !session.user?.administrator
const formOf = (m: Member) => ({ ...form.value, own: own(m) })
const ended = computed(() => props.round.state === 'ended')
const line = (m: Member) => {
  const parts = m.duties.flatMap((d) => {
    const name = d.writer?.name ?? t('reviews.somebodyDeleted')
    if (d.kind === 'note') return []
    return [d.kind === 'self' ? t('reviewKind.self') + (d.state === 'open' ? '' : ` (${t(`reviewState.${d.state}`)})`) : `${t('reviewKind.manager')}: ${name}` + (d.state === 'open' ? '' : ` (${t(`reviewState.${d.state}`)})`)]
  })
  if (m.in && !m.stopped && !m.managerReview && form.value.manager) parts.push(t('reviews.noManagerReview'))
  if (m.in && !m.stopped && !m.selfReview && form.value.self) parts.push(t('reviews.noSelfReview'))
  const notes = m.duties.filter((d) => d.kind === 'note').map((d) => (d.writer?.name ?? t('reviews.somebodyDeleted')) + (d.state === 'open' ? '' : ` (${t(`reviewState.${d.state}`)})`))
  if (notes.length) parts.push(`${t('reviews.notes')}: ${notes.join(', ')}`)
  return parts
}

// What is done about one person. A begun review that changes hands asks first.
const about = ref<Member>()
const problem = ref('')
const busy = ref('')
const list = useTemplateRef<HTMLElement>('list')
const send = (m: Pick<Member, 'id' | 'seen'>, what: Do, more: { writer?: string; selfDue?: string; managerDue?: string } = {}) =>
  api.POST('/api/serenehr/1/review-rounds/{id}/people/{employee}', { params: { path: { id: props.round.id, employee: m.id } }, body: { do: what, seen: m.seen, ...more } })
    .then((reply) => {
      const reason = reasonOf(reply.error)
      refusal.value = reply.response.ok ? '' : reply.response.status === 403 ? t('reviewRefused.own') : ['changed', 'done', 'tooMany', 'notHere', 'ended', 'opened'].includes(reason) ? t(`reviewRefused.${reason === 'changed' ? 'person' : reason}`) : t('wrong.other')
      return reply
    })
const refusal = ref('')
/** Adds somebody whom the search found. They can be on another page of the list, so what the
 * server answers about them is taken as seen. */
async function add(id: string) {
  const reply = await send({ id, seen: '' }, 'add')
  const now = (reply.error as { person?: Member } | undefined)?.person
  if (now && !now.in) return send(now, 'add')
  if (now) refusal.value = t('reviewRefused.in')
  return reply
}
async function settled(id?: string) {
  await load(true)
  emit('changed')
  await nextTick()
  // The button that was used is gone.
  if (document.activeElement === document.body) (list.value?.querySelector<HTMLElement>(`[data-person="${id}"]`) ?? list.value)?.focus()
}
async function run(m: Member, what: Do) {
  if (busy.value) return
  busy.value = `${m.id} ${what}`
  problem.value = ''
  const reply = await send(m, what).catch(() => undefined)
  problem.value = reply ? refusal.value : t('error.connection')
  await settled(m.id)
  busy.value = ''
}
const giving = ref(false)
const what = ref<Do>('give')
const choosing = ref(false)
const adding = ref(false)
const placing = ref(false)
const delaying = ref(false)
const begun = (m: Member) => m.goneBegun || writerOf(m)?.state === 'begun'
function decide(m: Member, one: Do) {
  problem.value = ''
  about.value = m
  what.value = one
  if (one === 'choose') choosing.value = true
  else if (one === 'moreTime') delaying.value = true
  else if (withoutText(m, one).length) giving.value = true
  else if (begun(m) && ['give', 'follow', 'selfOnly'].includes(one)) giving.value = true
  else void run(m, one)
}
const more = (m: Member) => menuFor(m, formOf(m)).map((value) => ({ value, label: nameOf(m, value) }))
// Once a round runs, one text less means that nobody waits for it.
const nameOf = (m: Member, one: Do) => t(withoutText(m, one).length ? `reviewWithout.${one}` : `reviewDo.${one}`, { name: m.manager?.name ?? '' })
const stands = (m: Member) => standing(m, props.round).map((s) => `${t(`reviewKind.${s.kind}`)}: ${[s.late && t('reviews.isLate'), s.due && t('reviews.isDue', { day: showDate(s.due) }), s.away && t('reviews.awayUntil', { day: showDate(s.away) })].filter(Boolean).join(', ')}`)
const asking = computed(() => {
  const m = about.value
  if (!m) return { title: '', text: '', action: '' }
  const without = withoutText(m, what.value)
  return without.length
    ? { title: t('reviewWithout.title'), text: without.map((key) => t(key, { name: m.name })).join(' '), action: nameOf(m, what.value) }
    : { title: t(what.value === 'selfOnly' ? 'reviews.stopTitle' : 'reviews.giveTitle'), text: kept(m), action: nameOf(m, what.value) }
})
const kept = (m?: Member) => t('reviews.giveText', { name: (m && (writerOf(m)?.writer ?? m.gone)?.name) || t('reviews.somebodyDeleted') })
</script>

<template>
  <div class="mb-4 flex flex-wrap items-center gap-3">
    <p v-if="data" class="font-bold">{{ t('reviews.people', { n: data.count }, data.count) }}</p>
    <p v-if="data?.unfinished">{{ t('reviews.unfinished', { n: data.unfinished }) }}</p>
    <p v-if="data?.decisions" class="font-bold text-accent">{{ t('reviews.decisions', { n: data.decisions }) }}</p>
  </div>
  <div v-if="!ended" class="mb-4 flex flex-wrap gap-2">
    <AppButton v-if="round.state === 'draft'" @click="placing = true">{{ t('reviews.choosePeople') }}</AppButton>
    <AppButton @click="adding = true">{{ t('reviews.addPerson') }}</AppButton>
  </div>
  <FormRow>
    <FormField :label="t('reviews.search')"><TextInput v-model="search" type="search" dir="auto" autocomplete="off" /></FormField>
    <FormField :label="t('reviews.show')"><SelectInput v-model="show" :options="[{ value: 'all', label: t('reviews.showAll') }, { value: 'decisions', label: t('reviews.showDecisions') }, ...(round.state === 'running' ? [{ value: 'unfinished', label: t('reviews.showUnfinished') }] : [])]" /></FormField>
  </FormRow>
  <div role="alert"><p v-if="problem" class="mb-3 font-bold text-accent">{{ problem }}</p></div>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!data?.people.length" quiet :title="t(show === 'decisions' ? 'reviews.noDecisions' : show === 'unfinished' && !search.trim() ? 'reviews.allFinished' : 'reviews.nobody')" />
  <ul v-else ref="list" tabindex="-1" class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.peopleTab')">
    <li v-for="m in data.people" :key="m.id" class="flex items-start gap-2 py-3">
      <div class="min-w-0 grow wrap-anywhere">
        <p :data-person="m.id" tabindex="-1" class="font-bold"><bdi>{{ m.name }}</bdi></p>
        <p v-if="m.jobTitle" class="text-muted"><bdi>{{ m.jobTitle }}</bdi></p>
        <p v-if="!m.in && !m.asks.length" class="text-muted">{{ t('reviews.out') }}</p>
        <p v-if="m.stopped && !m.asks.length" class="text-muted">{{ t('reviews.stopped') }}</p>
        <p v-for="part in line(m)" :key="part" dir="auto">{{ part }}</p>
        <p v-for="part in stands(m)" :key="part" class="font-bold">{{ part }}</p>
        <p v-if="m.opened" class="font-bold">{{ t('reviews.opened') }}</p>
        <p v-for="o in m.omitted" :key="o.id" class="text-muted">{{ t(`reviewOmitted.${o.reason}`, { name: o.name }) }}</p>
        <p v-if="m.otherRounds.length" class="text-muted">{{ t('reviews.otherRounds', { names: m.otherRounds.join(', ') }) }}</p>
        <!-- Names of another direction stay apart. -->
        <i18n-t v-for="[key, values] in sentencesFor(m)" :key="key" :keypath="key" tag="p" scope="global" class="font-bold text-accent"><template v-for="(value, name) in values" :key="name" #[name]><bdi>{{ value }}</bdi></template></i18n-t>
        <p v-if="!ended && m.asks.length && own(m)">{{ t('reviewRefused.own') }}</p>
        <div v-if="!ended && m.asks.length" class="mt-2 flex flex-wrap gap-2">
          <AppButton v-for="c in choicesFor(m, formOf(m))" :key="c.do" :aria-busy="busy === `${m.id} ${c.do}`" @click="decide(m, c.do)">{{ withoutText(m, c.do).length ? nameOf(m, c.do) : t(...c.label) }}</AppButton>
        </div>
      </div>
      <ChoiceMenu v-if="!ended && more(m).length" icon="more" :label="t('reviews.more', { name: m.name })" :options="more(m)" @choose="(one) => decide(m, one)" />
    </li>
  </ul>
  <nav v-if="state === 'done' && data && (page > 1 || data.hasMore)" :aria-label="t('pager.label')" class="mt-6 flex gap-2">
    <AppButton :disabled="page === 1" @click="page--">{{ t('pager.previous') }}</AppButton>
    <AppButton :disabled="!data.hasMore" @click="page++">{{ t('pager.next') }}</AppButton>
  </nav>

  <PlacesForm v-if="round.state === 'draft'" v-model:open="placing" :round="round" @saved="emit('load')" @load="emit('load')" />
  <ChooseWriterDialog v-model:open="choosing" writer :title="t('reviewDo.choose')" :label="t('reviews.whoWrites')" :text="about && begun(about) ? kept(about) : undefined" :leave="about?.id" :refusal="refusal"
    :send="(id) => send(about!, 'choose', { writer: id })" @saved="settled(about?.id)" />
  <ChooseWriterDialog v-model:open="adding" :title="t('reviews.addPerson')" :label="t('reviews.person')" :refusal="refusal" :send="add" @saved="settled()" />
  <RemoveDialog v-if="about" v-model:open="giving" :title="asking.title" :text="asking.text" :action="asking.action" :conflict="refusal"
    :remove="() => send(about!, what)" @removed="settled(about?.id)" />
  <MoreTimeDialog v-if="about" v-model:open="delaying" :member="about" :refusal="refusal" :send="(days) => send(about!, 'moreTime', days)" @saved="settled(about?.id)" />
</template>
