<script setup lang="ts">
import type { Schemas } from '../api/client'

// A description as the public page shows it. The server reads its paragraphs and lists.
defineProps<{ blocks: Schemas['JobBlock'][] }>()
</script>

<template>
  <div class="grid max-w-prose gap-3 wrap-anywhere">
    <template v-for="(block, i) in blocks" :key="i">
      <ul v-if="block.list" class="list-disc ps-6"><li v-for="(one, j) in block.list" :key="j" dir="auto">{{ one }}</li></ul>
      <p v-else dir="auto" class="whitespace-pre-line">{{ block.text }}</p>
    </template>
  </div>
</template>
