<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { isKept, keepingText } from '../records/records'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'

// Asks before something is removed, and removes it. `conflict` explains a 409. `action` and
// `keep` are other words for the buttons.
const props = defineProps<{ title: string; text: string; remove: () => Promise<{ response: Response }>; conflict?: string; action?: string; keep?: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ removed: [] }>()
const { t } = useI18n()
const busy = ref(false)
const failed = ref('')
watch(open, () => (failed.value = ''))
async function go() {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const reply = await props.remove().catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = isKept(reply) ? keepingText(t, reply) : (reply?.response.status === 409 && props.conflict) || t('error.connection'))
  open.value = false
  emit('removed')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title">
    <p>{{ text }}</p>
    <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ failed }}</p></div>
    <template #footer="{ close }">
      <AppButton @click="close">{{ keep ?? t('action.cancel') }}</AppButton>
      <AppButton variant="danger" :aria-busy="busy" @click="go">{{ busy ? t('state.loading') : (action ?? t('action.remove')) }}</AppButton>
    </template>
  </AppDialog>
</template>
