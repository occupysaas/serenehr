<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import TextInput from '../ui/TextInput.vue'

// Turns the public page on, and says who the company is.
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const before = ref<Schemas['CareersSettings']>()
const failed = ref(false)
const on = ref(false)
const name = ref('')
const email = ref('')
const tried = ref(false)
const refused = ref(false)
async function load() {
  before.value = undefined
  failed.value = tried.value = refused.value = false
  const reply = await api.GET('/api/serenehr/1/careers-settings').catch(() => undefined)
  if (!reply?.data) return void (failed.value = true)
  before.value = reply.data
  on.value = reply.data.on
  name.value = reply.data.name
  email.value = reply.data.email
}
watch(open, (shown) => { if (shown) void load() })
const dirty = computed(() => !!before.value && (on.value !== before.value.on || name.value !== before.value.name || email.value !== before.value.email))
const wrong = computed(() => ({
  name: on.value && !name.value.trim() ? t('wrong.required') : undefined,
  email: email.value.trim() && !/^[^\s@]+@[^\s@]+$/.test(email.value.trim()) ? t('wrong.email') : undefined,
}))
function save() {
  tried.value = true
  refused.value = false
  if (!before.value || wrong.value.name || wrong.value.email) return
  return api.PUT('/api/serenehr/1/careers-settings', { body: { on: on.value, name: name.value, email: email.value } })
}
const refuse = (status: number) => (refused.value = status === 400)
</script>

<template>
  <FormDialog v-model:open="open" :title="t('careers.title')" :dirty="dirty" :save="save" :refused="refuse" @saved="emit('saved')">
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!before" />
    <template v-else>
      <CheckBox v-model="on" :label="t('careers.on')" :hint="t('careers.onHint')" />
      <p v-if="before.on" class="mb-4"><a href="/careers" class="font-bold underline underline-offset-4">{{ t('careers.visit') }}</a></p>
      <FormField :label="t('careers.name')" :error="tried ? wrong.name : undefined"><TextInput v-model="name" dir="auto" autocomplete="organization" :aria-required="on" /></FormField>
      <FormField :label="t('careers.email')" :hint="t('careers.emailHint')" :error="tried ? wrong.email : undefined"><TextInput v-model="email" type="email" autocomplete="off" /></FormField>
      <div role="alert"><p v-if="refused" class="font-bold text-accent">{{ t('wrong.other') }}</p></div>
    </template>
  </FormDialog>
</template>
