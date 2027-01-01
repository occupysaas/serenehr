<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../../ui/AppButton.vue'
import CheckBox from '../../ui/CheckBox.vue'
import type { Parts } from '../bamboohr'
import type { Wanted } from './away'

// What to read. Notes can say why somebody was ill, so they only come if somebody wants them.
defineProps<{ can: Parts['can']; busy: boolean }>()
const wanted = defineModel<Wanted>({ required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()
const tried = ref(false)
const set = (part: Partial<Wanted>) => (wanted.value = { ...wanted.value, ...part })
const nothing = computed(() => !wanted.value.timeOff && !wanted.value.holidays)
function next() {
  tried.value = true
  if (!nothing.value) emit('next')
}
</script>

<template>
  <form novalidate class="max-w-prose" @submit.prevent="next">
    <CheckBox :model-value="wanted.timeOff" :disabled="!can.timeOff" :label="t('awayImport.timeOff')" :hint="t(can.timeOff ? 'awayImport.timeOffHint' : 'awayImport.noTimeOff')" @update:model-value="set({ timeOff: $event })" />
    <CheckBox :model-value="wanted.timeOff && wanted.notes" :disabled="!wanted.timeOff" :label="t('awayImport.notes')" :hint="t('awayImport.notesHint')" class="ms-8" @update:model-value="set({ notes: $event })" />
    <CheckBox :model-value="wanted.holidays" :disabled="!can.holidays" :label="t('awayImport.holidays')" :hint="can.holidays ? undefined : t('awayImport.noHolidays')" @update:model-value="set({ holidays: $event })" />
    <p class="my-4 text-muted">{{ t('awayImport.notRead') }}</p>
    <div role="alert"><p v-if="tried && nothing" class="mb-4 font-bold text-accent">{{ t('awayImport.nothing') }}</p></div>
    <div class="flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
    </div>
  </form>
</template>
