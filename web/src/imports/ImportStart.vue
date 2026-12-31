<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import PageHeader from '../ui/PageHeader.vue'

// Where the people come from.
const { t } = useI18n()
const session = useSessionStore()
</script>

<template>
  <PageHeader :title="t('imports.title')" />
  <EmptyState v-if="!session.can('employees.add')" :title="t('imports.noAccess')" :text="t('imports.noAccessText')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <ul v-else class="grid max-w-4xl gap-4 sm:grid-cols-2">
    <li class="grid content-between justify-items-start gap-4 rounded border border-hair p-4">
      <p>{{ t('imports.fileText') }}</p>
      <AppButton to="/people/import/file">{{ t('imports.fromFile') }}</AppButton>
    </li>
    <li class="grid content-between justify-items-start gap-4 rounded border border-hair p-4">
      <p>{{ t('bamboohr.text') }}</p>
      <AppButton to="/people/import/bamboohr">{{ t('imports.fromBambooHR') }}</AppButton>
    </li>
  </ul>
</template>
