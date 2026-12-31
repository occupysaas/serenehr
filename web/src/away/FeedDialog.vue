<script setup lang="ts">
import { nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormActions from '../ui/FormActions.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// The person's address for a calendar app. The server tells it only once.
const open = defineModel<boolean>('open', { required: true })
const { t, locale } = useI18n()
const feed = ref<Schemas['AwayFeed'] | null>()
const address = ref('')
const what = ref('own')
const failed = ref(false)
const busy = ref(false)
const copied = ref(false)
const content = useTemplateRef<HTMLElement>('content')
const focus = async () => {
  await nextTick()
  content.value?.querySelector<HTMLElement>('input, select')?.focus()
}
let latest = 0
async function load() {
  const mine = ++latest
  feed.value = undefined
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/away/feed').catch(() => undefined)
  if (mine !== latest) return
  feed.value = reply?.data?.feed
  failed.value = !reply?.data
  if (feed.value) what.value = feed.value.team ? 'team' : 'own'
}
watch(open, (shown) => {
  address.value = ''
  copied.value = false
  if (shown) void load()
}, { immediate: true })
/** Sends something, and says whether that worked. */
async function send(what: Promise<{ response: Response }>) {
  busy.value = true
  failed.value = false
  const reply = await what.catch(() => undefined)
  busy.value = false
  failed.value = !reply?.response.ok
  return !failed.value
}
async function make() {
  if (busy.value) return
  const sent = api.POST('/api/serenehr/1/away/feed', { body: { team: what.value === 'team', language: locale.value } })
  if (!(await send(sent))) return
  address.value = (await sent).data?.address ?? ''
  copied.value = false
  await focus()
}
async function end() {
  if (busy.value || !(await send(api.DELETE('/api/serenehr/1/away/feed')))) return
  feed.value = null
  await focus()
}
async function copy() {
  // Browsers only have the clipboard on https. Otherwise the text is selected, to copy by hand.
  content.value?.querySelector('input')?.select()
  copied.value = await (navigator.clipboard?.writeText(address.value) ?? Promise.reject()).then(() => true, () => false)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('away.feed')">
    <div ref="content">
      <p class="mb-4">{{ t('away.feedText') }}</p>
      <template v-if="address">
        <FormRow>
          <FormField :label="t('away.address')" :hint="t('away.addressHint')"><TextInput v-model="address" readonly dir="ltr" /></FormField>
          <FormActions><AppButton @click="copy">{{ t('away.copy') }}</AppButton></FormActions>
        </FormRow>
        <p role="status" class="font-bold">{{ copied ? t('away.copied') : '' }}</p>
      </template>
      <template v-else-if="feed !== undefined">
        <p v-if="feed" class="mb-4">
          {{ t('away.hasFeed', { when: showTime(feed.createdAt) }) }}
          {{ feed.lastUsedAt ? t('away.feedUsed', { when: showTime(feed.lastUsedAt) }) : t('away.feedUnused') }}
          {{ t('away.feedOnce') }}
        </p>
        <FormField :label="t('away.feedWhat')"><SelectInput v-model="what" :options="[{ value: 'own', label: t('away.feedOwn') }, { value: 'team', label: t('away.feedTeam') }]" /></FormField>
      </template>
      <LoadingSpinner v-else-if="!failed" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </div>
    <template v-if="!address" #footer>
      <AppButton v-if="feed" variant="danger" :aria-busy="busy" @click="end">{{ t('away.endFeed') }}</AppButton>
      <AppButton v-if="feed !== undefined" variant="primary" :aria-busy="busy" @click="make">{{ t(feed ? 'away.newFeed' : 'away.makeFeed') }}</AppButton>
      <AppButton v-else-if="failed" @click="load">{{ t('error.retry') }}</AppButton>
    </template>
  </AppDialog>
</template>
