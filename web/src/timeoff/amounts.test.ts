import { expect, it } from 'vitest'
import { readAmount, showAmount } from './amounts'

it('shows amounts with their units', () => {
  expect(showAmount('12.50', 'days')).toBe('12.5 days')
  expect(showAmount('1.00', 'days')).toBe('1 day')
  expect(showAmount('0.00', 'hours')).toBe('0 hours')
  expect(showAmount('8', 'hours', true)).toBe('+8 hours')
  expect(showAmount('-0.3333', 'hours', true)).toBe('-0.3333 hours')
})
it('reads amounts that people type', () => {
  expect([' 5 ', '+2,5', '-1.25', '−3'].map(readAmount)).toEqual(['5', '2.5', '-1.25', '-3'])
  for (const wrong of ['', '0', '-0.0', 'x', '1.23456', '100000', '1.000,5', '1e3']) expect(readAmount(wrong)).toBe('')
})
