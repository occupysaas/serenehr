<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'

// How many people an import leaves out because of what was deleted here. It has no names.
defineProps<{ erased?: Schemas['ImportErased'] }>()
const { t } = useI18n()
</script>

<template>
  <ul v-if="erased?.people || erased?.parts" class="mb-4 max-w-prose list-disc ps-6">
    <li v-if="erased.people">{{ t('bamboohr.erasedPeople', { n: erased.people }, erased.people) }}</li>
    <li v-if="erased.parts">{{ t('bamboohr.erasedParts', { n: erased.parts }, erased.parts) }}</li>
  </ul>
</template>
