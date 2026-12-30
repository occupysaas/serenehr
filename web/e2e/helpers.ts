import { execFileSync } from 'node:child_process'
import AxeBuilder from '@axe-core/playwright'
import { expect, type Page } from '@playwright/test'
import { misaligned } from './alignment'
import { password } from './setup'

/** Opens a page with a language and theme already chosen. */
export async function open(page: Page, path: string, locale = 'en', theme = 'light') {
  await page.addInitScript(([l, t]) => {
    localStorage.setItem('serenehr.locale', l!)
    localStorage.setItem('serenehr.theme', t!)
  }, [locale, theme])
  await page.goto(path)
  await page.locator('h1').first().waitFor()
  await page.evaluate(() => document.fonts.ready)
}

/** Checks accessibility, alignment, and that nothing is wider than the window. */
export async function checkPage(page: Page) {
  expect(await misaligned(page)).toEqual([])
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
  // Not on by default: targets of at least 24 by 24 pixels.
  const axe = new AxeBuilder({ page }).options({ rules: { 'target-size': { enabled: true } } })
  expect((await axe.analyze()).violations).toEqual([])
}

/** For names that no other test has. Tests run side by side, so the time isn't enough. */
export const unique = () => crypto.randomUUID().slice(0, 8)

/** Makes someone with an account, and returns their id and address. */
export async function hire(page: Page, firstName: string, lastName: string, manager?: string) {
  const { id } = (await (await page.request.post('/api/v1/employees', { data: { firstName, lastName } })).json()) as { id: string }
  const email = `${firstName}.${lastName}@example.com`.toLowerCase()
  execFileSync('../serenehr', ['add-user', '-email', email, '-name', `${firstName} ${lastName}`], { input: password })
  expect((await page.request.put(`/api/serenehr/1/employees/${id}/account`, { data: { email } })).ok()).toBe(true)
  if (manager) expect((await page.request.post(`/api/v1/employees/${id}/tables/jobInfo`, { data: { date: '2020-01-01', reportsTo: manager } })).ok()).toBe(true)
  return { id, email }
}

/** Signs in as someone else, only in this test. */
export async function signInAs(page: Page, email: string) {
  // Signing in ends the session of the cookie, and the other tests need that one.
  await page.context().clearCookies()
  expect((await page.request.post('/api/serenehr/1/session', { data: { email, password } })).ok()).toBe(true)
}

/** A policy in a new category with days to take, for some people. Returns the category. */
export async function giveDays(page: Page, category: string, amount: number, ...people: string[]) {
  const post = async (path: string, data: object) => ((await (await page.request.post(`/api/serenehr/1/time-off/types${path}`, { data })).json()) as { id: string }).id
  const type = await post('', { name: category, units: 'days' })
  const policy = await post(`/${type}/policies`, { name: 'Full-time', kind: 'manual' })
  for (const id of people) {
    expect((await page.request.put(`/api/v1_1/employees/${id}/time_off/policies`, { data: [{ timeOffPolicyId: Number(policy), accrualStartDate: null }] })).ok()).toBe(true)
    expect((await page.request.put(`/api/v1/employees/${id}/time_off/balance_adjustment`, { data: { date: '2020-01-01', timeOffTypeId: Number(type), amount } })).ok()).toBe(true)
  }
  return type
}

/** A Monday in June next year, and the days after it, such as 2027-06-07. */
export function june(after = 0) {
  const day = new Date(Date.UTC(new Date().getUTCFullYear() + 1, 5, 1))
  while (day.getUTCDay() !== 1) day.setUTCDate(day.getUTCDate() + 1)
  day.setUTCDate(day.getUTCDate() + after)
  return day.toISOString().slice(0, 10)
}
