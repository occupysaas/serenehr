<script setup lang="ts">
import { nextTick, ref, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keepingText } from '../records/records'
import { api } from '../api/client'
import { focusError } from '../app/focus'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FileInput from '../ui/FileInput.vue'
import FormField from '../ui/FormField.vue'

// Chooses a photo. The middle of it is cut out here, turned the right way up.
const props = defineProps<{ employee: string; has: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const form = useId()
const canvas = useTemplateRef<HTMLCanvasElement>('canvas')
const chosen = ref(false)
const error = ref('')
const busy = ref(false)
const failed = ref('')
// A new input each time, because only a person can choose a file.
const round = ref(0)
watch(open, (shown) => {
  if (!shown) return
  round.value++
  chosen.value = false
  failed.value = ''
  error.value = ''
}, { immediate: true })

let latest = 0
async function choose(file: File | undefined) {
  const mine = ++latest
  chosen.value = false
  error.value = ''
  if (!file) return
  const image = await createImageBitmap(file).catch(() => undefined)
  if (mine !== latest) return image?.close()
  if (!image) return void (error.value = t('photo.unreadable'))
  const side = Math.min(image.width, image.height)
  if (side < 150) {
    image.close()
    return void (error.value = t('photo.small'))
  }
  chosen.value = true
  await nextTick()
  const to = canvas.value!
  to.width = to.height = Math.min(side, 1024)
  const context = to.getContext('2d')!
  context.fillStyle = 'white'
  context.fillRect(0, 0, to.width, to.height)
  context.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, to.width, to.height)
  image.close()
}
async function send(call: () => Promise<{ response: Response }>) {
  if (busy.value) return
  busy.value = true
  failed.value = ''
  const reply = await call().catch(() => undefined)
  busy.value = false
  if (!reply?.response.ok) return void (failed.value = keepingText(t, reply))
  open.value = false
  emit('saved')
}
async function save() {
  if (!chosen.value) {
    error.value ||= t('photo.missing')
    return focusError(`#${form}`)
  }
  const fileBase64 = canvas.value!.toDataURL('image/jpeg', 0.9).split(',')[1]!
  await send(() => api.POST('/api/v1/employees/{employeeId}/photo', { params: { path: { employeeId: Number(props.employee) } }, body: { fileBase64 } }))
}
const remove = () => send(() => api.DELETE('/api/serenehr/1/employees/{employeeId}/photo', { params: { path: { employeeId: props.employee } } }))
</script>

<template>
  <AppDialog v-model:open="open" :title="t('photo.change')" :dirty="chosen">
    <form :id="form" novalidate @submit.prevent="save">
      <FormField :key="round" :label="t('photo.file')" :hint="t('photo.hint')" :error="error"><FileInput accept="image/*" @choose="choose" /></FormField>
      <canvas v-if="chosen" ref="canvas" role="img" :aria-label="t('photo.preview')" class="mx-auto mb-4 size-40 rounded-full" />
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton v-if="has" variant="danger" class="me-auto" @click="remove">{{ t('photo.remove') }}</AppButton>
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'action.save') }}</AppButton>
    </template>
  </AppDialog>
</template>
