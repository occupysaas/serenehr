<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { showDate } from '../people/fields'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import { partsOf, type Parts } from './bamboohr'

// The parts of an import from BambooHR. The others need the people of the first one.
const { t } = useI18n()
const session = useSessionStore()
const parts = shallowRef<Parts>()
const failed = ref(false)
async function load() {
  failed.value = false
  parts.value = await partsOf()
  failed.value = !parts.value
}
if (session.can('employees.add')) void load()

const all = computed(() => {
  const { last, can } = parts.value!
  // Why a part can't be opened, or nothing.
  const closed = (may: boolean, otherwise: string) => (!may ? otherwise : !last.people ? t('bamboohrPart.peopleFirst') : '')
  return [
    { name: 'people', to: '/people/import/bamboohr/people', at: last.people, closed: '' },
    { name: 'timeOff', to: '/people/import/bamboohr/time-off', at: last.timeOff, closed: closed(can.timeOff || can.holidays, t('bamboohrPart.noTimeOff')) },
    { name: 'files', to: '/people/import/bamboohr/files', at: last.files, closed: closed(can.files, t('bamboohrPart.noFiles')) },
  ]
})
</script>

<template>
  <PageHeader :title="t('bamboohr.title')" />
  <EmptyState v-if="!session.can('employees.add')" :title="t('imports.noAccess')" :text="t('imports.noAccessText')"><AppButton to="/people">{{ t('people.title') }}</AppButton></EmptyState>
  <EmptyState v-else-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!parts" />
  <template v-else>
    <p class="mb-4 max-w-prose">{{ t('bamboohrPart.text') }}</p>
    <ol class="grid max-w-4xl gap-4">
      <li v-for="p in all" :key="p.name" class="flex flex-wrap items-center gap-4 rounded border border-hair p-4">
        <div class="min-w-0 grow basis-64">
          <h2 class="text-lg">{{ t(`bamboohrPart.${p.name}`) }}</h2>
          <p>{{ t(`bamboohrPart.${p.name}Text`) }}</p>
          <p class="text-sm text-muted">{{ p.at ? t('bamboohrPart.last', { day: showDate(p.at.slice(0, 10)) }) : t('bamboohrPart.never') }}</p>
        </div>
        <p v-if="p.closed" class="basis-48 font-bold">{{ p.closed }}</p>
        <AppButton v-else :to="p.to">{{ t(`bamboohrPart.${p.name}Open`) }}</AppButton>
      </li>
    </ol>
  </template>
</template>
