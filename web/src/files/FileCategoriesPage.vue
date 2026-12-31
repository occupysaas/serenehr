<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import CategoryDialog from './CategoryDialog.vue'

// File categories for employee documents.
const { t } = useI18n()
const data = ref<Schemas['FileCategoryList']>()
const failed = ref(false)
async function load() {
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/file-categories').catch(() => undefined)
  if (reply?.data) data.value = reply.data
  else failed.value = true
}
void load()

const editing = ref(false)
const chosen = ref<Schemas['FileCategory']>()
function edit(one?: Schemas['FileCategory']) {
  chosen.value = one
  editing.value = true
}
</script>

<template>
  <PageHeader :title="t('files.categoriesTitle')">
    <AppButton v-if="data?.canManage" variant="primary" @click="edit()">{{ t('files.addCategory') }}</AppButton>
  </PageHeader>
  <p class="mb-6 max-w-prose text-muted">{{ t('files.categoriesText') }}</p>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!data" />
  <ul v-else class="max-w-3xl divide-y divide-hair border-y border-hair">
    <li v-for="c in data.categories" :key="c.id" class="flex flex-wrap items-center gap-3 py-2">
      <span class="min-w-0 grow font-bold wrap-anywhere"><bdi>{{ c.name }}</bdi></span>
      <span v-if="c.isMedical" class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t('files.medicalBadge') }}</span>
      <span v-if="c.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
      <AppButton v-if="data.canManage && (!c.isMedical || data.canMedical)" :aria-label="t('people.editGroup', { group: c.name })" @click="edit(c)">{{ t('action.edit') }}</AppButton>
    </li>
  </ul>
  <CategoryDialog v-if="data" v-model:open="editing" :category="chosen" :can-medical="data.canMedical" @saved="load" />
</template>
