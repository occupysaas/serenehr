<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'

// What the company allows, for administrators.
const props = defineProps<{ settings: Schemas['AwaySettings'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const everyone = ref(false)
const feeds = ref(false)
watch(open, (shown) => {
  if (shown) [everyone.value, feeds.value] = [props.settings.everyone, props.settings.feeds]
}, { immediate: true })
const dirty = computed(() => everyone.value !== props.settings.everyone || feeds.value !== props.settings.feeds)
const save = () => api.PUT('/api/serenehr/1/away/settings', { body: { everyone: everyone.value, feeds: feeds.value } })
</script>

<template>
  <FormDialog v-model:open="open" :title="t('away.settingsTitle')" :dirty="dirty" :save="save" @saved="emit('saved')">
    <CheckBox v-model="everyone" :label="t('away.allowEveryone')" :hint="t('away.allowEveryoneHint')" />
    <CheckBox v-model="feeds" :label="t('away.allowFeeds')" :hint="t('away.allowFeedsHint')" />
    <div role="status"><p v-if="settings.feeds && !feeds" class="font-bold text-accent">{{ t('away.feedsEnd') }}</p></div>
  </FormDialog>
</template>
