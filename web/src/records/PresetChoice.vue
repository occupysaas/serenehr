<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'

// The first thing to decide. Before, nothing can be deleted.
const { t } = useI18n()
</script>

<template>
  <div class="max-w-4xl">
    <p class="mb-6 max-w-prose">{{ t('records.firstText') }}</p>
    <div class="grid gap-4 md:grid-cols-2">
      <section v-for="preset in ['us', 'other'] as const" :key="preset" class="flex flex-col items-start gap-3 rounded border border-rule p-6">
        <h2 class="text-lg">{{ t(`recordsPreset.${preset}`) }}</h2>
        <p class="grow">{{ t(`recordsPreset.${preset}Text`) }}</p>
        <AppButton :to="`/records/rules?preset=${preset}`" :aria-label="`${t('records.start')}: ${t(`recordsPreset.${preset}`)}`">{{ t('records.start') }}</AppButton>
      </section>
    </div>
    <p class="mt-6 max-w-prose text-muted">{{ t('records.noAdvice') }}</p>
  </div>
</template>
