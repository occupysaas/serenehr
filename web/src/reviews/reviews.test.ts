import { expect, test } from 'vitest'
import { aboutState, asks, choicesFor, menuFor, moved, reasonOf, sentencesFor, standing, suggestedDays, withoutText, writePlace, type Member } from './reviews'

const person = (id: string, name: string) => ({ id, name })
const rosa = person('2', 'Rosa Diaz')
const ivo = person('3', 'Ivo Marin')
const member = (more: Partial<Member> = {}): Member => ({
  id: '1', name: 'Mei Tanaka', jobTitle: '', in: true, stopped: false, duties: [], asks: [], manager: rosa, managerCanWrite: true, gone: null, goneBegun: false, chosen: false,
  selfReview: true, managerReview: true, omitted: [], otherRounds: [], seen: 'x', unfinished: [], late: [], opened: false,
  selfDue: '2027-01-15', managerDue: '2027-01-29', awayUntil: { self: null, manager: null }, ...more,
})
const both = { self: true, manager: true }
const dos = (m: Member, form = both) => choicesFor(m, form).map((c) => c.do)

test('each decision has its sentence and its choices', () => {
  const begun = member({ asks: ['newManager'], manager: ivo, duties: [{ kind: 'manager', writer: rosa, state: 'begun' }] })
  expect(sentencesFor(begun)).toEqual([['reviewAsk.newManager', { manager: 'Ivo Marin', writer: 'Rosa Diaz' }]])
  expect(choicesFor(begun, both)).toEqual([{ do: 'keep', label: ['reviewDo.keep', { name: 'Rosa Diaz' }] }, { do: 'give', label: ['reviewDo.give', { name: 'Ivo Marin' }] }])

  expect(sentencesFor(member({ asks: ['noWriter'], manager: null }))).toEqual([['reviewAsk.noManager', {}]])
  expect(sentencesFor(member({ asks: ['noWriter'], managerCanWrite: false }))).toEqual([['reviewAsk.managerCant', { manager: 'Rosa Diaz' }]])
  expect(dos(member({ asks: ['noWriter'] }))).toEqual(['choose', 'selfOnly', 'takeOut'])
  expect(dos(member({ asks: ['noWriter'] }), { self: false, manager: true })).toEqual(['choose', 'takeOut'])

  expect(sentencesFor(member({ asks: ['writerGone'], gone: rosa, goneBegun: true }))).toEqual([['reviewAsk.writerGone', { writer: 'Rosa Diaz' }]])
  expect(sentencesFor(member({ asks: ['writerGone'], gone: rosa }))).toEqual([['reviewAsk.chosenGone', { writer: 'Rosa Diaz' }]])
  expect(sentencesFor(member({ asks: ['writerGone'] }))).toEqual([['reviewAsk.writerDeleted', {}]])
  expect(dos(member({ asks: ['writerGone'], manager: ivo }))).toEqual(['give', 'choose', 'selfOnly'])
  expect(dos(member({ asks: ['writerGone'], manager: ivo, managerCanWrite: false }))).toEqual(['choose', 'selfOnly'])

  expect(dos(member({ asks: ['noAccount'] }))).toEqual(['managerOnly', 'takeOut'])
  expect(dos(member({ asks: ['noAccount'] }), { self: true, manager: false })).toEqual(['takeOut'])
  expect(dos(member({ asks: ['noAccount', 'noWriter'], manager: null }))).toEqual(['choose', 'takeOut'])
  expect(dos(member({ asks: ['nothing'] }))).toEqual(['choose', 'takeOut'])
  expect(dos(member({ asks: ['joined'], in: false }))).toEqual(['add', 'leaveOut'])
  expect(dos(member({ asks: ['returned'], stopped: true }))).toEqual(['goOn', 'takeOut'])
  expect(dos(member())).toEqual([])
})

test('nobody is offered what would be refused', () => {
  const done = (kind: 'self' | 'manager') => member({ duties: [{ kind, writer: rosa, state: 'done' }] })
  expect(menuFor(member(), both)).toEqual(['choose', 'selfOnly', 'managerOnly', 'takeOut'])
  expect(menuFor(member({ chosen: true, selfReview: false }), both)).toEqual(['choose', 'follow', 'both', 'takeOut'])
  expect(menuFor(done('manager'), both)).toEqual(['managerOnly', 'takeOut'])
  expect(menuFor(done('self'), both)).toEqual(['choose', 'selfOnly', 'takeOut'])
  expect(menuFor(member({ in: false }), both)).toEqual(['add'])
  expect(menuFor(member({ asks: ['joined'], in: false }), both)).toEqual([])
  const own = { self: true, manager: true, own: true }
  expect(menuFor(member(), own)).toEqual(['takeOut'])
  expect(choicesFor(member({ asks: ['noWriter'], manager: null }), own).map((c) => c.do)).toEqual(['takeOut'])
  expect(choicesFor(member({ asks: ['newManager'] }), own)).toEqual([])
})

