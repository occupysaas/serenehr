<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'

// Asks before something is removed, and removes it.
const props = defineProps<{ title: string; text: string; remove: () => Promise<{ response: Response }> }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ removed: [] }>()
const { t } = useI18n()
const busy = ref(false)
const failed = ref(false)
watch(open, () => (failed.value = false))
async function go() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  const reply = await props.remove().catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = true)
  open.value = false
  emit('removed')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title">
    <p>{{ text }}</p>
    <div role="alert"><p v-if="failed" class="pt-2 font-bold text-accent">{{ t('error.connection') }}</p></div>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton variant="danger" :aria-busy="busy" @click="go">{{ t(busy ? 'state.loading' : 'action.remove') }}</AppButton>
    </template>
  </AppDialog>
</template>
