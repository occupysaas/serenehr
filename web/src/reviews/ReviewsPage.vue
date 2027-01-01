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
import RoundList from './RoundList.vue'
import WriteDialog from './WriteDialog.vue'

// What the person has to write, who writes about them, and the rounds that they run.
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
  ...(runs.value ? [{ key: 'rounds', label: t('reviews.rounds') }] : []),
], tab)
const showing = ref(false)
const chosen = ref<Schemas['ReviewToWrite']>()
function show(one: Schemas['ReviewToWrite']) {
  chosen.value = one
  showing.value = true
}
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
              <button type="button" class="min-h-8 cursor-pointer text-start font-bold underline underline-offset-4 hover:text-accent" @click="show(one)"><bdi>{{ one.about.name }}</bdi></button>
              <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`reviewKind.${one.kind}`) }}</span>
              <span v-if="one.state !== 'open'" class="text-sm font-bold">{{ t(`reviewState.${one.state}`) }}</span>
            </div>
            <p class="flex flex-wrap gap-x-3 text-muted"><bdi>{{ one.round.name }}</bdi><span>{{ t('reviews.due', { day: showDate(one.due) }) }}</span></p>
          </li>
        </ul>
      </TabPanel>
      <TabPanel v-if="mine.about.length" tab="about">
        <ul class="divide-y divide-hair border-y border-hair" :aria-label="t('reviews.aboutMe')">
          <li v-for="one in mine.about" :key="one.round.id" class="py-3 wrap-anywhere">
            <p class="font-bold"><bdi>{{ one.round.name }}</bdi></p>
            <p class="text-muted">{{ t('reviews.period', { from: showDate(one.round.starts), to: showDate(one.round.ends) }) }}</p>
            <p>{{ one.writer ? t('reviews.writesAboutYou', { name: one.writer.name }) : one.managerReview ? t('reviews.writerOpen') : t('reviews.noManagerReview') }}</p>
            <p v-if="one.notes.length">{{ t('reviews.notesAboutYou', { names: one.notes.join(', ') }) }}</p>
            <p class="flex flex-wrap gap-x-3 text-muted"><span>{{ t('reviews.selfDue') }}: {{ showDate(one.selfDue) }}</span><span v-if="one.managerReview">{{ t('reviews.managerDue') }}: {{ showDate(one.managerDue) }}</span></p>
          </li>
        </ul>
      </TabPanel>
      <TabPanel v-if="runs" tab="rounds"><RoundList v-if="active === 'rounds'" @changed="again" /></TabPanel>
    </template>
    <WriteDialog v-if="chosen" v-model:open="showing" :review="chosen" />
  </section>
</template>
