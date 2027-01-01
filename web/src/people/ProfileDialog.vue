<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import GoalList from '../goals/GoalList.vue'
import PersonReviews from '../reviews/PersonReviews.vue'
import TimeOffBalances from '../timeoff/TimeOffBalances.vue'
import EmployeeFiles from '../files/EmployeeFiles.vue'
import AskedChanges from './AskedChanges.vue'
import AccountDialog from './AccountDialog.vue'
import FieldsDialog from './FieldsDialog.vue'
import FieldGroup from './FieldGroup.vue'
import PersonPhoto from './PersonPhoto.vue'
import PhotoDialog from './PhotoDialog.vue'
import HistoryTables from './HistoryTables.vue'
import { fieldLabel, type ProfileField } from './fields'

// Everything about one employee that the person may see, over the list.
const props = defineProps<{ employee: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const profile = ref<Schemas['Profile']>()
const request = ref<Schemas['ChangeRequest'] | null>(null)
// What the last save did, if some of it needs approval.
const result = ref('')
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
async function load() {
  const id = props.employee
  const [reply, asked] = await Promise.all([
    api.GET('/api/serenehr/1/employees/{id}/profile', { params: { path: { id } } }).catch(() => undefined),
    api.GET('/api/serenehr/1/employees/{id}/details', { params: { path: { id } } }).catch(() => undefined),
  ])
  if (id !== props.employee) return
  profile.value = reply?.data
  request.value = asked?.data?.request ?? null
  state.value = reply?.data && asked?.data ? 'done' : reply && [403, 404].includes(reply.response.status) ? 'hidden' : 'failed'
}
watch(() => props.employee, () => {
  state.value = 'loading'
  profile.value = undefined
  request.value = null
  result.value = ''
  void load()
}, { immediate: true })

const value = (name: string) => profile.value?.fields.find((f) => f.name === name)?.value ?? ''
const title = computed(() => value('displayName') || t('people.employee'))
const work = computed(() => ['jobTitle', 'department', 'location'].map(value).filter(Boolean).join(' · '))
const groups = { personal: ['name', 'contact', 'address', 'personal', 'custom'], job: ['employment'] } as const
const inGroup = (group: string) => profile.value?.fields.filter((f) => f.group === group && f.name !== 'photoUrl') ?? []
const tab = ref('personal')
useTabs(() => [
  { key: 'personal', label: t('people.personal') },
  { key: 'job', label: t('people.job') },
  ...(profile.value?.canSeeTimeOff ? [{ key: 'timeOff', label: t('timeOff.title') }] : []),
  ...(profile.value?.canSeeGoals ? [{ key: 'goals', label: t('goals.title') }] : []),
  ...(profile.value?.canSeeReviews ? [{ key: 'reviews', label: t('reviews.title') }] : []),
  ...(profile.value?.canSeeFiles ? [{ key: 'files', label: t('files.title') }] : []),
], tab)

const asked = computed(() => (request.value?.state === 'pending' ? Object.fromEntries(request.value.fields.map((f) => [f.name, f.asked])) : {}))
// That something was approved shows in the values, so it is only news with an answer.
const told = computed(() => request.value && (request.value.state !== 'approved' || !!request.value.answer))

const editing = ref(false)
const group = ref('name')
const editable = ref<ProfileField[]>([])
function edit(name: string) {
  group.value = name
  editable.value = inGroup(name).filter((f) => f.editable || f.asks)
  editing.value = true
}
const linking = ref(false)
const photo = computed(() => profile.value?.fields.find((f) => f.name === 'photoUrl'))
const changingPhoto = ref(false)
function savedFields(_: string, done?: { changed: string[]; asked: string[] }) {
  const names = (all: string[]) => all.map((name) => fieldLabel(t, profile.value?.fields.find((f) => f.name === name) ?? { name })).join(', ')
  saved()
  result.value = [done?.changed.length && t('details.saved', { fields: names(done.changed) }), done?.asked.length && t('details.asks', { fields: names(done.asked) })].filter(Boolean).join(' ')
}
function saved() {
  result.value = ''
  void load()
  emit('changed')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" large>
    <template #title><bdi class="tracking-normal normal-case">{{ title }}</bdi></template>
    <div v-if="profile && (work || photo)" class="mb-3 flex flex-wrap items-center gap-4">
      <PersonPhoto v-if="photo" :name="title" :url="photo.value" large />
      <p v-if="work" class="text-muted wrap-anywhere"><bdi>{{ work }}</bdi></p>
      <AppButton v-if="photo?.editable" @click="changingPhoto = true">{{ t('photo.change') }}</AppButton>
    </div>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'hidden'" :title="t('people.hidden')" :text="t('people.hiddenText')" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else-if="profile">
      <p role="status" class="wrap-anywhere" :class="result && 'mb-3'">{{ result }}</p>
      <AskedChanges v-if="request && told" :request="request" @changed="saved" />
      <TabList :label="title" />
      <TabPanel v-for="(names, key) in groups" :key="key" :tab="key" class="pt-4">
        <template v-for="name in names" :key="name">
          <FieldGroup v-if="inGroup(name).length" :title="t(`group.${name}`)" :fields="inGroup(name)" :asked="asked" @edit="edit(name)" />
        </template>
        <HistoryTables v-if="key === 'job'" :employee="profile.id" @changed="saved" />
        <section v-if="key === 'job' && profile.canSetAccount" class="mb-6">
          <div class="mb-2 flex flex-wrap items-center gap-4">
            <h3 class="grow text-lg font-bold">{{ t('group.account') }}</h3>
            <AppButton @click="linking = true">{{ t('account.link') }}</AppButton>
          </div>
          <p class="wrap-anywhere"><bdi v-if="profile.account">{{ profile.account.email }}</bdi><span v-else class="text-muted">{{ t('account.none') }}</span></p>
        </section>
      </TabPanel>
      <TabPanel v-if="profile.canSeeTimeOff" tab="timeOff" class="pt-4"><TimeOffBalances :employee="profile.id" /></TabPanel>
      <TabPanel v-if="profile.canSeeGoals" tab="goals" class="pt-4"><GoalList :employee="profile.id" /></TabPanel>
      <TabPanel v-if="profile.canSeeReviews" tab="reviews" class="pt-4"><PersonReviews :employee="profile.id" /></TabPanel>
      <TabPanel v-if="profile.canSeeFiles" tab="files" class="pt-4"><EmployeeFiles :employee="profile.id" /></TabPanel>
      <FieldsDialog v-model:open="editing" :title="t(`group.${group}`)" :fields="editable" :employee="profile.id" :asked="asked" :note="request?.state === 'pending' ? request.note : ''" @saved="savedFields" />
      <PhotoDialog v-if="photo?.editable" v-model:open="changingPhoto" :employee="profile.id" :has="!!photo.value" @saved="saved" />
      <AccountDialog v-if="profile.canSetAccount" v-model:open="linking" :employee="profile.id" :email="profile.account?.email ?? ''" :suggested="value('workEmail')" @saved="saved" />
    </template>
  </AppDialog>
</template>
