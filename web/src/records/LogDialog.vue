<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { showDate } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'
import { reasonOf, refusedText } from './records'

// Deletes the entries of the log that are older than the rules keep them.
const props = defineProps<{ count: number; before: string; seen: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const form = useId()
const typed = ref('')
const busy = ref(false)
const failed = ref('')
watch(open, () => (typed.value = failed.value = ''))
const matches = computed(() => typed.value.trim() === `${props.count}`)
async function send() {
  if (busy.value || !matches.value) return
  busy.value = true
  failed.value = ''
  const reply = await api.POST('/api/serenehr/1/records/log/delete', { body: { seen: props.seen, typed: typed.value.trim() } }).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) open.value = false
  else failed.value = refusedText(t, reply)
  if (!reply?.response.ok && !reasonOf(reply)) return
  typed.value = ''
  emit('changed')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('recordsLog.delete')" :dirty="!!typed">
    <form :id="form" novalidate @submit.prevent="send">
      <p>{{ t('recordsLog.old', { n: count, day: showDate(before) }, count) }}</p>
      <p class="py-2 font-bold">{{ t('recordsDelete.final') }}</p>
      <FormField :label="t('recordsLog.type', { n: count })"><TextInput v-model="typed" inputmode="numeric" autocomplete="off" /></FormField>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="danger" :disabled="!matches" :aria-busy="busy">{{ busy ? t('state.loading') : t('recordsDelete.do') }}</AppButton>
    </template>
  </AppDialog>
</template>
