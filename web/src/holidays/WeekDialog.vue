<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { focusError } from '../app/focus'
import WeekInput from '../people/WeekInput.vue'
import { validWeek } from '../people/week'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'

// Changes the company's hours, for everyone without their own.
const props = defineProps<{ hours: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const value = ref('')
const error = ref('')
const busy = ref(false)
const failed = ref(false)
watch(open, (shown) => {
  if (!shown) return
  value.value = props.hours
  error.value = ''
  failed.value = false
}, { immediate: true })
async function save() {
  if (busy.value) return
  error.value = validWeek(value.value) ? '' : t('wrong.week')
  if (error.value) return focusError(`#${form}`)
  busy.value = true
  failed.value = false
  const reply = await api.PUT('/api/serenehr/1/work-week', { body: { hours: value.value } }).catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = true)
  open.value = false
  emit('saved')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('week.company')" :dirty="value !== hours" wide>
    <form :id="form" novalidate @submit.prevent="save">
      <WeekInput v-model="value" :label="t('week.each')" :error="error" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
