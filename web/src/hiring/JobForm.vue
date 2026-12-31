<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import IconButton from '../ui/IconButton.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice, Search } from '../ui/search'
import { experienceKey, places } from './jobs'
import TextBlocks from './TextBlocks.vue'

// Adds an opening, or changes `job`. `manage` is for whoever also says who is on the team.
const props = defineProps<{ job?: Schemas['JobDetails']; manage: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()
const id = useId()
const empty = { title: '', department: '', place: 'onSite' as string, location: '', employmentType: '', experience: '', compensation: '', internalCode: '', description: '', lead: '' }
const form = ref({ ...empty })
const team = ref<Schemas['JobPerson'][]>([])
const adding = ref('')
const before = ref({ ...empty, team: '' })
const options = ref<Schemas['JobOptions']>({ departments: [], locations: [] })
const missing = ref(false)
const tried = ref(false)
const refused = ref('')
const ids = (all: Schemas['JobPerson'][]) => all.map((p) => p.id).sort().join()
async function loadOptions() {
  missing.value = false
  const reply = await api.GET('/api/serenehr/1/jobs/options').catch(() => undefined)
  if (reply?.data) options.value = reply.data
  else missing.value = true
}
watch(open, (shown) => {
  if (!shown) return
  const job = props.job
  form.value = job
    ? { title: job.title, department: job.department ?? '', place: job.place, location: job.location ?? '', employmentType: job.employmentType, experience: job.experience, compensation: job.compensation, internalCode: job.internalCode, description: job.description, lead: job.lead?.id ?? '' }
    : { ...empty }
  team.value = [...(job?.team ?? [])]
  before.value = { ...form.value, team: ids(team.value) }
  adding.value = ''
  tried.value = showing.value = false
  refused.value = ''
  blocks.value = undefined
  void loadOptions()
})
const dirty = computed(() => {
  const { team: people, ...texts } = before.value
  return ids(team.value) !== people || JSON.stringify(form.value) !== JSON.stringify(texts)
})
// What the opening has now can stay, also after it left the list.
const choices = (all: string[], now: string) => (now && !all.includes(now) ? [now, ...all] : all).map((name) => ({ value: name, label: name }))

const find = (leave: () => string[]): Search => async (text, signal) => {
  const { data } = await api.GET('/api/serenehr/1/jobs/people', { params: { query: { ...(text && { search: text }) } }, signal })
  if (!data) throw new Error()
  return { options: data.people.filter((p) => !leave().includes(p.id)).map((p) => ({ value: p.id, label: p.name })), more: data.more }
}
const findLead = find(() => [])
const findTeam = find(() => [form.value.lead, ...team.value.map((p) => p.id)])
const leadNow = computed(() => (props.job?.lead ? [{ value: props.job.lead.id, label: props.job.lead.name }] : []))
function add(option: Choice) {
  if (option.value) team.value.push({ id: option.value, name: option.label })
  queueMicrotask(() => (adding.value = ''))
}

const showing = ref(false)
const blocks = ref<Schemas['JobBlock'][]>()
const previewFailed = ref(false)
watch([showing, () => form.value.description], ([shown], [was], cleanup) => {
  if (!shown) return
  const controller = new AbortController()
  const timer = setTimeout(async () => {
    const reply = await api.POST('/api/serenehr/1/jobs/preview', { body: { description: form.value.description }, signal: controller.signal }).catch(() => undefined)
    if (controller.signal.aborted) return
    previewFailed.value = !reply?.data
    if (reply?.data) blocks.value = reply.data.blocks
  }, was ? 300 : 0)
  cleanup(() => { clearTimeout(timer); controller.abort() })
})

const tooLong = (text: string, most: number) => ([...text.trim()].length > most ? t('goals.tooLong', { n: most }) : undefined)
const required = (text: string) => (text.trim() ? tooLong(text, 200) : t('wrong.required'))
const wrong = computed(() => ({
  title: required(form.value.title),
  employmentType: required(form.value.employmentType),
  location: form.value.place === 'remote' || form.value.location ? undefined : t('wrong.required'),
  lead: !props.manage || form.value.lead || props.job && !props.job.lead ? undefined : t('wrong.required'),
  compensation: tooLong(form.value.compensation, 200),
  internalCode: tooLong(form.value.internalCode, 200),
  description: props.job?.status === 'Open' && !form.value.description.trim() ? t('hiring.needsText') : tooLong(form.value.description, 65536),
}))
const made = ref('')
function save() {
  tried.value = true
  refused.value = ''
  if (Object.values(wrong.value).some(Boolean)) return
  const now = { ...form.value, place: form.value.place as Schemas['JobPlace'], location: form.value.place === 'remote' ? '' : form.value.location }
  const people = team.value.map((p) => p.id)
  if (!props.job)
    return api.POST('/api/serenehr/1/jobs', { body: { ...now, team: people } }).then((reply) => {
      made.value = reply.data?.id ?? ''
      return reply
    })
  // Only what changed: a lead may not send everything, and others may have changed the rest.
  const { team: was, ...old } = before.value
  const changed = Object.fromEntries(Object.entries(now).filter(([name, value]) => old[name as keyof typeof old] !== value))
  made.value = props.job.id
  return api.PATCH('/api/serenehr/1/jobs/{id}', { params: { path: { id: props.job.id } }, body: { ...changed, ...(ids(team.value) !== was && { team: people }), changedAt: props.job.changedAt } })
}
const refuse = (status: number) => !!(refused.value = status === 400 ? t('hiring.refused') : status === 409 ? t('hiring.meanwhile') : '')
</script>

<template>
  <FormDialog v-model:open="open" large :title="t(job ? 'hiring.change' : 'hiring.add')" :dirty="dirty" :save="save" :refused="refuse" @saved="emit('saved', made)">
    <FormField :label="t('hiring.jobTitle')" :error="tried ? wrong.title : undefined"><TextInput v-model="form.title" dir="auto" autocomplete="off" aria-required="true" /></FormField>
    <FormRow>
      <FormField :label="t('hiring.place')"><SelectInput v-model="form.place" :options="places.map((p) => ({ value: p, label: t(`jobPlace.${p}`) }))" /></FormField>
      <FormField v-if="form.place !== 'remote'" :label="t('field.location')" :error="tried ? wrong.location : undefined"><SelectInput v-model="form.location" aria-required="true" :options="[{ value: '', label: t('hiring.choose') }, ...choices(options.locations, before.location)]" /></FormField>
      <FormField :label="t('field.department')"><SelectInput v-model="form.department" :options="[{ value: '', label: t('hiring.none') }, ...choices(options.departments, before.department)]" /></FormField>
    </FormRow>
    <div v-if="missing" role="alert" class="mb-4 flex flex-wrap items-center gap-3">
      <p class="font-bold text-accent">{{ t('picker.failed') }}</p>
      <AppButton @click="loadOptions">{{ t('error.retry') }}</AppButton>
    </div>
    <FormRow>
      <FormField :label="t('hiring.employment')" :hint="t('hiring.employmentHint')" :error="tried ? wrong.employmentType : undefined"><TextInput v-model="form.employmentType" dir="auto" autocomplete="off" aria-required="true" /></FormField>
      <FormField :label="t('hiring.experience')"><SelectInput v-model="form.experience" :options="[{ value: '', label: t('hiring.none') }, ...Object.entries(experienceKey).map(([value, key]) => ({ value, label: t(`jobExperience.${key}`) }))]" /></FormField>
    </FormRow>
    <FormRow>
      <FormField :label="t('hiring.pay')" :hint="t('hiring.payHint')" :error="tried ? wrong.compensation : undefined"><TextInput v-model="form.compensation" dir="auto" autocomplete="off" /></FormField>
      <FormField :label="t('hiring.code')" :hint="t('hiring.codeHint')" :error="tried ? wrong.internalCode : undefined"><TextInput v-model="form.internalCode" dir="auto" autocomplete="off" /></FormField>
    </FormRow>
    <template v-if="manage">
      <FormRow>
        <FormField :label="t('hiring.lead')" :error="tried ? wrong.lead : undefined"><SearchInput v-model="form.lead" :options="leadNow" :search="findLead" people /></FormField>
        <FormField v-if="team.length < 50" :label="t('hiring.addPerson')"><SearchInput v-model="adding" :search="findTeam" people @choose="add" /></FormField>
      </FormRow>
      <ul v-if="team.length" class="mb-4 flex flex-wrap gap-2" :aria-label="t('hiring.team')">
        <li v-for="one in team" :key="one.id" class="flex min-w-0 items-center rounded bg-tag ps-3">
          <span class="min-w-0 wrap-anywhere"><bdi>{{ one.name }}</bdi></span>
          <IconButton icon="close" :label="t('picker.remove', { name: one.name })" @click="team = team.filter((p) => p.id !== one.id)" />
        </li>
      </ul>
    </template>
    <FormField :label="t('hiring.description')" :hint="t('hiring.descriptionHint')" :error="tried ? wrong.description : undefined"><TextArea v-model="form.description" /></FormField>
    <AppButton :aria-expanded="showing" :aria-controls="showing ? id : undefined" @click="showing = !showing">{{ t(showing ? 'hiring.hidePreview' : 'hiring.showPreview') }}</AppButton>
    <section v-if="showing" :id="id" :aria-label="t('hiring.preview')" class="mt-4 rounded border border-hair p-4">
      <h3 dir="auto" class="mb-2 text-xl font-bold tracking-normal normal-case wrap-anywhere">{{ form.title || t('hiring.jobTitle') }}</h3>
      <p class="mb-4 flex flex-wrap gap-x-3 text-muted wrap-anywhere">
        <span>{{ t(`jobPlace.${form.place}`) }}</span>
        <bdi v-if="form.place !== 'remote' && form.location">{{ form.location }}</bdi>
        <bdi v-if="form.department">{{ form.department }}</bdi>
        <bdi v-if="form.employmentType">{{ form.employmentType }}</bdi>
        <span v-if="form.experience">{{ t(`jobExperience.${experienceKey[form.experience]}`) }}</span>
        <bdi v-if="form.compensation">{{ form.compensation }}</bdi>
      </p>
      <p v-if="previewFailed" role="alert" class="font-bold text-accent">{{ t('error.connection') }}</p>
      <TextBlocks v-else-if="blocks" :blocks="blocks" />
    </section>
    <div role="alert"><p v-if="refused" class="mt-4 font-bold text-accent">{{ refused }}</p></div>
  </FormDialog>
</template>
