<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'

// A small dialog with a form. `save` checks it and sends it: it returns the answer, or
// nothing if something in the form is wrong. `refused` can explain an answer in the form.
const props = defineProps<{ title: string; dirty: boolean; save: () => Promise<{ response: Response }> | undefined; refused?: (status: number) => boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const busy = ref(false)
const failed = ref(false)
watch(open, () => (failed.value = false))
async function go() {
  if (busy.value) return
  failed.value = false
  const sent = props.save()
  if (!sent) return focusError(`#${form}`)
  busy.value = true
  const reply = await sent.catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else if (reply && props.refused?.(reply.response.status)) await focusError(`#${form}`)
  else failed.value = true
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="go">
      <slot />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
