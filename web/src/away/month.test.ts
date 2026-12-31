import { expect, test } from 'vitest'
import { daysOf, next, on } from './month'

test('the days of a month', () => {
  const days = daysOf('2028-02', [{ name: 'Leap day', start: '2028-02-29', end: '2028-03-01' }], '2028-02-07')
  expect(days).toHaveLength(29)
  expect(days[4]).toEqual({ date: '2028-02-05', weekend: true, today: false, holiday: undefined })
  expect(days[6]).toEqual({ date: '2028-02-07', weekend: false, today: true, holiday: undefined })
  expect(days[28]).toEqual({ date: '2028-02-29', weekend: false, today: false, holiday: 'Leap day' })
})

test('the month before and after', () => {
  expect([next('2026-12', 1), next('2027-01', -1), next('2026-05', 1)]).toEqual(['2027-01', '2026-12', '2026-06'])
})

test('what someone has on a day', () => {
  const person = { id: '1', name: 'Mei', photo: null, absences: [{ start: '2026-07-06', end: '2026-07-08', parts: ['2026-07-08'] }] }
  expect(['2026-07-05', '2026-07-06', '2026-07-07', '2026-07-08', '2026-07-09'].map((day) => on(person, day))).toEqual([undefined, 'away', 'away', 'part', undefined])
})
