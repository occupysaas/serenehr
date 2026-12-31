import type { Schemas } from '../api/client'
import { i18n } from '../i18n'

export type ProfileField = Schemas['ProfileField']

/** A day like 2026-12-31 as people write it. */
export const showDate = (day: string) => new Intl.DateTimeFormat(i18n.global.locale.value, { dateStyle: 'medium', timeZone: 'UTC' }).format(new Date(`${day}T00:00:00Z`))

/** A moment, with the time of day. */
export const showTime = (at: string) => new Intl.DateTimeFormat(i18n.global.locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(at))

/** The name of a value from one of our own lists. Values that people made up stay. */
export function choiceName(t: (key: string) => string, value: string) {
  const key = `choice.${value.replace(/\W/g, '')}`
  return i18n.global.te(key, 'en') ? t(key) : value
}

/** Display label for a standard or custom field. */
export function fieldLabel(t: (key: string) => string, field: { name: string; label?: string }) {
  if (field.label) return field.label
  const key = `field.${field.name}`
  return i18n.global.te(key, 'en') ? t(key) : field.name
}

/** Display label for a standard or custom table. */
export function tableLabel(t: (key: string) => string, table: { name: string; label?: string }) {
  if (table.label) return table.label
  const key = `table.${table.name}`
  return i18n.global.te(key, 'en') ? t(key) : table.name
}

/** The value of a field as people read it. */
export function showValue(t: (key: string) => string, type: string, value: string | null) {
  if (!value) return t('people.noValue')
  if (type === 'date') return showDate(value)
  if (type === 'list') return choiceName(t, value)
  if (type === 'checkbox') return value === 'true' ? t('customFields.yes') : value === 'false' ? t('customFields.no') : value
  if (type === 'percentage') return `${value}%`
  return value
}

/** Says in the person's language why the server refused a value. */
export function problem(t: (key: string) => string, field: { name: string; type: string; required: boolean }, value: string) {
  if (field.required && !value.trim()) return t('wrong.required')
  if (field.type === 'email' && !/^\S+@\S+$/.test(value.trim())) return t('wrong.email')
  if (field.type === 'url') return t('wrong.url')
  if (field.type === 'date') return t('wrong.date')
  if (field.type === 'money' || field.type === 'dollar') return t('wrong.money')
  if (field.name === 'workEmail' || field.name === 'employeeNumber') return t('wrong.taken')
  return t('wrong.other')
}
