<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import { useAddress } from './address'
import MovesList from './MovesList.vue'

// Who joined and who left between two days. At first it is this year.
const { t } = useI18n()
const { text, go } = useAddress()
const now = new Date()
const two = (n: number) => String(n).padStart(2, '0')
const from = computed({ get: () => text('from') || `${now.getFullYear()}-01-01`, set: (value) => void go({ from: value, to: to.value }) })
const to = computed({ get: () => text('to') || `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`, set: (value) => void go({ from: from.value, to: value }) })
const wrong = computed(() => {
  const start = new Date(`${from.value}T00:00:00Z`)
  start.setUTCFullYear(start.getUTCFullYear() + 5)
  return to.value < from.value || new Date(`${to.value}T00:00:00Z`) > start
})
</script>

<template>
  <FormRow class="max-w-3xl">
    <FormField :label="t('reports.from')"><TextInput v-model.lazy="from" type="date" /></FormField>
    <FormField :label="t('reports.to')" :error="wrong ? t('reports.wrongTime') : undefined"><TextInput v-model.lazy="to" type="date" /></FormField>
  </FormRow>
  <div v-if="!wrong" class="grid max-w-5xl gap-8 md:grid-cols-2">
    <MovesList kind="joiners" :from="from" :to="to" />
    <MovesList kind="leavers" :from="from" :to="to" />
  </div>
</template>
