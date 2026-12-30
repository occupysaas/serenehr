<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import RemoveDialog from '../people/RemoveDialog.vue'
import { showTime } from '../people/fields'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import EditFileDialog from './EditFileDialog.vue'
import UploadFileDialog from './UploadFileDialog.vue'
import { formatBytes } from './format'

// Employee files grouped by category, with Medical & Accommodations visually separated
// and completely absent from the DOM for viewers lacking medical access.
const props = defineProps<{ employee: string }>()
const { t } = useI18n()
const data = ref<Schemas['EmployeeFilesResponse']>()
const failed = ref(false)

async function load() {
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/employees/{id}/files', {
    params: { path: { id: props.employee } },
  }).catch(() => undefined)
  if (reply?.data) data.value = reply.data
  else failed.value = true
}
watch(() => props.employee, () => {
  data.value = undefined
  void load()
}, { immediate: true })

const categories = computed(() => data.value?.categories ?? [])
const regular = computed(() => categories.value.filter((c) => !c.isMedical))
const medical = computed(() => categories.value.filter((c) => c.isMedical))
const canUploadAny = computed(() => categories.value.some((c) => c.canUpload))

const uploading = ref(false)
const defaultCat = ref('')
function startUpload(catId = '') {
  defaultCat.value = catId
  uploading.value = true
}

const editing = ref(false)
const removing = ref(false)
const selected = ref<Schemas['EmployeeFileItem']>()
function editFile(file: Schemas['EmployeeFileItem']) {
  selected.value = file
  editing.value = true
}
function removeFile(file: Schemas['EmployeeFileItem']) {
  selected.value = file
  removing.value = true
}

const downloadUrl = (fileId: string) =>
  `/api/v1/employees/${encodeURIComponent(props.employee)}/files/${encodeURIComponent(fileId)}`
</script>

<template>
  <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')">
    <AppButton @click="load">{{ t('error.retry') }}</AppButton>
  </EmptyState>
  <LoadingSpinner v-else-if="!data" />
  <EmptyState v-else-if="!categories.length" quiet :title="t('files.none')" :text="t('files.noneText')" />
  <div v-else class="space-y-6">
    <div v-if="canUploadAny" class="flex flex-wrap items-center justify-between gap-4">
      <p class="text-muted">{{ t('files.sizeHint') }}</p>
      <AppButton variant="primary" @click="startUpload()">{{ t('files.upload') }}</AppButton>
    </div>

    <section v-for="cat in regular" :key="cat.id" class="space-y-2">
      <div class="flex flex-wrap items-center gap-3">
        <h3 class="grow text-lg font-bold"><bdi>{{ cat.name }}</bdi></h3>
        <span v-if="cat.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
        <AppButton v-if="cat.canUpload" @click="startUpload(cat.id)">{{ t('files.upload') }}</AppButton>
      </div>
      <p v-if="!cat.files.length" class="text-sm text-muted">{{ t('files.folderEmpty') }}</p>
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="f in cat.files" :key="f.id" class="flex flex-wrap items-center gap-3 py-2">
          <div class="min-w-0 grow wrap-anywhere">
            <a :href="downloadUrl(f.id)" download class="font-bold underline hover:text-accent"><bdi>{{ f.name }}</bdi></a>
            <p class="text-sm text-muted">
              {{ formatBytes(f.size) }} · {{ showTime(f.createdAt) }}
              <template v-if="f.createdBy"> · <bdi>{{ f.createdBy }}</bdi></template>
            </p>
          </div>
          <span v-if="f.shareWithEmployee" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('files.shared') }}</span>
          <a :href="downloadUrl(f.id)" download :aria-label="t('files.downloadNamed', { name: f.name })" class="inline-flex min-h-11 items-center rounded border border-rule px-3 text-sm font-bold hover:border-current">{{ t('files.download') }}</a>
          <IconButton v-if="f.canEdit" icon="edit" :label="t('files.editNamed', { name: f.name })" @click="editFile(f)" />
          <IconButton v-if="f.canEdit" icon="trash" :label="t('files.deleteNamed', { name: f.name })" @click="removeFile(f)" />
        </li>
      </ul>
    </section>

    <section v-if="medical.length" class="space-y-4 rounded border-2 border-accent/50 p-4" :aria-label="t('files.medicalSection')">
      <div>
        <h3 class="text-lg font-bold">{{ t('files.medicalSection') }}</h3>
        <p class="text-sm text-muted">{{ t('files.medicalHint') }}</p>
      </div>
      <div v-for="cat in medical" :key="cat.id" class="space-y-2">
        <div class="flex flex-wrap items-center gap-3">
          <h4 class="grow font-bold"><bdi>{{ cat.name }}</bdi></h4>
          <span v-if="cat.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('lists.archived') }}</span>
          <AppButton v-if="cat.canUpload" @click="startUpload(cat.id)">{{ t('files.upload') }}</AppButton>
        </div>
        <p v-if="!cat.files.length" class="text-sm text-muted">{{ t('files.folderEmpty') }}</p>
        <ul v-else class="divide-y divide-hair border-y border-hair">
          <li v-for="f in cat.files" :key="f.id" class="flex flex-wrap items-center gap-3 py-2">
            <div class="min-w-0 grow wrap-anywhere">
              <a :href="downloadUrl(f.id)" download class="font-bold underline hover:text-accent"><bdi>{{ f.name }}</bdi></a>
              <p class="text-sm text-muted">
                {{ formatBytes(f.size) }} · {{ showTime(f.createdAt) }}
                <template v-if="f.createdBy"> · <bdi>{{ f.createdBy }}</bdi></template>
              </p>
            </div>
            <span v-if="f.shareWithEmployee" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('files.shared') }}</span>
            <a :href="downloadUrl(f.id)" download :aria-label="t('files.downloadNamed', { name: f.name })" class="inline-flex min-h-11 items-center rounded border border-rule px-3 text-sm font-bold hover:border-current">{{ t('files.download') }}</a>
            <IconButton v-if="f.canEdit" icon="edit" :label="t('files.editNamed', { name: f.name })" @click="editFile(f)" />
            <IconButton v-if="f.canEdit" icon="trash" :label="t('files.deleteNamed', { name: f.name })" @click="removeFile(f)" />
          </li>
        </ul>
      </div>
    </section>

    <UploadFileDialog v-if="canUploadAny" v-model:open="uploading" :employee="employee" :categories="categories" :default-category="defaultCat" @saved="load" />
    <EditFileDialog v-if="selected" v-model:open="editing" :employee="employee" :file="selected" :categories="categories" @saved="load" />
    <RemoveDialog
      v-if="selected"
      v-model:open="removing"
      :title="t('files.deleteNamed', { name: selected.name })"
      :text="t('files.deleteText')"
      :remove="() => api.DELETE('/api/serenehr/1/employees/{id}/files/{fileId}', { params: { path: { id: employee, fileId: selected!.id } } })"
      @removed="load"
    />
  </div>
</template>
