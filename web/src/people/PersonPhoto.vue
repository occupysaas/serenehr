<script setup lang="ts">
import { computed } from 'vue'

// A photo, or the initials. The name always stands beside it, so it says nothing itself.
const props = defineProps<{ name: string; url?: string | null; large?: boolean }>()
const initials = computed(() => {
  const words = props.name.trim().split(/\s+/)
  return [words[0], words.length > 1 ? words.at(-1) : ''].map((w) => [...(w ?? '')][0] ?? '').join('')
})
const size = computed(() => (props.large ? 'size-20 text-2xl' : 'size-11'))
</script>

<template>
  <img v-if="url" :src="url" alt="" loading="lazy" :class="size" class="shrink-0 rounded-full bg-tag object-cover" />
  <span v-else :class="size" class="inline-flex shrink-0 items-center justify-center rounded-full bg-tag font-bold text-muted uppercase" aria-hidden="true">{{ initials }}</span>
</template>
