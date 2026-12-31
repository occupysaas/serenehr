<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useSessionStore } from '../stores/session'
import EmptyState from '../ui/EmptyState.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import GoalList from './GoalList.vue'

// The person's own goals, and those that others share with them.
const { t } = useI18n()
const session = useSessionStore()
const tab = ref('own')
const { active } = useTabs(() => [{ key: 'own', label: t('goals.own') }, { key: 'shared', label: t('goals.shared') }], tab)
</script>

<template>
  <PageHeader :title="t('goals.title')" />
  <EmptyState v-if="!session.access?.employeeId" :title="t('timeOff.noRecord')" :text="t('goals.noRecordText')" />
  <div v-else class="max-w-4xl">
    <TabList :label="t('goals.title')" class="mb-6" />
    <TabPanel tab="own"><GoalList v-if="active === 'own'" :employee="session.access.employeeId" /></TabPanel>
    <TabPanel tab="shared"><GoalList v-if="active === 'shared'" /></TabPanel>
  </div>
</template>
