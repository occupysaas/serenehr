<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextArea from '../ui/TextArea.vue'

// Closes a goal that isn't followed any more.
const props = defineProps<{ goal: Schemas['GoalDetails'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const comment = ref('')
watch(open, () => (comment.value = ''))
const wrong = computed(() => ([...comment.value.trim()].length > 10000 ? t('goals.tooLong', { n: 10000 }) : undefined))
const save = () => (wrong.value ? undefined : api.POST('/api/v1/performance/employees/{employeeId}/goals/{goalId}/close', {
  params: { path: { employeeId: props.goal.employeeId, goalId: props.goal.id } }, body: { comment: comment.value.trim() || null },
}))
</script>

<template>
  <FormDialog v-model:open="open" :title="t('goals.close')" :action="t('goals.close')" :dirty="!!comment" :save="save" @saved="emit('saved')">
    <p class="mb-4">{{ t('goals.closeText') }}</p>
    <FormField :label="t('goals.comment')" :hint="t('goals.commentOptional')" :error="wrong"><TextArea v-model="comment" /></FormField>
  </FormDialog>
</template>
