import type { Schemas } from '../api/client'
import { choiceName, showDate } from '../people/fields'
import { showWeek } from '../people/week'

export type Choices = Schemas['ReportChoices']
export type Field = Schemas['ReportField']
export type Test = 'any' | 'between' | 'contains' | 'given' | 'missing'

/** A filter as the form has it: with every kind of test, of which one counts. */
export interface FilterDraft { key: number; field: string; test: Test; any: string[]; from: string; to: string; contains: string }

/** The tests that fit a field, the most useful one first. */
export function testsFor(field?: Field): Test[] {
  const own: Test[] = field?.type === 'list' || field?.type === 'multilist' || field?.type === 'checkbox' ? ['any'] : field?.type === 'date' ? ['between'] : field?.type === 'money' || field?.type === 'dollar' || field?.type === 'week' ? [] : ['contains']
  return [...own, 'given', 'missing']
}

let last = 0
export const newFilter = (): FilterDraft => ({ key: ++last, field: '', test: 'contains', any: [], from: '', to: '', contains: '' })

export function toDraft(filter: Schemas['ReportFilter']): FilterDraft {
  const test = filter.any?.length ? 'any' : filter.contains ? 'contains' : filter.given === true ? 'given' : filter.given === false ? 'missing' : 'between'
  return { ...newFilter(), field: filter.field, test, any: filter.any ?? [], from: filter.from ?? '', to: filter.to ?? '', contains: filter.contains ?? '' }
}

export const complete = (f: FilterDraft) =>
  !!f.field && (f.test === 'any' ? f.any.length > 0 : f.test === 'contains' ? !!f.contains.trim() : f.test === 'between' ? !!(f.from || f.to) : true)

export function toFilter(f: FilterDraft): Schemas['ReportFilter'] {
  switch (f.test) {
    case 'any': return { field: f.field, any: f.any }
    case 'contains': return { field: f.field, contains: f.contains.trim() }
    case 'between': return { field: f.field, ...(f.from && { from: f.from }), ...(f.to && { to: f.to }) }
    default: return { field: f.field, given: f.test === 'given' }
  }
}

/** A value in a list, as people read it. */
export const showCell = (t: (key: string) => string, type: string, value: string) =>
  type === 'week' ? showWeek(value) : type === 'date' ? showDate(value) : type === 'list' ? choiceName(t, value) : type === 'checkbox' ? (value === 'true' ? t('customFields.yes') : value === 'false' ? t('customFields.no') : value) : type === 'percentage' ? `${value}%` : value
