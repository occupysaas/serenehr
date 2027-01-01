<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../../app/focus'
import AppButton from '../../ui/AppButton.vue'
import FormField from '../../ui/FormField.vue'
import SelectInput from '../../ui/SelectInput.vue'
import type { Item, Lists } from './copying'
import { showSize, sum, type Going, type Ours } from './files'

// Where the files of each category go. Those that an earlier run asked about aren't here.
const props = defineProps<{ categories: Lists['categories']; files: Item[]; ours: Ours[]; busy: boolean }>()
const going = defineModel<Record<string, Going>>({ required: true })
const emit = defineEmits<{ next: [] }>()
const { t } = useI18n()
const form = useId()
const tried = ref(false)
const all = computed(() => props.categories.map((c) => {
  const files = props.files.filter((f) => f.category === c.id)
  const { medical } = going.value[c.id]!
  const some = props.ours.filter((o) => !o.archived && (medical !== 'yes' || o.isMedical))
  return {
    ...c, n: files.length, size: showSize(sum(files)),
    options: [{ value: '', label: t('imports.leaveColumn') }, { value: 'new', label: t('filesImport.new') }, ...some.map((o) => ({ value: o.id, label: o.name }))],
  }
}))
const answers = computed(() => [{ value: '', label: t('imports.choose'), disabled: true }, { value: 'yes', label: t('filesImport.yes') }, { value: 'no', label: t('filesImport.no') }])
const ask = (id: string) => going.value[id]!.to !== ''
function set(id: string, part: Partial<Going>) {
  const now = { ...going.value[id]!, ...part }
  // Medical files only go to a medical category.
  if (now.medical === 'yes' && !props.ours.some((o) => o.id === now.to && o.isMedical) && now.to) now.to = 'new'
  going.value = { ...going.value, [id]: now }
}
const missing = (id: string) => ask(id) && !going.value[id]!.medical
function next() {
  if (props.busy) return
  tried.value = true
  if (props.categories.some((c) => missing(c.id))) return focusError(`#${CSS.escape(form)}`)
  emit('next')
}
</script>

<template>
  <form :id="form" novalidate @submit.prevent="next">
    <p class="mb-4 max-w-prose">{{ t('filesImport.categoriesText') }}</p>
    <fieldset v-for="c in all" :key="c.id" class="mb-4 max-w-4xl min-w-0 border-t border-hair pt-4">
      <legend class="contents"><span class="font-bold wrap-anywhere"><bdi>{{ c.name || `#${c.id}` }}</bdi></span></legend>
      <p class="mb-2 text-sm text-muted">{{ t('filesImport.files', { n: c.n }, c.n) }} · {{ c.size }}</p>
      <div class="grid gap-x-4 sm:grid-cols-2">
        <FormField v-if="ask(c.id)" :label="t('filesImport.medical')" :hint="going[c.id]!.medical === 'yes' ? t('filesImport.medicalYes') : t('filesImport.medicalHint')" :error="tried && missing(c.id) ? t('wrong.required') : ''">
          <SelectInput :model-value="going[c.id]!.medical" :options="answers" @update:model-value="set(c.id, { medical: $event as Going['medical'] })" />
        </FormField>
        <FormField :label="t('filesImport.to')"><SelectInput :model-value="going[c.id]!.to" :options="c.options" @update:model-value="set(c.id, { to: $event })" /></FormField>
      </div>
    </fieldset>
    <AppButton type="submit" variant="primary" :aria-busy="busy">{{ t(busy ? 'state.loading' : 'imports.next') }}</AppButton>
  </form>
</template>
