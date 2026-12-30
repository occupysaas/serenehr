<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextArea from '../ui/TextArea.vue'

// Writes a comment on a goal, or changes `comment`.
const props = defineProps<{ goal: Schemas['GoalDetails']; comment?: Schemas['WrittenComment'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const text = ref('')
const tried = ref(false)
watch(open, () => {
  text.value = props.comment?.text ?? ''
  tried.value = false
}, { immediate: true })
const wrong = computed(() => (!text.value.trim() ? t('wrong.required') : [...text.value.trim()].length > 10000 ? t('goals.tooLong', { n: 10000 }) : undefined))
function save() {
  tried.value = true
  if (wrong.value) return
  const path = { employeeId: props.goal.employeeId, goalId: props.goal.id }
  const body = { text: text.value }
  return props.comment
    ? api.PUT('/api/v1/performance/employees/{employeeId}/goals/{goalId}/comments/{commentId}', { params: { path: { ...path, commentId: props.comment.id } }, body })
    : api.POST('/api/v1/performance/employees/{employeeId}/goals/{goalId}/comments', { params: { path }, body })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t(comment ? 'goals.changeComment' : 'goals.addComment')" :dirty="text !== (comment?.text ?? '')" :save="save" @saved="emit('saved')">
    <FormField :label="t('goals.comment')" :error="tried ? wrong : undefined"><TextArea v-model="text" aria-required="true" /></FormField>
  </FormDialog>
</template>
