import type { Schemas } from '../api/client'
import { showDate } from '../people/fields'

export type Person = Schemas['RecordsPerson']
export type Standing = Schemas['RecordStanding']
type T = (key: string, named?: Record<string, unknown>, n?: number) => string

/** The names of categories of files, by kind, such as file:3. */
export type Names = Record<string, string>
export const namesIn = (rules?: Schemas['RecordRules']): Names => Object.fromEntries((rules?.periods ?? []).flatMap((p) => (p.name ? [[p.kind, p.name]] : [])))

export function kindName(t: T, kind: string, names: Names) {
  const id = /^file:(\d+)$/.exec(kind)?.[1]
  return id ? t('recordKind.file', { name: names[kind] ?? `#${id}` }) : t(`recordKind.${kind}`)
}

/** A period, in years if it can be. */
export function months(t: T, n: number) {
  if (!n) return t('records.noTime')
  return n % 12 ? t('records.months', { n }, n) : t('records.years', { n: n / 12 }, n / 12)
}

const plain = (text: string) => text.trim().toLocaleLowerCase('und')
/** Whether somebody typed the name, as the server compares it. */
export const sameName = (typed: string, name: string) => !!plain(typed) && plain(typed) === plain(name)

/** The address of a rule such as 29 CFR 516.5(b). */
export function sourceLink(rule: string) {
  const [, title, section] = /^(\d+) CFR ([^(]+)/.exec(rule) ?? []
  return `https://www.ecfr.gov/current/title-${title}/section-${section}`
}

/** Whether a kind can be deleted now. `asked` is for what the person asked to delete. */
export function mayChoose(s: Standing, p: Person, asked = false) {
  if (!s.count || p.redacted || p.held || !p.confirmed) return false
  if (!p.left) return asked && s.kind === 'voluntary'
  return s.isDue || (asked && s.over) || p.settings.early
}

/** Whether deleting it needs a reason, because its time isn't over. */
export const needsReason = (s: Standing, asked: boolean) => !s.isDue && !(asked && (s.over || s.kind === 'voluntary'))

/** How it is with a kind: until when it stays and why. */
export function standingText(t: T, s: Standing, p: Person) {
  if (!s.count && s.kept) return t('records.factsStay')
  if (!p.left) return t(s.kind === 'voluntary' ? 'records.ifAsked' : 'records.needed')
  if (!s.due) return ''
  if (s.isDue) return t('records.dueSince', { day: showDate(s.due) })
  if (s.over) return t('records.over', { day: showDate(s.due) })
  return t('records.required', { required: showDate(s.required), day: showDate(s.due) })
}

/** Why the server refused something, such as "changed". */
export const reasonOf = (reply: unknown) => (reply as { error?: { error?: { fields?: Record<string, string> } } } | undefined)?.error?.error?.fields?.reason ?? ''

const keeping: Record<string, string> = { held: 'keeping.held', required: 'keeping.required', rules: 'keeping.rules', redacted: 'keeping.redacted' }
/** Whether an ordinary page can't change something because of the rules for keeping records. */
export const isKept = (reply: unknown) => reasonOf(reply) in keeping
/** Why an ordinary page couldn't save or delete something. */
export const keepingText = (t: T, reply: unknown) => t(keeping[reasonOf(reply)] ?? 'error.connection')

const refusals = ['changed', 'rules', 'held', 'here', 'required', 'kept', 'profile', 'passOn', 'yourself']
/** Why the page for deleting couldn't. */
export const refusedText = (t: T, reply: unknown) => (refusals.includes(reasonOf(reply)) ? t(`recordsRefused.${reasonOf(reply)}`) : t('error.connection'))
