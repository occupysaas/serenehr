<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choices } from './choices'

// Keeps choices under a name. `saved` is changed if the reader may do that, and otherwise a
// new list is made.
const props = defineProps<{ saved?: Schemas['SavedList']; choices: Choices }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()
const own = computed(() => (props.saved?.editable ? props.saved : undefined))
const name = ref('')
const shared = ref(false)
const tried = ref(false)
watch(open, () => {
  name.value = own.value?.name ?? ''
  shared.value = own.value?.shared ?? false
  tried.value = false
})
const wrong = computed(() => (!name.value.trim() ? t('wrong.required') : [...name.value.trim()].length > 100 ? t('reports.longName') : undefined))
let id = ''
function save() {
  tried.value = true
  if (wrong.value) return
  const body = { name: name.value, shared: shared.value, choices: props.choices }
  return (async () => {
    if (own.value) {
      id = own.value.id
      return api.PUT('/api/serenehr/1/reports/lists/{id}', { params: { path: { id } }, body })
    }
    const reply = await api.POST('/api/serenehr/1/reports/lists', { body })
    id = reply.data?.id ?? ''
    return reply
  })()
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('reports.saveList')" :dirty="name !== (own?.name ?? '') || shared !== (own?.shared ?? false)" :save="save" @saved="emit('saved', id)">
    <FormField :label="t('reports.name')" :error="tried ? wrong : undefined"><TextInput v-model="name" autocomplete="off" aria-required="true" /></FormField>
    <CheckBox v-model="shared" :label="t('reports.share')" :hint="t(own && !own.own ? 'reports.shareOwner' : 'reports.shareHint')" :disabled="own && !own.own" />
  </FormDialog>
</template>
