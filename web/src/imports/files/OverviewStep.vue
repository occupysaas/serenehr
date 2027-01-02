<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../../api/client'
import AppButton from '../../ui/AppButton.vue'
import CheckBox from '../../ui/CheckBox.vue'
import PagedList from '../PagedList.vue'
import type { Item } from './copying'
import { showSize, sum } from './files'

// What will be copied. `where` says for each category which one of ours it is.
const props = defineProps<{ files: Item[]; unable: string[]; changed: string[]; where: string[]; overview: Schemas['BambooHRFilesOverview']; hidden: number; asked: boolean; busy: boolean }>()
const emit = defineEmits<{ back: []; copy: []; again: [] }>()
const { t } = useI18n()
const size = computed(() => showSize(sum(props.files)))
const undated = computed(() => props.files.filter((f) => !f.created).length)
const gaps = ref(false)
const tried = ref(false)
function copy() {
  if (props.busy || !props.files.length) return
  tried.value = true
  if (!props.hidden || gaps.value) emit('copy')
}
</script>

<template>
  <form novalidate @submit.prevent="copy">
    <p class="mb-2 max-w-prose text-lg font-bold">{{ files.length ? t('filesImport.will', { n: files.length, size }, files.length) : t('filesImport.nothing') }}</p>
    <p v-if="files.length" class="mb-4 max-w-prose">{{ t('filesImport.grows', { size }) }}</p>
    <ul class="mb-6 max-w-prose list-disc ps-6">
      <li v-if="overview.here">{{ t('filesImport.here', { n: overview.here }, overview.here) }}</li>
      <li v-if="overview.deleted">{{ t('filesImport.deleted', { n: overview.deleted }, overview.deleted) }}</li>
      <li v-if="overview.erased">{{ t('filesImport.erased', { n: overview.erased }, overview.erased) }}</li>
      <li v-if="undated">{{ t('filesImport.undated', { n: undated }, undated) }}</li>
      <li v-if="hidden">{{ t('filesImport.hidden', { n: hidden }, hidden) }}</li>
    </ul>
    <PagedList :title="t('bamboohr.match')" :items="where" />
    <PagedList :title="t('filesImport.unable')" :items="unable" />
    <PagedList :title="t('filesImport.changed')" :text="t('filesImport.changedText')" :items="changed" />
    <template v-if="hidden && files.length">
      <CheckBox v-model="gaps" :label="t('bamboohr.acceptGaps')" :hint="t('bamboohr.acceptGapsHint')" />
      <div role="alert"><p v-if="tried && !gaps" class="font-bold text-accent">{{ t('bamboohr.tickGaps') }}</p></div>
    </template>
    <div class="mt-4 flex flex-wrap gap-2">
      <AppButton v-if="asked" :disabled="busy" @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton v-if="files.length" type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'filesImport.copy') }}</AppButton>
      <template v-else>
        <AppButton @click="emit('again')">{{ t('bamboohr.again') }}</AppButton>
        <AppButton to="/people/import/bamboohr">{{ t('bamboohr.otherParts') }}</AppButton>
      </template>
    </div>
  </form>
</template>
