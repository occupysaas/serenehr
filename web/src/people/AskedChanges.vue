<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { anyOf } from '../timeoff/amounts'
import AppButton from '../ui/AppButton.vue'
import RemoveDialog from './RemoveDialog.vue'
import { fieldLabel } from './fields'

// What someone asked to change in their record: it waits, or it was answered not long ago.
defineProps<{ request: Schemas['ChangeRequest'] }>()
defineEmits<{ changed: [] }>()
const { t } = useI18n()
const takingBack = ref(false)
</script>

<template>
  <section class="mb-6 flex flex-wrap items-start gap-4 border-y border-hair py-3">
    <div class="min-w-0 grow basis-64 wrap-anywhere">
      <h3 class="font-bold">{{ t(`details.${request.state}`) }}</h3>
      <p>{{ request.fields.map((f) => fieldLabel(t, f)).join(' · ') }}</p>
      <p v-if="request.waitingFor.length" class="text-muted"><bdi>{{ t('requests.waitingFor', { names: anyOf(request.waitingFor) }) }}</bdi></p>
      <p v-if="request.note" class="whitespace-pre-line text-muted"><bdi>{{ request.note }}</bdi></p>
      <p v-if="request.answer" class="whitespace-pre-line">{{ t('requests.answer') }} <bdi>{{ request.answer }}</bdi></p>
    </div>
    <AppButton v-if="request.canCancel" @click="takingBack = true">{{ t('details.takeBack') }}</AppButton>
    <RemoveDialog v-model:open="takingBack" :title="t('details.takeBackTitle')" :text="t('details.takeBackText')" :action="t('details.takeBack')" :keep="t('requests.keep')" :conflict="t('requests.over')"
      :remove="() => api.PUT('/api/serenehr/1/change-requests/{id}', { params: { path: { id: request.id } }, body: { status: 'cancelled' } })" @removed="$emit('changed')" />
  </section>
</template>
