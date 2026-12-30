<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useSessionStore } from '../stores/session'
import EmptyState from '../ui/EmptyState.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import { useAddress } from './address'
import HeadcountReport from './HeadcountReport.vue'
import ListsReport from './ListsReport.vue'
import MovesReport from './MovesReport.vue'

const { t } = useI18n()
const session = useSessionStore()
const router = useRouter()
const { text } = useAddress()
// Another tab starts without the choices of this one.
const tab = computed({ get: () => text('tab') || 'headcount', set: (key) => void router.push({ query: key === 'headcount' ? {} : { tab: key } }) })
const { active } = useTabs(() => [{ key: 'headcount', label: t('reports.headcount') }, { key: 'moves', label: t('reports.moves') }, { key: 'lists', label: t('reports.lists') }], tab)
</script>

<template>
  <PageHeader :title="t('reports.title')" />
  <EmptyState v-if="!session.access?.reports" :title="t('reports.none')" />
  <template v-else>
    <TabList :label="t('reports.title')" class="mb-6" />
    <TabPanel tab="headcount"><HeadcountReport v-if="active === 'headcount'" /></TabPanel>
    <TabPanel tab="moves"><MovesReport v-if="active === 'moves'" /></TabPanel>
    <TabPanel tab="lists"><ListsReport v-if="active === 'lists'" /></TabPanel>
  </template>
</template>
