<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

// The copy to give to somebody, with what isn't in it.
const props = defineProps<{ person: { id: string; name: string } }>()
const open = defineModel<boolean>('open', { required: true })
const { t, locale } = useI18n()
const left = ref<Schemas['RecordsLeftOut']['leftOut']>()
const failed = ref(false)
async function load() {
  failed.value = false
  left.value = undefined
  const reply = await api.GET('/api/serenehr/1/records/people/{id}/copy/left-out', { params: { path: { id: props.person.id } } }).catch(() => undefined)
  left.value = reply?.data?.leftOut
  failed.value = !reply?.data
}
watch(open, (shown) => shown && void load(), { immediate: true })
const counted = computed(() => left.value?.filter((l) => l.count !== null) ?? [])
const always = computed(() => left.value?.filter((l) => l.count === null) ?? [])
const address = computed(() => `/api/serenehr/1/records/people/${props.person.id}/copy?language=${locale.value}`)
</script>

<template>
  <AppDialog v-model:open="open" :title="t('recordsCopy.title', { name: person.name })">
    <p class="mb-4">{{ t('recordsCopy.text') }}</p>
    <LoadingSpinner v-if="!left && !failed" />
    <EmptyState v-else-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <template v-else>
      <template v-if="counted.length">
        <h3 class="font-bold">{{ t('recordsCopy.leftOut') }}</h3>
        <ul class="mb-2 list-disc ps-6"><li v-for="l in counted" :key="l.reason">{{ t(`recordsLeftOut.${l.reason}`) }}<template v-if="l.reason !== 'holds'"> ({{ l.count }})</template></li></ul>
        <p class="mb-4">{{ t('recordsCopy.decide') }}</p>
      </template>
      <h3 class="font-bold">{{ t('recordsCopy.never') }}</h3>
      <ul class="list-disc ps-6"><li v-for="l in always" :key="l.reason">{{ t(`recordsLeftOut.${l.reason}`) }}</li></ul>
    </template>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.close') }}</AppButton>
      <AppButton :href="address" download>{{ t('recordsCopy.download') }}</AppButton>
    </template>
  </AppDialog>
</template>
