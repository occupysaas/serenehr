<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Search } from '../ui/search'

// Chooses a person: who writes about somebody, or, without `writer`, who is added to the round.
// `leave` is who can't be chosen. `text` says what happens.
const props = defineProps<{ title: string; label: string; text?: string; writer?: boolean; leave?: string; refusal?: string; send: (id: string) => Promise<{ response: Response }> }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const chosen = ref('')
const tried = ref(false)
const refused = ref(false)
watch(open, () => {
  chosen.value = ''
  tried.value = refused.value = false
})
const search: Search = async (text, signal) => {
  const { data } = await api.GET('/api/serenehr/1/review-rounds/people', { params: { query: { ...(text && { search: text }) } }, signal })
  if (!data) throw new Error()
  return { options: data.people.filter((p) => p.id !== props.leave).map((p) => ({ value: p.id, label: props.writer && !p.account ? t('reviews.noAccount', { name: p.name }) : p.name, name: p.name, disabled: props.writer && !p.account })), more: data.more }
}
function save() {
  tried.value = true
  refused.value = false
  if (chosen.value) return props.send(chosen.value)
}
</script>

<template>
  <FormDialog v-model:open="open" :title="title" :dirty="!!chosen" :save="save" :refused="() => (refused = true)" @saved="emit('saved')">
    <p v-if="text" class="mb-4">{{ text }}</p>
    <FormField :label="label" :error="tried && !chosen ? t('wrong.required') : undefined"><SearchInput v-model="chosen" :search="search" people /></FormField>
    <div role="alert"><p v-if="refused" class="font-bold text-accent">{{ refusal || t('wrong.other') }}</p></div>
  </FormDialog>
</template>
