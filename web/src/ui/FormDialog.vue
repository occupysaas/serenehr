<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { isKept, keepingText } from '../records/records'
import { focusError } from '../app/focus'
import AppButton from './AppButton.vue'
import AppDialog from './AppDialog.vue'

// A small dialog with a form. `save` checks it and sends it: it returns the answer, or
// nothing if something in the form is wrong. `refused` can explain an answer in the form.
// `action` is another word for Save. `large` is for many settings.
const props = defineProps<{ title: string; dirty: boolean; save: () => Promise<{ response: Response }> | undefined; refused?: (status: number) => boolean; action?: string; large?: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const busy = ref(false)
const failed = ref('')
watch(open, () => (failed.value = ''))
async function go() {
  if (busy.value) return
  failed.value = ''
  const sent = props.save()
  if (!sent) return focusError(`#${form}`)
  busy.value = true
  const reply = await sent.catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else if (reply && !isKept(reply) && props.refused?.(reply.response.status)) await focusError(`#${form}`)
  else failed.value = keepingText(t, reply)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" :dirty="dirty" :large="large">
    <form :id="form" novalidate @submit.prevent="go">
      <slot />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ busy ? t('state.loading') : (action ?? t('action.save')) }}</AppButton>
    </template>
  </AppDialog>
</template>
