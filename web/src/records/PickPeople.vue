<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import IconButton from '../ui/IconButton.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Choice } from '../ui/search'
import { anyone } from './people'

// Chooses any number of people, also those who left.
defineProps<{ label: string; hint?: string; error?: string }>()
const model = defineModel<{ id: string; name: string }[]>({ required: true })
const { t } = useI18n()
const adding = ref('')
function add(option: Choice) {
  if (option.value && !model.value.some((p) => p.id === option.value)) model.value = [...model.value, { id: option.value, name: option.label }]
  queueMicrotask(() => (adding.value = ''))
}
</script>

<template>
  <div>
    <FormField :label="label" :hint="hint" :error="error"><SearchInput v-model="adding" :search="anyone" people @choose="add" /></FormField>
    <ul v-if="model.length" class="mb-4 flex flex-wrap gap-2" :aria-label="label">
      <li v-for="p in model" :key="p.id" class="flex min-w-0 items-center rounded bg-tag ps-3">
        <span class="min-w-0 wrap-anywhere"><bdi>{{ p.name }}</bdi></span>
        <IconButton icon="close" :label="t('picker.remove', { name: p.name })" @click="model = model.filter((one) => one.id !== p.id)" />
      </li>
    </ul>
  </div>
</template>
