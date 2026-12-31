<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import RuleDialog from './RuleDialog.vue'
import { approverName, choices } from './rules'

// Who approves each kind of request.
const { t } = useI18n()
const data = ref<Schemas['ApprovalRules']>()
const failed = ref(false)
async function load() {
  failed.value = false
  const reply = await api.GET('/api/serenehr/1/approval-rules').catch(() => undefined)
  if (reply?.data) data.value = reply.data
  else failed.value = true
}
void load()
const editing = ref(false)
const rule = ref<Schemas['ApprovalRule']>()
function edit(one: Schemas['ApprovalRule']) {
  rule.value = one
  editing.value = true
}
</script>

<template>
  <section>
    <h2 class="mb-2 text-lg">{{ t('approvals.rules') }}</h2>
    <p class="mb-4 max-w-prose text-muted">{{ t('approvals.text') }}</p>
    <EmptyState v-if="failed" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!data" />
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="r in data.rules" :key="r.kind" class="flex items-start gap-4 py-3">
        <div class="min-w-0 grow wrap-anywhere">
          <h3 class="font-bold">{{ t(`approvalKind.${r.kind}`) }}</h3>
          <ol>
            <li v-for="(step, i) in r.steps" :key="i">
              <span class="text-muted">{{ t('approvals.step', { n: i + 1 }) }}<template v-if="step.approvers.length > 1"> · {{ t(step.all ? 'approvals.all' : 'approvals.any') }}</template></span>
              <ul class="ps-4"><li v-for="a in step.approvers" :key="a.kind + a.id"><bdi>{{ approverName(t, choices(t, data), a) }}</bdi></li></ul>
            </li>
          </ol>
        </div>
        <AppButton :aria-label="t('people.editGroup', { group: t(`approvalKind.${r.kind}`) })" @click="edit(r)">{{ t('action.edit') }}</AppButton>
      </li>
    </ul>
    <RuleDialog v-if="data && rule" v-model:open="editing" :rule="rule" :options="choices(t, data)" @saved="load" />
  </section>
</template>
