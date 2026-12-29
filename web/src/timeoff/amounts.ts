import { i18n } from '../i18n'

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
