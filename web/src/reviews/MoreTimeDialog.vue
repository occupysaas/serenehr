<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { showDate } from '../people/fields'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'
import type { Member } from './reviews'

// A later day for what is still missing about one person.
type Days = { selfDue?: string; managerDue?: string }
const props = defineProps<{ member: Member; refusal?: string; send: (days: Days) => Promise<{ response: Response; error?: unknown }> }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const days = reactive({ selfDue: '', managerDue: '' })
const wrong = ref<Record<string, string>>({})
const refused = ref('')
watch(open, () => {
  days.selfDue = days.managerDue = refused.value = ''
  wrong.value = {}
})
const fields = computed(() => props.member.unfinished.map((kind) => `${kind}Due` as const))
function save() {
  refused.value = ''
  const chosen = fields.value.filter((name) => days[name])
  wrong.value = Object.fromEntries(chosen.filter((name) => days[name] <= props.member[name]).map((name) => [name, t('reviewMore.wrong')]))
  if (!chosen.length) wrong.value = { [fields.value[0]!]: t('reviewMore.none') }
  if (Object.keys(wrong.value).length) return
  return props.send(Object.fromEntries(chosen.map((name) => [name, days[name]]))).then((reply) => {
    // The server knows which day it is for the company.
    const theirs = (reply.error as { error?: { fields?: Record<string, string> } } | undefined)?.error?.fields ?? {}
    wrong.value = Object.fromEntries(fields.value.filter((name) => theirs[name]).map((name) => [name, t('reviewMore.wrong')]))
    return reply
  })
}
function why() {
  if (!Object.keys(wrong.value).length) refused.value = props.refusal || t('wrong.other')
  return true
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('reviewDo.moreTime')" :dirty="!!(days.selfDue || days.managerDue)" :save="save" :refused="why" @saved="emit('saved')">
    <p class="mb-4 wrap-anywhere"><bdi>{{ member.name }}</bdi></p>
    <FormField v-for="name in fields" :key="name" :label="t(`reviewMore.${name}`)" :hint="t('reviewMore.now', { day: showDate(member[name]) })" :error="wrong[name]"><TextInput v-model="days[name]" type="date" /></FormField>
    <p v-if="fields.length > 1" class="text-muted">{{ t('reviewMore.along') }}</p>
    <div role="alert"><p v-if="refused" class="pt-2 font-bold text-accent">{{ refused }}</p></div>
  </FormDialog>
</template>
