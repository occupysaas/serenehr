import { expect, test } from 'vitest'
import { complete, newFilter, testsFor, toDraft, toFilter } from './choices'

const field = (type: string) => ({ name: 'x', group: '', type, options: [] })

test('tests fit the type of a field', () => {
  expect(testsFor(field('list'))).toEqual(['any', 'given', 'missing'])
  expect(testsFor(field('date'))).toEqual(['between', 'given', 'missing'])
  expect(testsFor(field('money'))).toEqual(['given', 'missing'])
  expect(testsFor(field('person'))).toEqual(['contains', 'given', 'missing'])
})

test('a saved filter comes back as it was', () => {
  for (const filter of [{ field: 'a', any: ['1', '2'] }, { field: 'a', from: '2020-01-01' }, { field: 'a', from: '2020-01-01', to: '2020-02-01' }, { field: 'a', contains: 'x' }, { field: 'a', given: true }, { field: 'a', given: false }]) {
    expect(toFilter(toDraft(filter))).toEqual(filter)
    expect(complete(toDraft(filter))).toBe(true)
  }
})

test('only what the test needs is sent', () => {
  const draft = { ...newFilter(), field: 'a', any: ['1'], from: '2020-01-01', contains: ' x ' }
  expect(toFilter(draft)).toEqual({ field: 'a', contains: 'x' })
  expect(complete({ ...draft, contains: ' ' })).toBe(false)
  expect(complete({ ...draft, field: '' })).toBe(false)
  expect(complete({ ...draft, test: 'between', from: '' })).toBe(false)
})
