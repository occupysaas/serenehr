import type { Schemas } from '../../api/client'
import { fieldLabel, tableLabel } from '../../people/fields'
import type { Info } from '../imports'
import type { Plan, Snapshot } from './reading'

export type Layout = Pick<Snapshot, 'fields' | 'tables'>
export type Report = Schemas['AccountReport']
export type Choices = Schemas['AccountChoices']
export type TableChoice = Schemas['AccountTableChoice']
type T = (key: string, values?: Record<string, unknown>) => string

export const fieldTick = (key: string) => `field ${key}`
export const columnTick = (table: string, key: string) => `column ${table} ${key}`

/** Whether a name looks like the number of a document, which SereneHR doesn't keep encrypted. */
export const looksSecret = (name: string) =>
  /passport|licen[cs]e|social.?(security|insurance)|national.?(id|insurance)|\b(ssn|sin|nin|nino|cpf|rg|nif|nie|dni|bsn|pesel|siren|siret)\b|tax.?(id|number|file)|identity|\bid.?(card|number)|visa.?(number|no)|bank|iban|credit.?card|reisepass|ausweis|führerschein|steuer|sozialversicherung|passeport|permis|sécurité sociale|passaporte|identidade|habilitação|דרכון|תעודת זהות|רישיון|ת\.ז/i.test(name)

/** What is ticked at first: what goes into something that SereneHR has. */
export function firstTicks(report: Report): Set<string> {
  const { fields, tables } = report.suggested
  const ours = (to: string | undefined) => !!to && to !== 'new'
  const all = report.fields.filter((f) => !f.out && ours(fields[f.key])).map((f) => fieldTick(f.key))
  for (const t of report.tables) for (const c of t.columns) if (!t.out && !c.out && c.name !== 'date' && ours(tables[t.name]?.columns[c.key])) all.push(columnTick(t.name, c.key))
  return new Set(all)
}

/** What has to be read for what is ticked. The day of a row always comes along, and what is never
 * copied stays in the list so that the report can say so. */
export function planFor(site: string, layout: Layout, ticked: Set<string>): Plan {
  // Who left, and a table without rows, depend on these.
  const always = ['status', 'terminationDate']
  return {
    site,
    fields: layout.fields.filter((f) => f.never || always.includes(f.name) || ticked.has(fieldTick(f.key))),
    tables: layout.tables.filter((t) => t.never || t.columns.some((c) => ticked.has(columnTick(t.name, c.key))))
      .map((t) => ({ ...t, columns: t.columns.filter((c) => c.never || c.name === 'date' || ticked.has(columnTick(t.name, c.key))) })),
    known: Object.fromEntries(layout.tables.map((t) => [t.name, t.columns.map((c) => c.name)])),
  }
}

/** What the steps of a file's import need to know about fields, with those that this import makes. */
export function infoOf(t: T, report: Report, layout: Layout, made: Schemas['ImportResult']['made'] = []): Info {
  const { ours } = report
  const columns = layout.tables.flatMap((one) => one.columns.map((c) => [`new:${one.name}/${c.key}`, c] as const))
  const types = new Map<string, Layout['fields'][number]>([...layout.fields.map((f) => [`new:${f.key}`, f] as const), ...columns])
  const fields = [...ours.fields, ...ours.columns, ...made.map((m) => ({
    name: m.key, label: m.label, type: types.get(m.key)?.type === 'date' ? 'date' : 'text', options: (types.get(m.key)?.options ?? []).filter((o) => !o.archived).map((o) => o.name), own: true,
  }))]
  return { columns: [], suggestions: [], people: report.people, fields, canAdd: ours.canAdd, tables: [...ours.tables, ...made.map((m) => ({ name: m.key, label: m.label }))].map((o) => ({ name: o.name, label: tableLabel(t, o) })) }
}

export const ourLabel = (t: T, f: { name: string; label?: string }) => fieldLabel(t, f)
