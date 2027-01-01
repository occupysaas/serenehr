<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import TextInput from '../ui/TextInput.vue'
import ChangedNote from './ChangedNote.vue'
import type { Round } from './reviews'
import { useSaving } from './saving'

// Whom a draft is for. Without a choice it is everyone.
const props = defineProps<{ round: Round }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; load: [] }>()
const { t } = useI18n()
const { reason, change, refused } = useSaving(() => props.round)
const lists = ['departments', 'divisions', 'locations'] as const
type Places = Record<(typeof lists)[number], string[]>
const places = ref<Places>({ departments: [], divisions: [], locations: [] })
const hiredBy = ref('')
const before = ref('')
const now = () => JSON.stringify([places.value, hiredBy.value])
const options = ref<Schemas['ReviewOptions']>()
const failed = ref(false)
async function loadOptions() {
  failed.value = false
  options.value = (await api.GET('/api/serenehr/1/review-rounds/options').catch(() => undefined))?.data ?? options.value
  failed.value = !options.value
}
watch([open, () => props.round.version], ([shown]) => {
  if (!shown) return
  const had = props.round.places
  places.value = { departments: [...(had.departments ?? [])], divisions: [...(had.divisions ?? [])], locations: [...(had.locations ?? [])] }
  hiredBy.value = props.round.hiredBy ?? ''
  before.value = now()
  reason.value = ''
  void loadOptions()
})
const choices = computed(() => (list: (typeof lists)[number]) => (options.value?.[list] ?? []).filter((o) => !o.archived || places.value[list].includes(o.id)).map((o) => ({ value: o.id, label: o.name })))
const save = () => change({ places: places.value, hiredBy: hiredBy.value })
</script>

<template>
  <FormDialog v-model:open="open" :title="t('reviews.choosePeople')" :dirty="now() !== before" :save="save" :refused="refused" @saved="emit('saved')">
    <p class="mb-4 text-muted">{{ t('reviews.placesHint') }}</p>
    <div v-if="failed" role="alert" class="mb-4 flex flex-wrap items-center gap-3">
      <p class="font-bold text-accent">{{ t('picker.failed') }}</p>
      <AppButton @click="loadOptions">{{ t('error.retry') }}</AppButton>
    </div>
    <PickSeveral v-for="list in lists" :key="list" v-model="places[list]" :label="t(`reviewPlaces.${list}`)" :options="choices(list)" />
    <FormField :label="t('reviews.hiredBy')" :hint="t('reviews.hiredByHint')"><TextInput v-model="hiredBy" type="date" /></FormField>
    <ChangedNote :reason="reason" @load="emit('load')" />
  </FormDialog>
</template>
