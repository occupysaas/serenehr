<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import TextInput from '../ui/TextInput.vue'
import { anyone } from './people'
import { today } from './records'

// Notes that somebody asked for a copy of their records, or to delete them. Without `person`
// somebody is chosen first.
const props = defineProps<{ person?: { id: string; name: string } }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [person: string] }>()
const { t } = useI18n()
const who = ref('')
const copy = ref(true)
const deletion = ref(false)
const day = ref('')
const tried = ref(false)
const before = ref('')
const now = () => JSON.stringify([who.value, copy.value, deletion.value, day.value])
watch(open, (shown) => {
  if (!shown) return
  who.value = props.person?.id ?? ''
  copy.value = true
  deletion.value = tried.value = false
  day.value = today()
  before.value = now()
})
const wrongDay = computed(() => !/^\d{4}-\d\d-\d\d$/.test(day.value) || day.value > today())
// The company's day can be another one than here.
const refused = ref(false)
function save() {
  tried.value = true
  refused.value = false
  if (!who.value || (!copy.value && !deletion.value) || wrongDay.value) return
  return api.POST('/api/serenehr/1/records/requests', { body: { employeeId: who.value, copy: copy.value, deletion: deletion.value, askedOn: day.value } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('recordsRequest.add')" :dirty="now() !== before" :save="save" :refused="(status) => (refused = status === 400)" @saved="emit('saved', who)">
    <p v-if="person" class="mb-4 font-bold"><bdi>{{ person.name }}</bdi></p>
    <FormField v-else :label="t('recordsRequest.who')" :error="tried && !who ? t('wrong.required') : undefined"><SearchInput v-model="who" :search="anyone" people /></FormField>
    <fieldset class="mb-4">
      <legend class="font-bold">{{ t('recordsRequest.what') }}</legend>
      <CheckBox v-model="copy" :label="t('recordsRequest.copy')" />
      <CheckBox v-model="deletion" :label="t('recordsRequest.deletion')" />
      <div role="alert"><p v-if="tried && !copy && !deletion" class="text-sm font-bold text-accent">{{ t('holidays.chooseOne') }}</p></div>
    </fieldset>
    <FormField :label="t('recordsRequest.askedOn')" :hint="t('recordsRequest.askedOnHint')" :error="(tried && wrongDay) || refused ? t('recordsRequest.wrongDay') : undefined"><TextInput v-model="day" type="date" /></FormField>
  </FormDialog>
</template>
