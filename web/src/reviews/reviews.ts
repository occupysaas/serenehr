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
  if (ask === 'writerGone') return m.gone ? [m.goneBegun ? 'reviewAsk.writerGone' : 'reviewAsk.chosenGone', { writer: m.gone.name }] : ['reviewAsk.writerDeleted', {}]
  return [`reviewAsk.${ask}`, {}]
})

const order: Do[] = ['keep', 'give', 'add', 'goOn', 'choose', 'selfOnly', 'managerOnly', 'takeOut', 'leaveOut']
const answers: Record<Schemas['ReviewAsk'], Do[]> = {
  noAccount: ['managerOnly', 'takeOut'], noWriter: ['choose', 'selfOnly', 'takeOut'], writerGone: ['give', 'choose', 'selfOnly'], newManager: ['keep', 'give'],
  nothing: ['choose', 'takeOut'], joined: ['add', 'leaveOut'], returned: ['goOn', 'takeOut'],
}

/** Who is asked anything in a round, and whether it is about the viewer, who can't decide who
 * writes about them unless they are an administrator. */
type Form = { self: boolean; manager: boolean; own?: boolean }
const notOwn: Do[] = ['choose', 'follow', 'keep', 'give', 'selfOnly', 'managerOnly', 'both', 'moreTime']

/** What can be decided about a person, as buttons. */
export function choicesFor(m: Member, form: Form): { do: Do; label: Words }[] {
  const wanted = new Set(m.asks.flatMap((ask) => answers[ask]))
  if (!form.manager) for (const one of ['choose', 'managerOnly'] as const) wanted.delete(one)
  if (!form.self || m.asks.includes('noAccount')) wanted.delete('selfOnly')
  if (m.asks.includes('noWriter')) wanted.delete('managerOnly')
  if (!m.manager || !m.managerCanWrite) wanted.delete('give')
  if (form.own) for (const one of notOwn) wanted.delete(one)
  const names: Partial<Record<Do, string>> = { keep: writerOf(m)?.writer?.name ?? '', give: m.manager?.name ?? '' }
  return order.filter((one) => wanted.has(one)).map((one): { do: Do; label: Words } => ({ do: one, label: [`reviewDo.${one}`, one in names ? { name: names[one]! } : {}] }))
}

/** What else can be done about a person. What is done or open can't be changed anymore. */
export function menuFor(m: Member, form: Form): Do[] {
  const done = (kind: string) => m.duties.some((d) => d.kind === kind && d.state === 'done')
  const all: [Do, boolean][] = [
    ['moreTime', m.in && m.unfinished.length > 0],
    ['add', !m.in],
    ['choose', m.in && form.manager && !done('manager')],
    ['follow', m.in && m.chosen && !done('manager')],
    ['selfOnly', m.in && form.self && form.manager && m.managerReview && m.selfReview && !done('manager')],
    ['managerOnly', m.in && form.self && form.manager && m.managerReview && m.selfReview && !done('self')],
    ['both', m.in && form.self && form.manager && !(m.managerReview && m.selfReview)],
    ['takeOut', m.in],
  ]
  const shown = choicesFor(m, form).map((c) => c.do)
  return all.filter(([one, may]) => may && !shown.includes(one) && !((form.own || m.opened) && notOwn.includes(one))).map(([one]) => one)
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

/** As many characters as an answer may have. They are counted as the server does. */
export const longAnswer = 10_000
export const lengthOf = (text: string) => [...text].length

export const answerOf = (answer: Schemas['ReviewAnswer'], levels: Level[]) => answer.text || (answer.level === null ? '' : (levels[answer.level]?.name ?? ''))

/** What has to be answered before a paper can be final. `words` is for what has no question. */
export function lacking(paper: Schemas['ReviewPaper'], texts: Record<string, string>, levels: Record<string, number | null>): { key: string; label?: string; words?: string }[] {
  const empty = (key: string, scale: boolean) => (scale ? (levels[key] ?? null) === null : !texts[key]?.trim())
  if (paper.kind === 'note') return empty('note', false) ? [{ key: 'note', words: 'reviewWrite.note' }] : []
  const all = paper.questions.filter((q) => q.required && empty(q.id!, q.kind === 'scale')).map((q) => ({ key: q.id!, label: q.text }))
  if (paper.overall && empty('rating', true)) return [...all, { key: 'rating', words: 'reviews.overall' }]
  if (!all.length && !paper.overall && paper.questions.every((q) => empty(q.id!, q.kind === 'scale'))) return [{ key: paper.questions[0]?.id ?? '', words: 'reviewWrite.missingAny' }]
  return all
}

/** Message keys: who can read a paper and when, before it is final and after. */
export function finalText({ kind, otherFinal, opened }: Schemas['ReviewPaper']) {
  if (kind === 'note') return { before: 'reviewFinal.noteText', state: opened ? 'reviewFinal.open' : 'reviewFinal.noteDone' }
  // Without another side, or if that is final, nothing is waited for.
  return { before: `reviewFinal.${kind}${otherFinal === false ? 'Later' : 'Now'}`, state: opened ? 'reviewFinal.open' : `reviewFinal.${kind}Done` }
}

/** A message key for where the two texts about the viewer stand, or nothing. */
export function aboutState({ selfFinal, managerFinal, opened }: Pick<Schemas['ReviewAboutMe'], 'selfFinal' | 'managerFinal' | 'opened'>) {
  if (opened) return 'reviewAbout.open'
  return selfFinal ? 'reviewFinal.selfWaits' : managerFinal ? 'reviewAbout.waitsForYou' : ''
}

/** Where something that the viewer writes leads to: to both texts once they can read these. */
export function writePlace(one: { round: { id: string }; about: { id: string }; kind: Schemas['ReviewKind']; state: Schemas['ReviewProgress']; opened: boolean }) {
  const both = `/reviews/${one.round.id}/${one.about.id}`
  return one.opened && one.kind !== 'note' && one.state === 'done' ? both : `${both}/${one.kind}`
}

export interface Standing { kind: 'self' | 'manager'; late: boolean; due?: string; away?: string }
/** What is to know about each text that is still missing: whether it is late, a date of its own,
 * and how long its writer is away. */
export const standing = (m: Member, round: Pick<Round, 'selfDue' | 'managerDue'>): Standing[] => m.unfinished.map((kind): Standing => {
  const due = m[`${kind}Due`]
  const away = m.awayUntil[kind]
  return { kind, late: m.late.includes(kind), ...(due !== round[`${kind}Due`] && { due }), ...(away && { away }) }
}).filter((s) => s.late || s.due || s.away)

/** Message keys for what happens when a round goes on without the text that is missing. */
export function withoutText(m: Member, what: Do): string[] {
  const [other, missing] = what === 'selfOnly' ? (['self', 'manager'] as const) : (['manager', 'self'] as const)
  if (!['selfOnly', 'managerOnly'].includes(what) || !m.unfinished.includes(missing)) return []
  const state = (kind: string) => m.duties.find((d) => d.kind === kind)?.state
  const begun = state(missing) === 'begun' || (missing === 'manager' && m.goneBegun)
  return [`reviewWithout.${other}${state(other) === 'done' ? 'Opens' : 'Later'}`, ...(begun ? ['reviewWithout.begunKept'] : [])]
}
