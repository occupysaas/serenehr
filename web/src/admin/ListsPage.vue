<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import OptionDialog from './OptionDialog.vue'

// The choices that the company makes itself, such as job titles.
const { t, te } = useI18n()
const lists = ref<Schemas['ListFieldDetail'][]>()
const failed = ref(false)
async function load() {
  failed.value = false
  const reply = await api.GET('/api/v1/meta/lists').catch(() => undefined)
  if (reply?.data) lists.value = reply.data.filter((l) => l.manageable === 'yes')
  else failed.value = true
}
void load()
const tab = ref('')
const tabs = computed(() => (lists.value ?? []).map((l) => ({ key: l.alias!, label: te(`field.${l.alias}`, 'en') ? t(`field.${l.alias}`) : (l.name || l.alias!) })))
useTabs(() => tabs.value, tab)
type Option = Schemas['ListFieldOption']
const editing = ref(false)
const list = ref<Schemas['ListFieldDetail']>()
const option = ref<Option>()
function edit(of: Schemas['ListFieldDetail'], one?: Option) {
  list.value = of
  option.value = one
  editing.value = true
}
</script>

<template>
  <PageHeader :title="t('lists.title')" />
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!lists" />
  <template v-else>
    <TabList :label="t('lists.title')" />
    <TabPanel v-for="of in lists" :key="of.alias!" :tab="of.alias!" class="max-w-3xl pt-4">
      <div class="mb-4"><AppButton variant="primary" @click="edit(of)">{{ t('lists.add') }}</AppButton></div>
      <p v-if="!of.options?.length" class="text-muted">{{ t('lists.none') }}</p>
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="o in of.options" :key="o.id" class="flex items-center gap-4 py-1">
          <span class="min-w-0 grow wrap-anywhere"><bdi>{{ o.name }}</bdi></span>
          <span v-if="o.archived === 'yes'" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
          <AppButton :aria-label="t('people.editGroup', { group: o.name })" @click="edit(of, o)">{{ t('action.edit') }}</AppButton>
        </li>
      </ul>
    </TabPanel>
    <OptionDialog v-if="list" v-model:open="editing" :list="list" :option="option" @saved="load" />
  </template>
</template>
