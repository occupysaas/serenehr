<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../../api/client'
import AppButton from '../../ui/AppButton.vue'
import PagedList from '../PagedList.vue'
import type { Item } from './copying'
import { showSize, sum } from './files'

// What will be copied. `line` names a file and its person.
const props = defineProps<{ files: Item[]; unable: string[]; changed: string[]; overview: Schemas['BambooHRFilesOverview']; hidden: number; asked: boolean }>()
const emit = defineEmits<{ back: []; copy: [] }>()
const { t } = useI18n()
const size = computed(() => showSize(sum(props.files)))
</script>

<template>
  <form novalidate @submit.prevent="files.length && emit('copy')">
    <p class="mb-2 max-w-prose text-lg font-bold">{{ files.length ? t('filesImport.will', { n: files.length, size }, files.length) : t('filesImport.nothing') }}</p>
    <p v-if="files.length" class="mb-4 max-w-prose">{{ t('filesImport.grows', { size }) }}</p>
    <ul class="mb-6 max-w-prose list-disc ps-6">
      <li v-if="overview.here">{{ t('filesImport.here', { n: overview.here }, overview.here) }}</li>
      <li v-if="overview.deleted">{{ t('filesImport.deleted', { n: overview.deleted }, overview.deleted) }}</li>
      <li v-if="hidden">{{ t('filesImport.hidden', { n: hidden }, hidden) }}</li>
    </ul>
    <PagedList :title="t('filesImport.unable')" :items="unable" />
    <PagedList :title="t('filesImport.changed')" :text="t('filesImport.changedText')" :items="changed" />
    <div class="flex flex-wrap gap-2">
      <AppButton v-if="asked" @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :disabled="!files.length">{{ t('filesImport.copy') }}</AppButton>
    </div>
  </form>
</template>
