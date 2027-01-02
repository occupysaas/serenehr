<script setup lang="ts">
import { ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import { api } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'

// Says which account belongs to an employee, by its email address.
const props = defineProps<{ employee: string; email: string; suggested: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const email = ref('')
const error = ref('')
// Several of these dialogs can be on a page, and a button submits the form with its id.
const form = useId()
const busy = ref(false)
const failed = ref('')
watch(open, (shown) => {
  if (!shown) return
  email.value = props.email || props.suggested
  error.value = ''
  failed.value = ''
}, { immediate: true })

async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  failed.value = ''
  const reply = await api.PUT('/api/serenehr/1/employees/{id}/account', { params: { path: { id: props.employee } }, body: { email: email.value.trim() || null } }).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    emit('saved')
  } else if (reply?.error?.error.fields?.email) {
    error.value = t('account.notUsable')
    await focusError(`#${form}`)
  } else failed.value = keepingText(t, reply)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('account.link')" :dirty="email !== (props.email || suggested)">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :label="t('signIn.email')" :hint="t('account.linkHint')" :error="error"><TextInput v-model="email" type="email" autocomplete="off" /></FormField>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
