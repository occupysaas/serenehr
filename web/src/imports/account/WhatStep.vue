<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../../ui/AppButton.vue'
import CheckBox from '../../ui/CheckBox.vue'
import { columnTick, fieldTick, looksSecret, type Report } from './account'

// What to read. Ours are ticked. The rest would be new here, so it is only read if somebody wants it.
const props = defineProps<{ report: Report; error: string }>()
const ticked = defineModel<Set<string>>('ticked', { required: true })
const emit = defineEmits<{ back: []; next: [] }>()
const { t } = useI18n()

interface Item { tick: string; label: string; fresh: boolean; warn: boolean; place?: boolean }
const isNew = (to: string | undefined) => !to || to === 'new'
const item = (tick: string, label: string, to: string | undefined): Item => ({ tick, label, fresh: isNew(to), warn: looksSecret(label) })
const fields = computed(() => props.report.fields.filter((f) => !f.out).map((f) => item(fieldTick(f.key), f.label, props.report.suggested.fields[f.key])))
const tables = computed(() => props.report.tables.filter((one) => !one.out).map((one) => ({
  name: one.name, label: one.label, fresh: isNew(props.report.suggested.tables[one.name]?.to),
  // The day of a row comes along.
  // A column that we don't know can be matched by hand.
  items: one.columns.filter((c) => (!c.out || c.out === 'place') && c.name !== 'date').map((c) => ({ ...item(columnTick(one.name, c.key), c.label, props.report.suggested.tables[one.name]?.columns[c.key]), warn: looksSecret(c.label) || looksSecret(one.label), place: c.out === 'place' })),
})).filter((one) => one.items.length))
const groups = computed(() => [
  { name: 'ours', title: t('bamboohr.ours'), items: fields.value.filter((f) => !f.fresh) },
  { name: 'others', title: t('bamboohr.others'), items: fields.value.filter((f) => f.fresh) },
  ...tables.value.map((one) => ({ name: `table ${one.name}`, title: t(one.fresh ? 'bamboohr.newTable' : 'bamboohr.table', { name: one.label }), items: one.items })),
].filter((g) => g.items.length))

function tick(some: string[], on: boolean) {
  const all = new Set(ticked.value)
  for (const one of some) if (on) all.add(one)
  else all.delete(one)
  ticked.value = all
}
// Not those that look like the number of a document: they need a look.
const others = computed(() => groups.value.flatMap((g) => g.items).filter((i) => i.fresh && !i.warn && !i.place).map((i) => i.tick))
const allOthers = computed({ get: () => others.value.every((o) => ticked.value.has(o)), set: (on) => tick(others.value, on) })

const reasons = ['admin', 'access', 'never', 'type', 'derived', 'table'] as const
const out = computed(() => reasons.map((reason) => ({
  reason, names: [
    ...props.report.fields.filter((f) => f.out === reason).map((f) => f.label),
    ...props.report.tables.flatMap((one) => (one.out ? (one.out === reason ? [one.label] : []) : one.columns.filter((c) => c.out === reason).map((c) => `${one.label}: ${c.label}`))),
  ],
})).filter((o) => o.names.length))
</script>

<template>
  <form novalidate @submit.prevent="emit('next')">
    <p class="mb-4 max-w-prose">{{ t('bamboohr.whatText') }}</p>
    <CheckBox v-if="others.length" id="all-others" v-model="allOthers" :label="t('bamboohr.allOthers')" :hint="t('bamboohr.allOthersHint')" class="mb-4" />
    <fieldset v-for="g in groups" :key="g.name" class="mb-6">
      <legend class="mb-2 text-lg font-bold wrap-anywhere"><bdi>{{ g.title }}</bdi></legend>
      <ul class="grid gap-x-4 sm:grid-cols-2 lg:grid-cols-3">
        <li v-for="i in g.items" :key="i.tick"><CheckBox :model-value="ticked.has(i.tick)" :label="i.label" :hint="i.warn ? t('bamboohr.secret') : i.place ? t('bamboohr.byHand') : undefined" @update:model-value="tick([i.tick], $event)"><bdi>{{ i.label }}</bdi></CheckBox></li>
      </ul>
    </fieldset>
    <section v-if="out.length" class="mb-6 max-w-prose">
      <h3 class="mb-2 text-lg">{{ t('bamboohr.notCopied') }}</h3>
      <dl class="grid gap-3">
        <div v-for="o in out" :key="o.reason"><dt class="font-bold">{{ t(`bamboohrOut.${o.reason}`) }}</dt><dd class="text-muted wrap-anywhere"><template v-for="(name, i) in o.names" :key="i">{{ i ? ' · ' : '' }}<bdi>{{ name }}</bdi></template></dd></div>
      </dl>
    </section>
    <div role="alert"><p v-if="error" class="mb-4 font-bold text-accent">{{ error }}</p></div>
    <div class="flex flex-wrap gap-2">
      <AppButton @click="emit('back')">{{ t('imports.back') }}</AppButton>
      <AppButton type="submit" variant="primary">{{ t('imports.next') }}</AppButton>
    </div>
  </form>
</template>
