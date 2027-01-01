<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../../ui/AppButton.vue'
import LoadingSpinner from '../../ui/LoadingSpinner.vue'
import type { Progress } from '../patient'

// How far copying is. `problem` is why it stands still.
defineProps<{ progress: Progress; copying: boolean; problem: string }>()
const emit = defineEmits<{ stop: []; go: [] }>()
const { t } = useI18n()
</script>

<template>
  <div class="max-w-xl">
    <p class="mb-4">{{ t('filesImport.copyText') }}</p>
    <progress :value="progress.done" :max="Math.max(progress.of, 1)" :aria-label="t('filesImport.copying')" class="mb-2 h-3 w-full accent-accent" />
    <p class="mb-4 text-muted">{{ t('filesImport.left', { n: progress.of - progress.done }, progress.of - progress.done) }}</p>
    <LoadingSpinner v-if="copying" />
    <p role="status" class="mb-4"><template v-if="copying && progress.waiting"><span class="font-bold">{{ t('bamboohr.waits') }}</span> {{ t('bamboohr.goesOn', { n: progress.waiting }) }}</template></p>
    <div role="alert"><p v-if="!copying && problem" class="mb-4 font-bold text-accent">{{ problem }}</p></div>
    <AppButton v-if="copying" @click="emit('stop')">{{ t('bamboohr.stop') }}</AppButton>
    <AppButton v-else variant="primary" @click="emit('go')">{{ t('bamboohr.continue') }}</AppButton>
  </div>
</template>
