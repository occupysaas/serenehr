import { i18n } from '../i18n'
import { showDate } from '../people/fields'

export type Units = 'hours' | 'days'

/** An amount such as 12.50 as people write it: 12.5 days. */
export function showAmount(amount: string, units: Units, signed = false) {
  return new Intl.NumberFormat(i18n.global.locale.value, {
    style: 'unit', unit: units === 'days' ? 'day' : 'hour', unitDisplay: 'long', maximumFractionDigits: 4, signDisplay: signed ? 'exceptZero' : 'auto',
  }).format(Number(amount))
}

/** Reads what someone typed, also with a decimal comma. Empty text is something wrong. */
export function readAmount(text: string) {
  const amount = text.trim().replace(',', '.').replace('−', '-').replace(/^\+/, '')
  return /^-?\d{1,5}(\.\d{1,4})?$/.test(amount) && Number(amount) !== 0 ? amount : ''
}

/** Reads how far below zero a balance may go: 0 or more. Empty text is something wrong. */
export function readBelow(text: string) {
  if (/^\s*0+([.,]0+)?\s*$/.test(text)) return '0'
  const amount = readAmount(text)
  return amount.startsWith('-') ? '' : amount
}

/** Reads what a day takes: from 0 to all of it. Empty text is something wrong. */
export function readPart(text: string, most: string) {
  const amount = readBelow(text)
  return amount !== '' && Number(amount) <= Number(most) ? amount : ''
}

/** An amount for a field, with the decimal sign of the language. */
export const writePart = (amount: string) => new Intl.NumberFormat(i18n.global.locale.value, { useGrouping: false, maximumFractionDigits: 4 }).format(Number(amount))

/** A day with its weekday: Mon, Jun 7. */
export const showDay = (day: string) => new Intl.DateTimeFormat(i18n.global.locale.value, { weekday: 'short', month: 'short', day: 'numeric', timeZone: 'UTC' }).format(new Date(`${day}T00:00:00Z`))

/** From one day to another, or only the one. */
export const showRange = (t: (key: string, named: Record<string, string>) => string, start: string, end: string) =>
  start === end ? showDate(start) : t('holidays.range', { from: showDate(start), to: showDate(end) })

/** Names of whom one is enough: Rosa or Omar. */
export const anyOf = (names: string[]) => new Intl.ListFormat(i18n.global.locale.value, { type: 'disjunction' }).format(names)

/** Every date from one to another. */
export function datesBetween(start: string, end: string) {
  const dates: string[] = []
  for (let at = Date.parse(start); at <= Date.parse(end); at += 86_400_000) dates.push(new Date(at).toISOString().slice(0, 10))
  return dates
}
