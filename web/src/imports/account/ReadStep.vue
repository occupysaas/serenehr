<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../../ui/AppButton.vue'
import LoadingSpinner from '../../ui/LoadingSpinner.vue'
import type { Progress } from './reading'

// How far reading is. `problem` is why it stands still.
defineProps<{ progress: Progress; reading: boolean; problem: string }>()
const emit = defineEmits<{ stop: []; go: []; back: [] }>()
const { t } = useI18n()
</script>

<template>
  <div class="max-w-xl">
    <p class="mb-4">{{ t('bamboohr.readText') }}</p>
    <progress :value="progress.done" :max="Math.max(progress.of, 1)" :aria-label="t('bamboohr.reading')" class="mb-2 h-3 w-full accent-accent" />
    <p class="mb-4 text-muted">{{ t('bamboohr.requests', { n: progress.done, of: progress.of }) }}</p>
    <LoadingSpinner v-if="reading" />
    <p role="status" class="mb-4"><template v-if="reading && progress.waiting"><span class="font-bold">{{ t('bamboohr.waits') }}</span> {{ t('bamboohr.goesOn', { n: progress.waiting }) }}</template></p>
    <div role="alert"><p v-if="!reading && problem" class="mb-4 font-bold text-accent">{{ problem }}</p></div>
    <div class="flex flex-wrap gap-2">
      <AppButton v-if="reading" @click="emit('stop')">{{ t('bamboohr.stop') }}</AppButton>
      <template v-else>
        <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
        <AppButton variant="primary" @click="emit('go')">{{ t('bamboohr.continue') }}</AppButton>
      </template>
    </div>
  </div>
</template>
