<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { focusError } from '../app/focus'
import { api, type Schemas } from '../api/client'
import { choices } from '../approvals/rules'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'
import { kindName, reasonOf, refusedText, sameName, type Names } from './records'

// Deletes kinds of records of one person, or all that is due of several. `stays` are the kinds
// that don't go, and why. `reason` asks for one, because something goes before its time.
// `request` is the one by which the person asked.
const props = defineProps<{
  people: readonly { id: string; name: string; kinds: readonly string[]; seen: string }[]
  names: Names
  action: 'delete' | 'redact'
  stays?: readonly { kind: string; why: string }[]
  passOn?: Schemas['RecordsPerson']['passOn']
  reason?: boolean
  request?: string
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [whole: boolean]; changed: [] }>()
const { t } = useI18n()
const form = useId()
const typed = ref('')
const why = ref('')
const passTo = ref('')
const tried = ref(false)
const busy = ref(false)
const failed = ref('')
const options = ref<Choice[]>([])
const one = computed(() => (props.people.length === 1 ? props.people[0] : undefined))
const whole = computed(() => props.people.some((p) => p.kinds.includes('profile')))
const passes = computed(() => (one.value?.kinds.includes('account') ? (props.passOn ?? []) : []))
watch(open, async (shown) => {
  typed.value = why.value = passTo.value = failed.value = ''
  tried.value = false
  if (!shown || !passes.value.length) return
  const reply = await api.GET('/api/serenehr/1/approval-rules').catch(() => undefined)
  options.value = reply?.data ? choices(t, reply.data).filter((o) => o.value.startsWith('person:')) : []
})
// It is for what the dialog shows now.
watch(() => props.people.map((p) => p.seen + p.kinds.join()).join(), () => (typed.value = ''))
const word = computed(() => one.value?.name ?? `${props.people.length}`)
const matches = computed(() => sameName(typed.value, word.value))
const dirty = computed(() => !!(typed.value || why.value || passTo.value))

async function send() {
  if (busy.value || !matches.value) return
  tried.value = true
  failed.value = ''
  if ((props.reason && !why.value.trim()) || (passes.value.length && !passTo.value)) return focusError(`#${form}`)
  busy.value = true
  const all = whole.value
  const reply = await api.POST('/api/serenehr/1/records/delete', {
    body: {
      people: props.people.map((p) => ({ id: p.id, kinds: [...p.kinds], seen: p.seen })), typed: typed.value,
      ...(why.value.trim() && { reason: why.value.trim() }), ...(passTo.value && { passTo: passTo.value.split(':')[1]! }), ...(props.request && { request: props.request }),
    },
  }).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    open.value = false
    return emit('done', all)
  }
  failed.value = refusedText(t, reply)
  // Nothing was deleted. The page shows how it is now.
  if (reasonOf(reply)) {
    typed.value = ''
    emit('changed')
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="one ? t('recordsDelete.title', { name: one.name }) : t('recordsDelete.several', { n: people.length }, people.length)" :dirty="dirty">
    <form :id="form" novalidate @submit.prevent="send">
      <template v-if="one">
        <h3 class="font-bold">{{ t('recordsDelete.goes') }}</h3>
        <ul class="mb-4 list-disc ps-6 wrap-anywhere"><li v-for="k in one.kinds" :key="k">{{ kindName(t, k, names) }}</li></ul>
        <template v-if="stays?.length">
          <h3 class="font-bold">{{ t('recordsDelete.stays') }}</h3>
          <ul class="mb-4 list-disc ps-6 wrap-anywhere"><li v-for="k in stays" :key="k.kind">{{ kindName(t, k.kind, names) }}<template v-if="k.why">: {{ k.why }}</template></li></ul>
        </template>
      </template>
      <ul v-else class="mb-4 max-h-60 list-disc overflow-y-auto ps-6 wrap-anywhere" tabindex="0" :aria-label="t('recordsDelete.goes')">
        <li v-for="p in people" :key="p.id"><bdi>{{ p.name }}</bdi>: {{ p.kinds.includes('profile') ? t('records.everything') : p.kinds.map((k) => kindName(t, k, names)).join(', ') }}</li>
      </ul>
      <div class="mb-4 grid gap-2">
        <p v-if="action === 'redact'">{{ t(whole ? 'recordsDelete.redact' : 'recordsDelete.redactPart') }}</p>
        <p v-if="whole">{{ t('recordsDelete.others') }}</p>
        <p>{{ t('recordsDelete.freeText') }}</p>
        <p class="font-bold">{{ t('recordsDelete.final') }}</p>
      </div>
      <template v-if="passes.length">
        <p>{{ t('recordsDelete.passOn') }}</p>
        <ul class="mb-2 list-disc ps-6"><li v-for="p in passes" :key="p.what + p.kind">{{ t(`recordsPassOn.${p.what}`, { kind: t(`approvalKind.${p.kind}`), n: p.count }, p.count) }}</li></ul>
        <FormField :label="t('recordsDelete.passTo')" :error="tried && !passTo ? t('wrong.required') : undefined"><SearchInput v-model="passTo" :options="options" people /></FormField>
      </template>
      <FormField v-if="reason" :label="t('recordsDelete.reason')" :hint="t('recordsDelete.reasonHint')" :error="tried && !why.trim() ? t('wrong.required') : undefined"><TextArea v-model="why" maxlength="1000" /></FormField>
      <FormField :label="t(one ? 'recordsDelete.typeName' : 'recordsDelete.typeNumber', { word })"><TextInput v-model="typed" autocomplete="off" dir="auto" /></FormField>
      <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ failed }}</p></div>
    </form>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton type="submit" :form="form" variant="danger" :disabled="!matches" :aria-busy="busy">{{ busy ? t('state.loading') : t('recordsDelete.do') }}</AppButton>
    </template>
  </AppDialog>
</template>
