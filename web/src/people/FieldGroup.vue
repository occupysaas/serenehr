<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import { choiceName, showDate, type ProfileField } from './fields'

// Fields that belong together, with one button to change them.
defineProps<{ title: string; fields: ProfileField[] }>()
defineEmits<{ edit: [] }>()
const { t } = useI18n()
const show = (f: ProfileField) => (f.type === 'date' ? showDate(f.value!) : f.type === 'list' ? choiceName(t, f.value!) : f.value!)
</script>

<template>
  <section class="mb-6">
    <div class="mb-2 flex min-h-11 flex-wrap items-center gap-4">
      <h3 class="grow text-lg font-bold">{{ title }}</h3>
      <AppButton v-if="fields.some((f) => f.editable)" :aria-label="t('people.editGroup', { group: title })" @click="$emit('edit')">{{ t('action.edit') }}</AppButton>
    </div>
    <dl class="grid gap-x-6 gap-y-3 sm:grid-cols-2 lg:grid-cols-3">
      <div v-for="f in fields" :key="f.name" class="min-w-0">
        <dt class="text-sm text-muted">{{ t(`field.${f.name}`) }}</dt>
        <dd class="wrap-anywhere">
          <span v-if="!f.value" class="text-muted">{{ t('people.noValue') }}</span>
          <a v-else-if="f.type === 'url'" :href="f.value" target="_blank" rel="noopener noreferrer" class="text-accent underline"><bdi>{{ f.value }}</bdi></a>
          <a v-else-if="f.type === 'email'" :href="`mailto:${f.value}`" class="text-accent underline"><bdi>{{ f.value }}</bdi></a>
          <bdi v-else>{{ show(f) }}</bdi>
        </dd>
      </div>
    </dl>
  </section>
</template>
