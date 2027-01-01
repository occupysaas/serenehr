<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import { reasonOf, type Round } from './reviews'

export type Step = 'start' | 'withdraw' | 'end' | 'open' | 'delete'
// Starts a round, makes it a draft again, ends it, opens it again or deletes it, after saying
// what happens.
const props = defineProps<{ round: Round; step: Step }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: []; load: [] }>()
const { t } = useI18n()
const busy = ref(false)
const failed = ref('')
watch(open, () => (failed.value = ''))
function send() {
  const params = { path: { id: props.round.id } }
  const body = { version: props.round.version }
  if (props.step === 'delete') return api.DELETE('/api/serenehr/1/review-rounds/{id}', { params: { ...params, query: body } })
  if (props.step === 'start') return api.POST('/api/serenehr/1/review-rounds/{id}/start', { params, body })
  if (props.step === 'withdraw') return api.POST('/api/serenehr/1/review-rounds/{id}/withdraw', { params, body })
  if (props.step === 'end') return api.POST('/api/serenehr/1/review-rounds/{id}/end', { params, body })
  return api.POST('/api/serenehr/1/review-rounds/{id}/open', { params, body })
}
async function go() {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const reply = await send().catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    return emit('done')
  }
  const reason = reasonOf(reply?.error)
  // Behind this dialog, the round is shown as it is now.
  if (reply?.response.status === 409) emit('load')
  failed.value = ['form', 'empty', 'tooMany', 'decisions', 'begun'].includes(reason) ? t(`reviewRefused.${reason}`) : reply?.response.status === 409 ? t('reviews.meanwhile') : t('error.connection')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t(`reviewStep.${step}Title`)">
    <p>{{ t(`reviewStep.${step}Text`) }}</p>
    <p v-if="step === 'end' && round.unfinished" class="pt-2 font-bold">{{ t('reviews.endMissing', { n: round.unfinished }, round.unfinished) }}</p>
    <p v-if="step === 'end' && round.opens" class="pt-2 font-bold">{{ t('reviews.endOpens', { n: round.opens }, round.opens) }}</p>
    <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ failed }}</p></div>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton :variant="step === 'delete' ? 'danger' : 'primary'" :aria-busy="busy" @click="go">{{ busy ? t('state.loading') : t(`reviewStep.${step}`) }}</AppButton>
    </template>
  </AppDialog>
</template>
