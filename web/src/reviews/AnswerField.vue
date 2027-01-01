<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { controlClass } from '../ui/field'
import { longAnswer, lengthOf, type Level } from './reviews'

// One question with its answer: a text, or with `levels` a level of the scale. `locked` keeps
// what was typed where it can be read and copied, and `final` shows it without a form.
const props = defineProps<{ id: string; label: string; explanation?: string; optional?: boolean; levels?: Level[]; locked?: boolean; final?: boolean; missing?: boolean }>()
const text = defineModel<string>('text', { default: '' })
const level = defineModel<number | null>('level', { default: null })
const { t, n } = useI18n()
const own = useId()
const length = computed(() => lengthOf(text.value))
const tooLong = computed(() => length.value > longAnswer)
const counted = computed(() => length.value >= longAnswer - 1000)
const describedBy = computed(() => [props.explanation && `${own}-more`, counted.value && `${own}-length`, props.missing && `${own}-missing`].filter(Boolean).join(' ') || undefined)
const nothing = { name: '', explanation: '' }
const choices = computed(() => [...(props.levels ?? []).map((l, i) => ({ ...l, value: i as number | null })), ...(props.optional ? [{ ...nothing, value: null }] : [])])
</script>

<template>
  <div v-if="final" class="min-w-0 wrap-anywhere">
    <h2 class="text-base font-bold tracking-normal normal-case"><bdi>{{ label }}</bdi></h2>
    <p v-if="levels ? level === null : !text" class="text-muted">{{ t('reviewWrite.noAnswer') }}</p>
    <p v-else-if="levels"><bdi>{{ levels[level!]?.name }}</bdi></p>
    <p v-else dir="auto" class="whitespace-pre-line">{{ text }}</p>
  </div>
  <fieldset v-else-if="levels" class="min-w-0 wrap-anywhere" :aria-describedby="describedBy">
    <legend class="font-bold"><bdi>{{ label }}</bdi> <span v-if="optional" class="font-normal text-muted">({{ t('reviews.optional') }})</span></legend>
    <p v-if="explanation" :id="`${own}-more`" dir="auto" class="whitespace-pre-line text-muted">{{ explanation }}</p>
    <div class="mt-2 grid gap-1">
      <label v-for="(one, i) in choices" :key="i" class="flex min-h-11 items-start gap-3 rounded px-2 py-2.5" :class="locked ? '' : 'cursor-pointer hover:bg-tag'">
        <input :id="i ? undefined : id" v-model="level" type="radio" :name="own" :value="one.value" :disabled="locked" class="mt-0.5 size-5 shrink-0 scroll-mb-32 accent-accent">
        <span class="min-w-0"><bdi>{{ one.value === null ? t('reviewWrite.noAnswer') : one.name }}</bdi><span v-if="one.explanation" dir="auto" class="block text-sm text-muted">{{ one.explanation }}</span></span>
      </label>
    </div>
    <p v-if="missing" :id="`${own}-missing`" class="text-sm font-bold text-accent">{{ t('reviewWrite.missingOne') }}</p>
  </fieldset>
  <div v-else class="min-w-0 wrap-anywhere">
    <label :for="id" class="font-bold"><bdi>{{ label }}</bdi> <span v-if="optional" class="font-normal text-muted">({{ t('reviews.optional') }})</span></label>
    <p v-if="explanation" :id="`${own}-more`" dir="auto" class="whitespace-pre-line text-muted">{{ explanation }}</p>
    <textarea
      :id="id"
      v-model="text"
      rows="5"
      dir="auto"
      :readonly="locked"
      :aria-describedby="describedBy"
      :aria-invalid="tooLong || missing || undefined"
      :class="[controlClass, tooLong || missing ? 'border-accent' : 'border-rule']"
      class="mt-2 field-sizing-content scroll-mb-32 h-auto min-h-32 resize-y py-2"
    />
    <div class="text-sm">
      <p v-if="counted" :id="`${own}-length`" :class="tooLong ? 'font-bold text-accent' : 'text-muted'">{{ t(tooLong ? 'reviewWrite.tooLong' : 'reviewWrite.length', { n: n(length), most: n(longAnswer) }) }}</p>
      <p v-if="missing" :id="`${own}-missing`" class="font-bold text-accent">{{ t('reviewWrite.missingOne') }}</p>
    </div>
  </div>
</template>
