<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import { showAmount } from './amounts'
import PolicyDialog from './PolicyDialog.vue'
import TypeDialog from './TypeDialog.vue'
import { describe } from './schedules'
import { showDate } from '../people/fields'

// The categories of time off, and the policies that people can have in each.
const { t } = useI18n()
type Type = Schemas['TimeOffType']
type Policy = Schemas['TimeOffPolicy']
const types = ref<Type[]>()
const today = ref('')
const state = ref<'loading' | 'failed' | 'hidden' | 'done'>('loading')
async function load() {
  const reply = await api.GET('/api/serenehr/1/time-off/types').catch(() => undefined)
  types.value = reply?.data?.types
  today.value = reply?.data?.today ?? ''
  state.value = reply?.data ? 'done' : reply?.response.status === 403 ? 'hidden' : 'failed'
}
void load()
const editingType = ref(false)
const editingPolicy = ref(false)
const type = ref<Type>()
const policy = ref<Policy>()
function editType(one?: Type) {
  type.value = one
  editingType.value = true
}
function editPolicy(of: Type, one?: Policy) {
  type.value = of
  policy.value = one
  editingPolicy.value = true
}
</script>

<template>
  <PageHeader :title="t('timeOff.policies')"><AppButton v-if="types" variant="primary" @click="editType()">{{ t('timeOff.addType') }}</AppButton></PageHeader>
  <EmptyState v-if="state === 'hidden'" :title="t('timeOff.policiesHidden')" :text="t('directory.hiddenText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!types" />
  <EmptyState v-else-if="!types.length" :title="t('timeOff.noTypes')" :text="t('timeOff.noTypesText')" />
  <div v-else class="max-w-3xl">
    <section v-for="of in types" :key="of.id" class="mb-8">
      <div class="mb-2 flex flex-wrap items-center gap-2">
        <h2 class="min-w-0 text-lg wrap-anywhere"><bdi>{{ of.name }}</bdi></h2>
        <span class="text-muted">{{ t(`timeOff.${of.units}`) }}</span>
        <span v-if="of.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
        <IconButton icon="edit" :label="t('people.editGroup', { group: of.name })" @click="editType(of)" />
        <AppButton class="ms-auto" :aria-label="t('timeOff.addPolicyTo', { type: of.name })" @click="editPolicy(of)">{{ t('timeOff.addPolicy') }}</AppButton>
      </div>
      <p v-if="!of.policies.length" class="text-muted">{{ t('timeOff.noPolicies') }}</p>
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="p in of.policies" :key="p.id" class="flex min-h-14 items-center gap-4 py-2">
          <div class="min-w-0 grow wrap-anywhere">
            <p class="font-bold"><bdi>{{ p.name }}</bdi></p>
            <p class="text-muted">{{ t(`timeOff.${p.kind}`) }} · {{ t('timeOff.people', { n: p.people }, p.people) }}<template v-if="p.kind !== 'discretionary' && Number(p.below)"> · {{ t('timeOff.upToBelow', { amount: showAmount(p.below, of.units) }) }}</template></p>
            <p v-if="p.schedule">{{ describe(t, p.schedule, of.units) }}</p>
            <p v-if="p.planned" class="text-muted">{{ t('accrual.planned', { date: showDate(p.planned.from), schedule: describe(t, p.planned.schedule, of.units) }) }}</p>
          </div>
          <span v-if="p.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
          <IconButton icon="edit" :label="t('people.editGroup', { group: `${of.name}, ${p.name}` })" @click="editPolicy(of, p)" />
        </li>
      </ul>
    </section>
  </div>
  <TypeDialog v-model:open="editingType" :type="type" @saved="load" />
  <PolicyDialog v-if="type" v-model:open="editingPolicy" :type="type" :today="today" :policy="policy" @saved="load" />
</template>