test('questions move one place, and not beyond the ends', () => {
  expect(moved(['a', 'b', 'c'], 1, -1)).toEqual(['b', 'a', 'c'])
  expect(moved(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'c', 'b'])
  expect(moved(['a', 'b'], 0, -1)).toEqual(['a', 'b'])
  expect(moved(['a', 'b'], 1, 1)).toEqual(['a', 'b'])
})

test('who is asked something', () => {
  const q = (asks: 'self' | 'manager' | 'both') => ({ text: 'Q', asks, kind: 'text' as const })
  expect(asks({ questions: [q('self')], overall: false })).toEqual({ self: true, manager: false })
  expect(asks({ questions: [q('both')], overall: false })).toEqual({ self: true, manager: true })
  expect(asks({ questions: [], overall: true })).toEqual({ self: false, manager: true })
})

test('days that a new round begins with', () => {
  expect(suggestedDays('2027-01-04')).toEqual({ starts: '2026-01-01', ends: '2026-12-31', selfDue: '2027-01-18', managerDue: '2027-02-01' })
  expect(suggestedDays('2027-11-20')).toEqual({ starts: '2027-01-01', ends: '2027-12-31', selfDue: '2028-01-15', managerDue: '2028-01-29' })
})

test('the reason of a refusal', () => {
  expect(reasonOf({ error: { message: 'x', fields: { reason: 'changed' } } })).toBe('changed')
  expect(reasonOf(undefined)).toBe('')
})

test('where the two texts about me stand', () => {
  const about = { selfFinal: false, managerFinal: false, opened: false }
  expect(aboutState(about)).toBe('')
  expect(aboutState({ ...about, selfFinal: true })).toBe('reviewFinal.selfWaits')
  expect(aboutState({ ...about, managerFinal: true })).toBe('reviewAbout.waitsForYou')
  expect(aboutState({ selfFinal: true, managerFinal: true, opened: true })).toBe('reviewAbout.open')
})

test('what I wrote leads to both texts once they are open', () => {
  const one = { round: { id: '7' }, about: { id: '1' }, kind: 'manager', state: 'done', opened: false } as const
  expect(writePlace(one)).toBe('/reviews/7/1/manager')
  expect(writePlace({ ...one, opened: true })).toBe('/reviews/7/1')
  // Whoever wrote a note isn't shown both, and a draft is only where it was written.
  expect(writePlace({ ...one, kind: 'note', opened: true })).toBe('/reviews/7/1/note')
  expect(writePlace({ ...one, state: 'begun', opened: true })).toBe('/reviews/7/1/manager')
})

test('what is late, who is away and who has a date of their own', () => {
  const round = { selfDue: '2027-01-15', managerDue: '2027-01-29' }
  expect(standing(member(), round)).toEqual([])
  expect(standing(member({ unfinished: ['self', 'manager'], late: ['self'], awayUntil: { self: '2027-03-03', manager: null }, managerDue: '2027-02-10' }), round)).toEqual([
    { kind: 'self', late: true, away: '2027-03-03' }, { kind: 'manager', late: false, due: '2027-02-10' },
  ])
  expect(standing(member({ unfinished: ['manager'] }), round)).toEqual([])
  // A date of their own doesn't matter once it is written.
  expect(standing(member({ selfDue: '2027-02-10' }), round)).toEqual([])
})

test('going on without a text says what happens to both', () => {
  const duties = (self: 'open' | 'done', manager: 'open' | 'begun') => ({ duties: [{ kind: 'self' as const, writer: null, state: self }, { kind: 'manager' as const, writer: rosa, state: manager }] })
  expect(withoutText(member({ unfinished: ['manager'], ...duties('done', 'begun') }), 'selfOnly')).toEqual(['reviewWithout.selfOpens', 'reviewWithout.begunKept'])
  expect(withoutText(member({ unfinished: ['self', 'manager'], ...duties('open', 'open') }), 'selfOnly')).toEqual(['reviewWithout.selfLater'])
  expect(withoutText(member({ unfinished: ['self', 'manager'], ...duties('open', 'begun') }), 'managerOnly')).toEqual(['reviewWithout.managerLater'])
  expect(withoutText(member({ unfinished: ['manager'], goneBegun: true, duties: [{ kind: 'self', writer: null, state: 'done' }] }), 'selfOnly')).toEqual(['reviewWithout.selfOpens', 'reviewWithout.begunKept'])
  // Nothing is missing, such as in a draft.
  expect(withoutText(member(), 'selfOnly')).toEqual([])
})

test('a person whose texts are open can only be taken out', () => {
  expect(menuFor(member({ unfinished: ['self', 'manager'] }), both)).toEqual(['moreTime', 'choose', 'selfOnly', 'managerOnly', 'takeOut'])
  expect(menuFor(member({ unfinished: ['self'] }), { ...both, own: true })).toEqual(['takeOut'])
  expect(menuFor(member({ opened: true, selfReview: false }), both)).toEqual(['takeOut'])
})
