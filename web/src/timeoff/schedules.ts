import type { Schemas } from '../api/client'
import { readAmount, readBelow, showAmount, writePart, type Units } from './amounts'

export type Schedule = Schemas['TimeOffSchedule']
export const periods = ['day', 'week', 'twoWeeks', 'halfMonth', 'month', 'quarter', 'halfYear', 'year', 'anniversary', 'hour'] as const
export const lengths = ['days', 'weeks', 'months', 'years'] as const

/** A level as text in fields. Empty limits are none. */
export interface LevelForm { after: string; unit: string; amount: string; perHours: string; most: string; carry: string }
/** A schedule as fields have it. */
export interface ScheduleForm {
  every: string; anchor: string; early: boolean; nextPeriod: boolean; fullFirst: boolean; month: string; day: string; reset: boolean; levels: LevelForm[]
}

export const newLevel = (): LevelForm => ({ after: '0', unit: 'days', amount: '', perHours: '30', most: '', carry: '' })

/** The Monday of this week, or of the week of a day. */
function monday(day = new Date()) {
  const at = new Date(Date.UTC(day.getFullYear(), day.getMonth(), day.getDate()))
  at.setUTCDate(at.getUTCDate() - ((at.getUTCDay() + 6) % 7))
  return at.toISOString().slice(0, 10)
}

export function toForm(s?: Schedule | null): ScheduleForm {
  const [month, day] = (s?.carryOver ?? '01-01').split('-') as [string, string]
  const text = (amount?: string) => (amount === undefined ? '' : writePart(amount))
  return {
    every: s?.every ?? 'month', anchor: s?.anchor || monday(), early: !!s?.early, nextPeriod: !!s?.nextPeriod, fullFirst: !!s?.fullFirst, month, day: String(Number(day)), reset: !!s?.reset,
    levels: s?.levels.map((l) => ({ after: String(l.after), unit: l.unit, amount: text(l.amount), perHours: text(l.perHours ?? '30'), most: text(l.most), carry: text(l.carry) })) ?? [newLevel()],
  }
}

export type Wrong = 'number' | 'above' | 'whole' | 'same' | 'day' | 'monday'

/** Reads the fields. What is wrong is by field, such as `1.amount`. */
export function readSchedule(form: ScheduleForm) {
  const wrong: Record<string, Wrong> = {}
  const byHours = form.every === 'hour'
  const day = Number(form.day)
  // February 29 isn't in every year.
  if (!/^\d{1,2}$/.test(form.day.trim()) || new Date(Date.UTC(2001, Number(form.month) - 1, day)).getUTCDate() !== day || day < 1) wrong.day = 'day'
  if (form.every === 'twoWeeks' && (!form.anchor || new Date(form.anchor).getUTCDay() !== 1)) wrong.anchor = 'monday'
  const limit = (text: string, field: string) => {
    if (!text.trim()) return undefined
    const amount = readBelow(text)
    if (!amount) wrong[field] = 'number'
    return amount
  }
  const seen = new Set<string>()
  const levels = form.levels.map((l, i) => {
    const amount = readBelow(l.amount)
    if (!amount) wrong[`${i}.amount`] = 'number'
    const perHours = readAmount(l.perHours)
    if (byHours && (!perHours || perHours.startsWith('-'))) wrong[`${i}.perHours`] = 'above'
    const after = Number(l.after)
    const start = after ? `${after} ${l.unit}` : '0'
    if (!/^\d{1,5}$/.test(l.after.trim())) wrong[`${i}.after`] = 'whole'
    else if (seen.has(start)) wrong[`${i}.after`] = 'same'
    seen.add(start)
    return { after, unit: l.unit as 'days', amount, ...(byHours ? { perHours } : {}), most: limit(l.most, `${i}.most`), carry: limit(l.carry, `${i}.carry`) }
  })
  const schedule: Schedule = {
    every: form.every as Schedule['every'], ...(form.every === 'twoWeeks' ? { anchor: form.anchor } : {}), early: form.early && !byHours, nextPeriod: form.nextPeriod, fullFirst: form.fullFirst,
    carryOver: `${form.month}-${String(day).padStart(2, '0')}`, reset: form.reset, levels,
  }
  return { schedule: Object.keys(wrong).length ? undefined : schedule, wrong }
}

type Translate = (key: string, named: Record<string, unknown>, plural?: number) => string

/** A schedule in a line: 1.25 days each month · At most 5 days carry over · 2 levels. */
export function describe(t: Translate, s: Schedule, units: Units) {
  const first = s.levels[0]!
  const parts = [t(`every.${s.every}`, { amount: showAmount(first.amount, units), hours: showAmount(first.perHours ?? '0', 'hours') })]
  if (first.carry !== undefined) parts.push(t('accrual.carries', { amount: showAmount(first.carry, units) }))
  if (s.levels.length > 1) parts.push(t('accrual.levels', { n: s.levels.length }, s.levels.length))
  return parts.join(' · ')
}
