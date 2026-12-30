import { expect, test } from 'vitest'
import { newLevel, readSchedule, toForm } from './schedules'

const form = (more = {}, level = {}) => ({ ...toForm(), ...more, levels: [{ ...newLevel(), amount: '1,25', ...level }] })

test('a schedule comes back from its fields as it was', () => {
  const s = { every: 'twoWeeks', anchor: '2026-01-05', early: true, nextPeriod: true, fullFirst: true, carryOver: '07-01', reset: true, levels: [{ after: 0, unit: 'days', amount: '1.25', most: '20', carry: '0' }, { after: 2, unit: 'years', amount: '2' }] } as const
  expect(readSchedule(toForm({ ...s, levels: [...s.levels] })).schedule).toEqual(s)
})

test('what is wrong is told by field', () => {
  expect(readSchedule(form()).wrong).toEqual({})
  expect(readSchedule(form({}, { amount: '' })).wrong).toEqual({ '0.amount': 'number' })
  expect(readSchedule(form({}, { after: '1.5', most: '-1', carry: 'x' })).wrong).toEqual({ '0.after': 'whole', '0.most': 'number', '0.carry': 'number' })
  expect(readSchedule(form({ every: 'hour' }, { perHours: '0' })).wrong).toEqual({ '0.perHours': 'above' })
  expect(readSchedule(form({ month: '02', day: '29' })).wrong).toEqual({ day: 'day' })
  expect(readSchedule(form({ every: 'twoWeeks', anchor: '2026-01-06' })).wrong).toEqual({ anchor: 'monday' })
  expect(readSchedule({ ...form(), levels: [{ ...newLevel(), amount: '1' }, { ...newLevel(), amount: '2', unit: 'years' }] }).wrong).toEqual({ '1.after': 'same' })
})
