import type { Schemas } from '../api/client'

export type Member = Schemas['ReviewMember']
export type Round = Schemas['ReviewRoundDetails']
export type Question = Schemas['ReviewQuestion']
export type Level = Schemas['ReviewLevel']
export type Do = Schemas['ReviewDecision']['do']
/** A message key with what goes into it. */
export type Words = [key: string, values: Record<string, string>]

/** Why the server refused something, such as "changed". */
export const reasonOf = (error: unknown) => (error as { error?: { fields?: Record<string, string> } } | undefined)?.error?.fields?.reason ?? ''

/** Whether the person and the manager have anything to write. */
export const asks = (form: { questions: Question[]; overall: boolean }) => ({
  self: form.questions.some((q) => q.asks !== 'manager'),
  manager: form.overall || form.questions.some((q) => q.asks !== 'self'),
})

export const writerOf = (m: Member) => m.duties.find((d) => d.kind === 'manager')

/** What happened to a person about whom somebody has to decide. */
export const sentencesFor = (m: Member): Words[] => m.asks.map((ask): Words => {
  const manager = m.manager?.name ?? ''
  if (ask === 'newManager') return ['reviewAsk.newManager', { manager, writer: writerOf(m)?.writer?.name ?? '' }]
  if (ask === 'noWriter') return m.manager ? ['reviewAsk.managerCant', { manager }] : ['reviewAsk.noManager', {}]
  if (ask === 'writerGone') return m.gone ? ['reviewAsk.writerGone', { writer: m.gone.name }] : ['reviewAsk.writerDeleted', {}]
  return [`reviewAsk.${ask}`, {}]
})

const order: Do[] = ['keep', 'give', 'add', 'goOn', 'choose', 'selfOnly', 'managerOnly', 'takeOut', 'leaveOut']
const answers: Record<Schemas['ReviewAsk'], Do[]> = {
  noAccount: ['managerOnly', 'takeOut'], noWriter: ['choose', 'selfOnly', 'takeOut'], writerGone: ['give', 'choose', 'selfOnly'], newManager: ['keep', 'give'],
  nothing: ['choose', 'takeOut'], joined: ['add', 'leaveOut'], returned: ['goOn', 'takeOut'],
}

/** What can be decided about a person, as buttons. `form` says who is asked anything. */
export function choicesFor(m: Member, form: { self: boolean; manager: boolean }): { do: Do; label: Words }[] {
  const wanted = new Set(m.asks.flatMap((ask) => answers[ask]))
  if (!form.manager) for (const one of ['choose', 'managerOnly'] as const) wanted.delete(one)
  if (!form.self || m.asks.includes('noAccount')) wanted.delete('selfOnly')
  if (m.asks.includes('noWriter')) wanted.delete('managerOnly')
  if (!m.manager || !m.managerCanWrite) wanted.delete('give')
  const names: Partial<Record<Do, string>> = { keep: writerOf(m)?.writer?.name ?? '', give: m.manager?.name ?? '' }
  return order.filter((one) => wanted.has(one)).map((one): { do: Do; label: Words } => ({ do: one, label: [`reviewDo.${one}`, one in names ? { name: names[one]! } : {}] }))
}

/** A list with one thing moved up (-1) or down (1). */
export function moved<T>(all: readonly T[], at: number, by: -1 | 1): T[] {
  const list = [...all]
  if (at + by < 0 || at + by >= list.length) return list
  list.splice(at + by, 0, ...list.splice(at, 1))
  return list
}

/** A round at the start of a year is about the last one. */
export function suggestedDays(today: string) {
  const year = Number(today.slice(0, 4))
  const after = (days: number) => new Date(Date.parse(`${today}T00:00:00Z`) + days * 86_400_000).toISOString().slice(0, 10)
  return today.slice(5, 7) < '04'
    ? { starts: `${year - 1}-01-01`, ends: `${year - 1}-12-31`, selfDue: after(14), managerDue: after(28) }
    : { starts: `${year}-01-01`, ends: `${year}-12-31`, selfDue: `${year + 1}-01-15`, managerDue: `${year + 1}-01-29` }
}

/** The questions and levels of a company's first round, in the language of whoever makes it. */
export const suggested = (t: (key: string) => string): { questions: Question[]; levels: Level[] } => ({
  questions: [
    { text: t('reviewSuggested.well'), explanation: '', required: true, asks: 'both', kind: 'text' },
    { text: t('reviewSuggested.hard'), explanation: '', required: true, asks: 'both', kind: 'text' },
    { text: t('reviewSuggested.next'), explanation: '', required: true, asks: 'both', kind: 'text' },
    { text: t('reviewSuggested.help'), explanation: '', required: false, asks: 'self', kind: 'text' },
  ],
  levels: ['below', 'meets', 'above'].map((one) => ({ name: t(`reviewSuggested.${one}`), explanation: '' })),
})
