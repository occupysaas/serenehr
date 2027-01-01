<script setup lang="ts">
import { ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../../app/focus'
import AppButton from '../../ui/AppButton.vue'
import FormField from '../../ui/FormField.vue'
import TextInput from '../../ui/TextInput.vue'

// The account and a key for it. The page forgets the key when everything is read.
const props = defineProps<{ busy: boolean; siteError: string; keyError: string }>()
const site = defineModel<string>('site', { required: true })
const secret = defineModel<string>('secret', { required: true })
const emit = defineEmits<{ next: [] }>()
const { t } = useI18n()
const form = useId()
const tried = ref(false)
const missing = (value: string) => (tried.value && !value.trim() ? t('wrong.required') : '')
function next() {
  if (props.busy) return
  tried.value = true
  if (!site.value.trim() || !secret.value.trim()) return focusError(`#${CSS.escape(form)}`)
  emit('next')
}
</script>

<template>
  <form :id="form" novalidate autocomplete="off" class="max-w-xl" @submit.prevent="next">
    <p class="mb-4">{{ t('bamboohr.connectText') }}</p>
    <FormField :label="t('bamboohr.site')" :hint="t('bamboohr.siteHint')" :error="missing(site) || siteError"><TextInput v-model="site" :readonly="busy" autocomplete="off" autocapitalize="none" spellcheck="false" dir="ltr" /></FormField>
    <FormField :label="t('bamboohr.key')" :hint="t('bamboohr.keyHint')" :error="missing(secret) || keyError"><TextInput v-model="secret" :readonly="busy" type="password" autocomplete="off" dir="ltr" /></FormField>
    <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
  </form>
</template>
