<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'

// Chooses what everyone sees of everyone.
const props = defineProps<{ fields: string[]; choices: string[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const chosen = ref<Record<string, boolean>>({})
const busy = ref(false)
const failed = ref(false)
watch(open, (shown) => {
  if (!shown) return
  chosen.value = Object.fromEntries(props.choices.map((f) => [f, props.fields.includes(f)]))
  failed.value = false
}, { immediate: true })
const dirty = computed(() => props.choices.some((f) => chosen.value[f] !== props.fields.includes(f)))
async function save() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  const reply = await api.PUT('/api/serenehr/1/directory/fields', { body: { fields: props.choices.filter((f) => chosen.value[f]) } }).catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = true)
  open.value = false
  emit('saved')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('directory.choose')" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="save">
      <p class="mb-2 text-muted">{{ t('directory.chooseText') }}</p>
      <CheckBox v-for="f in choices" :key="f" v-model="chosen[f]!" :label="t(`field.${f}`)" :hint="f === 'supervisor' ? t('directory.chartHint') : undefined" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
