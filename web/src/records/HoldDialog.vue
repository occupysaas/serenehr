<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import PickPeople from './PickPeople.vue'

// Starts a hold, or changes one. Nobody can be taken out of a hold: it has to end for that.
const props = defineProps<{ hold?: Schemas['RecordHold'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const name = ref('')
const reason = ref('')
const everybody = ref(false)
const people = ref<{ id: string; name: string }[]>([])
const tried = ref(false)
const over = ref(false)
const before = ref('')
const now = () => JSON.stringify([name.value, reason.value, everybody.value, people.value])
watch(open, (shown) => {
  if (!shown) return
  name.value = props.hold?.name ?? ''
  reason.value = props.hold?.reason ?? ''
  everybody.value = tried.value = over.value = false
  people.value = []
  before.value = now()
})
function save() {
  tried.value = true
  over.value = false
  if (!name.value.trim()) return
  const ids = people.value.map((p) => p.id)
  if (props.hold) return api.PATCH('/api/serenehr/1/records/holds/{id}', { params: { path: { id: props.hold.id } }, body: { name: name.value.trim(), reason: reason.value.trim(), ...(ids.length && { add: ids }) } })
  if (!everybody.value && !ids.length) return
  return api.POST('/api/serenehr/1/records/holds', { body: { name: name.value.trim(), reason: reason.value.trim(), ...(everybody.value ? { everybody: true } : { people: ids }) } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(hold ? 'holds.change' : 'holds.add')" :dirty="now() !== before" :save="save" :refused="(status) => (over = status === 409)" @saved="emit('saved')">
    <FormField :label="t('account.name')" :hint="t('holds.nameHint')" :error="tried && !name.trim() ? t('wrong.required') : undefined"><TextInput v-model="name" maxlength="200" autocomplete="off" dir="auto" /></FormField>
    <FormField :label="t('copy.reason')" :hint="t('holds.reasonHint')"><TextArea v-model="reason" maxlength="5000" /></FormField>
    <CheckBox v-if="!hold" v-model="everybody" :label="t('holds.everybody')" />
    <PickPeople v-if="!everybody && !hold?.everybody" v-model="people" :label="t(hold ? 'holds.addPeople' : 'holds.people')" :hint="t('holds.similar')" :error="tried && !hold && !people.length ? t('holidays.chooseOne') : undefined" />
    <div role="alert"><p v-if="over" class="font-bold text-accent">{{ t('holds.over') }}</p></div>
  </FormDialog>
</template>
