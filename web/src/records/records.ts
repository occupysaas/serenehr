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

const keeping: Record<string, string> = { stays: 'keeping.stays', required: 'keeping.required', rules: 'keeping.rules', redacted: 'keeping.redacted' }
/** Whether an ordinary page can't change something because of the rules for keeping records. */
export const isKept = (reply: unknown) => reasonOf(reply) in keeping
/** Why an ordinary page couldn't save or delete something. */
export const keepingText = (t: T, reply: unknown) => t(keeping[reasonOf(reply)] ?? 'error.connection')

const refusals = ['changed', 'rules', 'held', 'here', 'required', 'kept', 'profile', 'passOn', 'yourself']
/** Why the page for deleting couldn't. */
export const refusedText = (t: T, reply: unknown) => (refusals.includes(reasonOf(reply)) ? t(`recordsRefused.${reasonOf(reply)}`) : t('error.connection'))

const sources: Record<string, string> = {
  employees: 'log.subject.employee', photos: 'log.subject.photo', goals: 'log.subject.goal', goal_milestones: 'log.subject.goalMilestone', goal_shares: 'log.subject.goalShare', goal_comments: 'log.subject.goalComment',
  review_papers: 'log.subject.reviewPaper', custom_field_values: 'log.subject.customField', custom_table_rows: 'log.subject.customTable', time_off_requests: 'log.subject.timeOffRequest', time_off_request_days: 'log.subject.timeOffRequest',
  time_off_entries: 'log.subject.timeOffEntry', time_off_assignments: 'log.subject.timeOffAssignment', approvals: 'log.subject.approval', approval_decisions: 'log.subject.approval', change_requests: 'log.subject.changeRequest',
  pay_rows: 'table.compensation', job_rows: 'table.jobInfo', week_rows: 'table.workWeek', status_rows: 'table.employmentStatus', stand_ins: 'log.subject.standIn', employee_files: 'log.subject.employeeFile',
}
/** The name of what an earlier version is of. */
export const sourceKey = (source: string) => sources[source] ?? 'log.subject.records'

/** The request for deletion that is open, if there is one. */
export const deletionAsked = (p: Person) => p.requests.find((q) => q.deletion && !q.closed)

/** What somebody asked for. */
export const askedFor = (q: Schemas['RecordsRequest']) => (q.copy && q.deletion ? 'recordsRequest.both' : q.copy ? 'recordsRequest.onlyCopy' : 'recordsRequest.onlyDeletion')

/** The day it is here. */
export const today = () => new Intl.DateTimeFormat('en-CA', { year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
