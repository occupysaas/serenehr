<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import { fieldLabel, showValue, type ProfileField } from './fields'

// Fields that belong together, with one button to change them. `asked` has the values that wait
// for approval, by field.
defineProps<{ title: string; fields: ProfileField[]; asked: Record<string, string | null> }>()
defineEmits<{ edit: [] }>()
const { t } = useI18n()
</script>

<template>
  <section class="mb-6">
    <div class="mb-2 flex min-h-11 flex-wrap items-center gap-4">
      <h3 class="grow text-lg font-bold">{{ title }}</h3>
      <AppButton v-if="fields.some((f) => f.editable || f.asks)" :aria-label="t('people.editGroup', { group: title })" @click="$emit('edit')">{{ t('action.edit') }}</AppButton>
    </div>
    <dl class="grid gap-x-6 gap-y-3 sm:grid-cols-2 lg:grid-cols-3">
      <div v-for="f in fields" :key="f.name" class="min-w-0">
        <dt class="text-sm text-muted">{{ fieldLabel(t, f) }}</dt>
        <dd class="wrap-anywhere">
          <span v-if="!f.value" class="text-muted">{{ t('people.noValue') }}</span>
          <a v-else-if="f.type === 'url'" :href="f.value" target="_blank" rel="noopener noreferrer" class="text-accent underline"><bdi>{{ f.value }}</bdi></a>
          <a v-else-if="f.type === 'email'" :href="`mailto:${f.value}`" class="text-accent underline"><bdi>{{ f.value }}</bdi></a>
          <bdi v-else>{{ showValue(t, f.type, f.value) }}</bdi>
        </dd>
        <dd v-if="f.name in asked" class="text-sm wrap-anywhere"><bdi>{{ t('details.askedFor', { value: showValue(t, f.type, asked[f.name]!) }) }}</bdi></dd>
      </div>
    </dl>
  </section>
</template>
