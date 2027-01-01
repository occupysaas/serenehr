<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'

// A list of lines with a title, a hundred at a time. `plaintext` finds the direction of a line
// without the names in it that are kept apart.
const props = defineProps<{ title: string; text?: string; items: string[] }>()
const { t } = useI18n()
const id = useId()
const size = 100
const page = ref(0)
watch(() => props.items, () => (page.value = 0))
const some = computed(() => props.items.slice(page.value * size, (page.value + 1) * size))
</script>

<template>
  <section v-if="items.length" class="mb-6 max-w-prose">
    <h3 :id="id" class="text-lg">{{ title }}</h3>
    <p v-if="text" class="mb-1 text-muted">{{ text }}</p>
    <ul :aria-labelledby="id" class="list-disc ps-6 wrap-anywhere"><li v-for="(one, i) in some" :key="i"><bdi class="[unicode-bidi:plaintext]">{{ one }}</bdi></li></ul>
    <nav v-if="items.length > size" :aria-label="t('pager.label')" class="mt-2 flex gap-2">
      <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="(page + 1) * size >= items.length" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
  </section>
</template>
