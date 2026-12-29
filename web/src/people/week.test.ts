import { expect, it } from 'vitest'
import { showWeek, validWeek } from './week'

it('shows the days that someone works, and how long', () => {
  expect(showWeek('8,8,0,0,4.5,0,0')).toBe('Mon 8, Tue 8, Fri 4.5 (20.5 hours)')
  expect(showWeek('0,0,0,0,0,0,0')).toBe('0 hours')
})
it('knows wrong hours', () => {
  expect(validWeek('8,8,8,8,7.25,0,0')).toBe(true)
  for (const wrong of ['', '8,8,8,8,8,0', '8,8,8,8,8,0,', '25,0,0,0,0,0,0', '-1,0,0,0,0,0,0', 'x,0,0,0,0,0,0']) expect(validWeek(wrong)).toBe(false)
})
