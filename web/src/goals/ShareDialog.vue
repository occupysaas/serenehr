<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import IconButton from '../ui/IconButton.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Choice, Search } from '../ui/search'

// Chooses who else sees a goal.
const props = defineProps<{ goal: Schemas['GoalDetails'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const people = ref<Schemas['GoalPerson'][]>([])
const adding = ref('')
watch(open, () => {
  people.value = [...props.goal.sharedWith]
  adding.value = ''
})
const ids = (all: Schemas['GoalPerson'][]) => all.map((p) => p.id).sort().join()
// Without a text, our server answers with the first ones. BambooHR's description asks for one.
const find: Search = async (text, signal) => {
  const { data } = await api.GET('/api/v1/performance/employees/{employeeId}/goals/shareOptions', {
    params: { path: { employeeId: props.goal.employeeId }, query: { limit: 100, ...(text && { search: text }) } as { search: string } }, signal,
  })
  if (!data) throw new Error()
  const all = data.persons ?? []
  return {
    options: all.filter((p) => !people.value.some((one) => one.id === String(p.employeeId))).slice(0, 20).map((p) => ({ value: String(p.employeeId), label: `${p.displayFirstName} ${p.lastName}` })),
    more: all.length === 100,
  }
}
function add(option: Choice) {
  if (option.value) people.value.push({ id: option.value, name: option.label })
  queueMicrotask(() => (adding.value = ''))
}
const save = () => api.PUT('/api/v1/performance/employees/{employeeId}/goals/{goalId}/sharedWith', {
  params: { path: { employeeId: props.goal.employeeId, goalId: props.goal.id } }, body: { sharedWithEmployeeIds: [props.goal.employeeId, ...people.value.map((p) => p.id)].map(Number) },
})
</script>

<template>
  <FormDialog v-model:open="open" :title="t('goals.share')" :dirty="ids(people) !== ids(goal.sharedWith)" :save="save" @saved="emit('saved')">
    <p class="mb-4">{{ t('goals.shareText') }}</p>
    <FormField :label="t('goals.addPerson')"><SearchInput v-model="adding" :search="find" people @choose="add" /></FormField>
    <ul v-if="people.length" class="mb-4 flex flex-wrap gap-2" :aria-label="t('goals.sharedWith')">
      <li v-for="one in people" :key="one.id" class="flex min-w-0 items-center rounded bg-tag ps-3">
        <span class="min-w-0 wrap-anywhere"><bdi>{{ one.name }}</bdi></span>
        <IconButton icon="close" :label="t('picker.remove', { name: one.name })" @click="people = people.filter((p) => p.id !== one.id)" />
      </li>
    </ul>
  </FormDialog>
</template>
