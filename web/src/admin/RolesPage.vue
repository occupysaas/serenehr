<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import RoleDialog from './RoleDialog.vue'

// Roles, which say who may see and change what.
const { t } = useI18n()
const data = ref<Schemas['Roles']>()
const failed = ref(false)
async function load() {
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/roles').catch(() => undefined)
  if (reply?.data) data.value = reply.data
  else failed.value = true
}
void load()
const editing = ref(false)
const removing = ref(false)
const role = ref<Schemas['Role']>()
function edit(one?: Schemas['Role']) {
  role.value = one
  editing.value = true
}
function remove(one: Schemas['Role']) {
  role.value = one
  removing.value = true
}
const who = (r: Schemas['Role']) => (r.kind === 'custom' ? r.members.map((m) => m.name).join(', ') || t('roles.nobody') : t(`roles.${r.kind}`))
</script>

<template>
  <PageHeader :title="t('roles.title')"><AppButton variant="primary" @click="edit()">{{ t('roles.add') }}</AppButton></PageHeader>
  <p class="mb-6 max-w-prose text-muted">{{ t('roles.text') }}</p>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!data" />
  <ul v-else class="max-w-3xl divide-y divide-hair border-y border-hair">
    <li v-for="r in data.roles" :key="r.id" class="flex items-center gap-2 py-2">
      <div class="min-w-0 grow wrap-anywhere">
        <p class="font-bold"><bdi>{{ r.name }}</bdi></p>
        <p class="text-muted"><bdi>{{ who(r) }}</bdi></p>
      </div>
      <IconButton icon="edit" :label="t('people.editGroup', { group: r.name })" @click="edit(r)" />
      <IconButton v-if="r.kind === 'custom'" icon="trash" :label="t('roles.remove', { name: r.name })" @click="remove(r)" />
    </li>
  </ul>
  <RoleDialog v-if="data" v-model:open="editing" :role="role" :fields="data.fields" :permissions="data.permissions" :file-categories="data.fileCategories" @saved="load" />
  <RemoveDialog v-if="role" v-model:open="removing" :title="t('roles.remove', { name: role.name })" :text="t('roles.removeText')" :conflict="t('roles.approves')"
    :remove="() => api.DELETE('/api/serenehr/1/roles/{id}', { params: { path: { id: role!.id } } })" @removed="load" />
</template>
