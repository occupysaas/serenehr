<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../../ui/AppButton.vue'

// What came for each field, a hundred at a time.
const props = defineProps<{ label: string; rows: { label: string; came: number; missing: number | null }[] }>()
const { t } = useI18n()
const size = 100
const page = ref(0)
watch(() => props.rows, () => (page.value = 0))
const some = computed(() => props.rows.slice(page.value * size, (page.value + 1) * size))
</script>

<template>
  <div class="overflow-x-auto" role="region" :aria-label="label" tabindex="0">
    <table class="w-full max-w-3xl border-collapse">
      <thead><tr class="border-b border-rule align-bottom"><th scope="col" class="p-2 text-start">{{ t('bamboohr.field') }}</th><th scope="col" class="p-2 text-end">{{ t('bamboohr.came') }}</th><th scope="col" class="p-2 text-end">{{ t('bamboohr.missing') }}</th></tr></thead>
      <tbody>
        <tr v-for="(r, i) in some" :key="i" class="border-b border-hair align-top">
          <th scope="row" class="p-2 text-start font-normal wrap-anywhere"><bdi>{{ r.label }}</bdi></th>
          <td class="p-2 text-end">{{ r.came }}</td>
          <td class="p-2 text-end" :class="r.missing ? 'font-bold text-accent' : 'text-muted'">{{ r.missing ?? t('bamboohr.unknown') }}</td>
        </tr>
      </tbody>
    </table>
  </div>
  <nav v-if="rows.length > size" :aria-label="t('pager.label')" class="mt-4 flex gap-2">
    <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
    <AppButton :disabled="(page + 1) * size >= rows.length" @click="page++">{{ t('pager.next') }}</AppButton>
  </nav>
</template>
