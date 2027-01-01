<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'

// Why a form about a round wasn't saved. Somebody else's change can be loaded, which replaces
// what was typed.
defineProps<{ reason: string }>()
defineEmits<{ load: [] }>()
const { t } = useI18n()
</script>

<template>
  <div role="alert">
    <div v-if="reason" class="mt-2 flex flex-wrap items-center gap-3">
      <p class="font-bold text-accent">{{ t(['started', 'ended'].includes(reason) ? `reviewRefused.${reason}` : reason === 'wrong' ? 'wrong.other' : 'reviews.meanwhile') }}</p>
      <AppButton v-if="reason !== 'wrong'" @click="$emit('load')">{{ t('reviews.showNow') }}</AppButton>
    </div>
  </div>
</template>
