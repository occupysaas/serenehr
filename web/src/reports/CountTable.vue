<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'

// Numbers of people with a bar each. With `choose` the names are buttons.
const props = defineProps<{ title: string; rows: { key: string; label: string; count: number }[]; choose?: boolean }>()
defineEmits<{ choose: [key: string] }>()
const { t, locale } = useI18n()
const size = 100
const page = ref(0)
watch(() => props.rows, () => (page.value = 0))
const shown = computed(() => props.rows.slice(page.value * size, (page.value + 1) * size))
const most = computed(() => Math.max(1, ...props.rows.map((r) => r.count)))
const show = (n: number) => new Intl.NumberFormat(locale.value).format(n)
</script>

<template>
  <div>
    <table class="w-full border-collapse">
      <caption class="mb-2 text-start text-lg font-bold">{{ title }}</caption>
      <thead class="sr-only"><tr><th scope="col">{{ title }}</th><th scope="col">{{ t('people.title') }}</th></tr></thead>
      <tbody class="divide-y divide-hair border-y border-hair">
        <tr v-for="r in shown" :key="r.key">
          <th scope="row" class="w-2/5 py-1 pe-4 text-start font-normal wrap-anywhere">
            <button v-if="choose" type="button" class="min-h-11 cursor-pointer text-start text-accent underline" @click="$emit('choose', r.key)">{{ r.label }}</button>
            <bdi v-else class="inline-block py-2">{{ r.label }}</bdi>
          </th>
          <td class="py-1">
            <span class="flex items-center gap-3">
              <span class="w-12 shrink-0 text-end font-bold tabular-nums">{{ show(r.count) }}</span>
              <span aria-hidden="true" class="min-w-0 grow"><span class="block h-4 bg-selected-rule" :style="{ width: `${(r.count / most) * 100}%` }" /></span>
            </span>
          </td>
        </tr>
      </tbody>
    </table>
    <nav v-if="rows.length > size" :aria-label="t('pager.label')" class="mt-4 flex gap-2">
      <AppButton :disabled="!page" @click="page--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="(page + 1) * size >= rows.length" @click="page++">{{ t('pager.next') }}</AppButton>
    </nav>
  </div>
</template>
