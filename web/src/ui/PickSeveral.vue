<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from './FormField.vue'
import IconButton from './IconButton.vue'
import SearchInput from './SearchInput.vue'
import type { Choice } from './search'

// Chooses any number of options. Those chosen stand below, and can be taken out again.
const props = defineProps<{ label: string; options: readonly Choice[]; hint?: string; error?: string }>()
const model = defineModel<string[]>({ required: true })
const { t } = useI18n()
const adding = ref('')
const left = computed(() => props.options.filter((o) => !model.value.includes(o.value)))
const name = (value: string) => props.options.find((o) => o.value === value)?.label ?? `#${value}`
function add(option: Choice) {
  if (option.value) model.value = [...model.value, option.value]
  queueMicrotask(() => (adding.value = ''))
}
</script>

<template>
  <div>
    <FormField :label="label" :hint="hint" :error="error"><SearchInput v-model="adding" :options="left" @choose="add" /></FormField>
    <ul v-if="model.length" class="mb-4 flex flex-wrap gap-2" :aria-label="label">
      <li v-for="value in model" :key="value" class="flex min-w-0 items-center rounded bg-tag ps-3">
        <span class="min-w-0 wrap-anywhere"><bdi>{{ name(value) }}</bdi></span>
        <IconButton icon="close" :label="t('picker.remove', { name: name(value) })" @click="model = model.filter((v) => v !== value)" />
      </li>
    </ul>
  </div>
</template>
