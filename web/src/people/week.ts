import { i18n } from '../i18n'

/** What most companies work, to start with. */
export const usualWeek = '8,8,8,8,8,0,0'

// The 1st of January 2024 was a Monday.
const day = (index: number, weekday: 'long' | 'short') => new Intl.DateTimeFormat(i18n.global.locale.value, { weekday, timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + index)))
export const dayNames = () => Array.from({ length: 7 }, (_, i) => day(i, 'long'))

/** Hours from Monday to Sunday, such as 8,8,8,8,8,0,0, as people read them. */
export function showWeek(hours: string) {
  const format = new Intl.NumberFormat(i18n.global.locale.value)
  const all = hours.split(',').map(Number)
  const worked = all.flatMap((h, i) => (h ? [`${day(i, 'short')} ${format.format(h)}`] : []))
  const total = i18n.global.t('week.hours', { n: format.format(Math.round(all.reduce((a, b) => a + b, 0) * 100) / 100) })
  return worked.length ? `${worked.join(', ')} (${total})` : total
}

export const validWeek = (hours: string) => hours.split(',').length === 7 && hours.split(',').every((h) => /^\d{1,2}(\.\d{1,2})?$/.test(h.trim()) && Number(h) <= 24)
