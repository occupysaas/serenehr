<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

// How far a goal is, as a bar with the number beside it.
const props = defineProps<{ percent: number }>()
const { locale } = useI18n()
const text = computed(() => new Intl.NumberFormat(locale.value, { style: 'percent' }).format(props.percent / 100))
</script>

<template>
  <div class="flex items-center gap-3">
    <div aria-hidden="true" class="h-3 min-w-0 grow overflow-hidden rounded border border-rule"><div class="h-full bg-selected-rule" :style="{ width: `${percent}%` }" /></div>
    <span class="min-w-12 text-end font-bold">{{ text }}</span>
  </div>
</template>
