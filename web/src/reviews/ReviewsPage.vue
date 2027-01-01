<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showDate } from '../people/fields'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import { aboutState, writePlace } from './reviews'
import RoundList from './RoundList.vue'

// What the person has to write, who writes about them, what is over, and the rounds that they run.
const { t } = useI18n()
const session = useSessionStore()
const mine = ref<Schemas['MyReviews']>()
const loading = ref(true)
async function load() {
  loading.value = true
  mine.value = (await api.GET('/api/serenehr/1/reviews').catch(() => undefined))?.data
  loading.value = false
}
/** After a round changed. The page stays where it is, and keeps what it has if this fails. */
async function again() {
  const reply = await api.GET('/api/serenehr/1/reviews').catch(() => undefined)
  tab.value = active.value
  if (reply?.data) mine.value = reply.data
}
void load()
const runs = computed(() => session.can('reviews.manage'))
const tab = ref(useRoute().query.round ? 'rounds' : '')
const { active, tabs } = useTabs(() => [
  ...(mine.value?.write.length ? [{ key: 'write', label: t('reviews.toWrite') }] : []),
  ...(mine.value?.about.length ? [{ key: 'about', label: t('reviews.aboutMe') }] : []),
  ...(mine.value?.earlier.length ? [{ key: 'earlier', label: t('reviews.earlier') }] : []),
  ...(runs.value ? [{ key: 'rounds', label: t('reviews.rounds') }] : []),
], tab)
</script>

<template>
  <PageHeader :title="t('reviews.title')" />
  <section class="max-w-4xl">
    <LoadingSpinner v-if="loading" />
    <EmptyState v-else-if="!mine" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!tabs.length" quiet :title="t('reviews.nothing')" />
    <template v-else>
      <TabList :label="t('reviews.title')" class="mb-6" />
      <TabPanel v-if="mine.write.length" tab="write">
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.toWrite')">
          <li v-for="one in mine.write" :key="`${one.round.id} ${one.kind} ${one.about.id}`" class="py-3 wrap-anywhere">
            <div class="flex flex-wrap items-center gap-x-3">
              <RouterLink :to="writePlace(one)" class="min-h-8 content-center font-bold underline underline-offset-4 hover:text-accent"><bdi>{{ one.about.name }}</bdi></RouterLink>
              <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`reviewKind.${one.kind}`) }}</span>
              <span v-if="one.state !== 'open'" class="text-sm font-bold">{{ t(one.state === 'done' && one.opened ? 'reviewAbout.open' : `reviewState.${one.state}`) }}</span>
            </div>
            <p class="flex flex-wrap gap-x-3 text-muted"><bdi>{{ one.round.name }}</bdi><span>{{ t('reviews.due', { day: showDate(one.due) }) }}</span><span v-if="one.state === 'done' && !one.opened && one.otherFinal === false">{{ t(`reviewFinal.${one.kind}Waits`) }}</span></p>
          </li>
        </ul>
      </TabPanel>
      <TabPanel v-if="mine.about.length" tab="about">
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.aboutMe')">
          <li v-for="one in mine.about" :key="one.round.id" class="py-3 wrap-anywhere">
            <div class="flex flex-wrap items-center gap-x-3">
              <RouterLink v-if="one.opened" :to="`/reviews/${one.round.id}/${session.access?.employeeId}`" class="min-h-8 content-center font-bold underline underline-offset-4 hover:text-accent"><bdi>{{ one.round.name }}</bdi></RouterLink>
              <bdi v-else class="font-bold">{{ one.round.name }}</bdi>
              <span v-if="aboutState(one)" class="text-sm font-bold">{{ t(aboutState(one)) }}</span>
            </div>
            <p class="text-muted">{{ t('reviews.period', { from: showDate(one.round.starts), to: showDate(one.round.ends) }) }}</p>
            <p>{{ one.writer ? t('reviews.writesAboutYou', { name: one.writer.name }) : one.managerReview ? t('reviews.writerOpen') : t('reviews.noManagerReview') }}</p>
            <p v-if="one.notes.length">{{ t('reviews.notesAboutYou', { names: one.notes.join(', ') }) }}</p>
            <p class="flex flex-wrap gap-x-3 text-muted"><span>{{ t('reviews.selfDue') }}: {{ showDate(one.selfDue) }}</span><span v-if="one.managerReview">{{ t('reviews.managerDue') }}: {{ showDate(one.managerDue) }}</span></p>
          </li>
        </ul>
      </TabPanel>
      <TabPanel v-if="mine.earlier.length" tab="earlier">
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.earlier')">
          <li v-for="one in mine.earlier" :key="`${one.round.id} ${one.kind} ${one.about.id}`" class="py-3 wrap-anywhere">
            <div class="flex flex-wrap items-center gap-x-3">
              <RouterLink :to="`/reviews/${one.round.id}/${one.about.id}${one.readable ? '' : `/${one.kind}`}`" class="min-h-8 content-center font-bold underline underline-offset-4 hover:text-accent"><bdi>{{ one.kind === 'self' ? one.round.name : one.about.name }}</bdi></RouterLink>
              <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`reviewKind.${one.kind}`) }}</span>
              <span v-if="!one.readable" class="text-sm font-bold">{{ t(`reviewState.${one.state}`) }}</span>
              <RouterLink v-if="one.readable && one.state === 'begun'" :to="`/reviews/${one.round.id}/${one.about.id}/${one.kind}`" class="min-h-8 content-center underline underline-offset-4 hover:text-accent">{{ t('reviews.begunDraft') }}</RouterLink>
            </div>
            <p class="flex flex-wrap gap-x-3 text-muted"><bdi v-if="one.kind !== 'self'">{{ one.round.name }}</bdi><span>{{ t('reviews.period', { from: showDate(one.round.starts), to: showDate(one.round.ends) }) }}</span></p>
          </li>
        </ul>
      </TabPanel>
      <TabPanel v-if="runs" tab="rounds"><RoundList v-if="active === 'rounds'" @changed="again" /></TabPanel>
    </template>
  </section>
</template>
