import type { Schemas } from '../api/client'
import { fieldLabel, showValue, tableLabel } from '../people/fields'

export type Columns = Schemas['ImportColumns']
/** What can be matched. An import from an account has tables too. */
export type Info = Columns & { tables?: { name: string; label?: string }[] }
export type Target = Columns['fields'][number]
export type Result = Schemas['ImportResult']
export type Problem = Schemas['ImportProblem']
export type Unclear = Result['unclear'][number]
export type Values = NonNullable<Schemas['ImportChoices']['values']>
type T = (key: string, values?: Record<string, unknown>) => string

/** The fields that our own targets stand for. */
const known: Record<string, string> = { jobDate: 'jobInformationEffectiveDate', payDate: 'compensationEffectiveDate', statusDate: 'employmentStatusEffectiveDate', manager: 'supervisor' }
/** Two fields are only called "Comment". */
const tables: Record<string, string> = { compensationComment: 'compensation', employmentStatusComment: 'employmentStatus' }

/** What a column can be matched with, as people call it. */
export function targetLabel(t: T, fields: Target[], name: string) {
  const label = fieldLabel(t, { name: known[name] ?? name, label: fields.find((f) => f.name === name)?.label })
  return tables[name] ? `${tableLabel(t, { name: tables[name] })}: ${label}` : label
}

const dates = ['jobDate', 'payDate', 'statusDate']
/** A value in the preview. */
export const shown = (t: T, fields: Target[], name: string, value: string | null) =>
  showValue(t, dates.includes(name) ? 'date' : fields.find((f) => f.name === name)?.type ?? 'text', value)

/** What is wrong with a line. */
export const problemText = (t: T, fields: Target[], p: Problem) =>
  t('imports.about', { field: targetLabel(t, fields, p.field), problem: t(`importProblem.${p.code}`, { value: p.value }) })
