<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { navigation } from '../router'
import { useSessionStore } from '../stores/session'
const { t } = useI18n()
const session = useSessionStore()
const pages = computed(() => navigation.filter((page) => (!page.meta.administrators || session.user?.administrator) && (!page.meta.permission || session.can(page.meta.permission)) && (!page.meta.others || session.access?.reports) && (!page.meta.jobs || session.access?.jobs) && (!page.meta.reviews || session.access?.reviews)))
</script>

<template>
  <ul class="grid gap-1">
    <li v-for="page in pages" :key="page.path">
      <RouterLink
        :to="page.path"
        class="flex min-h-11 items-center border-s-4 border-transparent px-4 font-bold hover:bg-tag focus-visible:-outline-offset-3 aria-[current=page]:border-selected-rule aria-[current=page]:bg-selected aria-[current=page]:text-selected-ink"
      >
        <template v-if="page.meta.count && session.waiting">
          <span class="sr-only">{{ t('waiting.menu', { page: t(page.meta.title), n: session.waiting }) }}</span>
          <span aria-hidden="true" class="flex grow items-center gap-2">{{ t(page.meta.title) }}<span class="ms-auto min-w-6 rounded bg-accent px-1.5 text-center text-sm leading-6 text-accent-ink">{{ session.waiting }}</span></span>
        </template>
        <template v-else>{{ t(page.meta.title) }}</template>
      </RouterLink>
    </li>
  </ul>
</template>
