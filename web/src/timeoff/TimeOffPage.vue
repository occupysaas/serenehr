<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSessionStore } from '../stores/session'
import EmptyState from '../ui/EmptyState.vue'
import PageHeader from '../ui/PageHeader.vue'
import TimeOffBalances from './TimeOffBalances.vue'

// The person's own time off.
const { t } = useI18n()
const session = useSessionStore()
</script>

<template>
  <PageHeader :title="t('timeOff.title')" />
  <div v-if="session.access?.employeeId" class="max-w-3xl"><TimeOffBalances :employee="session.access.employeeId" /></div>
  <EmptyState v-else :title="t('timeOff.noRecord')" :text="t('timeOff.noRecordText')" />
</template>
