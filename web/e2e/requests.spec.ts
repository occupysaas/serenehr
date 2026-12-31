import { expect, test, type Page } from '@playwright/test'
import { checkPage, giveDays, hire, june, open, signInAs, unique } from './helpers'

test('someone asks for time off, changes it and cancels it', async ({ page }) => {
  const last = `Levi${unique()}`
  const category = `Vacation ${last}`
  const rosa = await hire(page, 'Rosa', last)
  const mei = await hire(page, 'Mei', last, rosa.id)
  await giveDays(page, category, 5, mei.id)
  await signInAs(page, mei.email)

  await open(page, '/time-off')
  await expect(page.getByText('No requests yet')).toBeVisible()
  await page.getByRole('button', { name: 'Ask for time off' }).click()
  const dialog = page.getByRole('dialog', { name: 'Ask for time off' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Enter a date.')).toHaveCount(2)
  await dialog.getByLabel('First day').fill(june())
  await dialog.getByLabel('Last day').fill(june(8))
  // Seven working days, and only five to take.
  await expect(dialog.getByText('The balance isn’t enough')).toBeVisible()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByLabel('Last day')).toBeFocused()
  await dialog.getByLabel('Last day').fill(june(1))
  await expect(dialog.getByText('2 days in total')).toBeVisible()
  await expect(dialog.getByText('5 days before, 3 days after')).toBeVisible()
  const tuesday = dialog.getByLabel('Tue')
  await tuesday.fill('2')
  await expect(dialog.getByText('Enter a number from 0 to 1.')).toBeVisible()
  await tuesday.fill('0,5')
  await expect(dialog.getByText('5 days before, 3.5 days after')).toBeVisible()
  await dialog.getByLabel('Note').fill('By the sea')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toHaveCount(0)

  const row = page.getByRole('list', { name: 'Requests' }).getByRole('listitem').filter({ hasText: category })
  await expect(row.getByText(`Waiting for Rosa ${last}`)).toBeVisible()
  await expect(row.getByText('1.5 days')).toBeVisible()
  await expect(row.getByText('By the sea')).toBeVisible()
  await checkPage(page)

  // The change starts with what was asked for.
  await open(page, '/time-off', 'en', 'dark')
  await row.getByRole('button', { name: 'Change' }).click()
  const change = page.getByRole('dialog', { name: 'Change time off' })
  await expect(change.getByLabel('Tue')).toHaveValue('0.5')
  await expect(change.getByLabel('Note')).toHaveValue('By the sea')
  await change.getByLabel('Mon').fill('0')
  await expect(change.getByText('0.5 days in total')).toBeVisible()
  await checkPage(page)
  await change.getByRole('button', { name: 'Save' }).click()
  await expect(change).toHaveCount(0)
  await expect(row).toHaveCount(2)
  await expect(row.nth(1).getByText('Replaced')).toBeVisible()

  await row.first().getByRole('button', { name: 'Cancel' }).click()
  await page.locator('dialog[open]').getByRole('button', { name: 'Cancel the request' }).click()
  await expect(row.first().getByText('Cancelled')).toBeVisible()
  await expect(row.first().getByRole('button')).toHaveCount(0)
})

test('the manager approves one request and refuses another', async ({ page }) => {
  const last = `Cohen${unique()}`
  const category = `Vacation ${last}`
  const rosa = await hire(page, 'Rosa', last)
  const mei = await hire(page, 'Mei', last, rosa.id)
  const type = await giveDays(page, category, 5, mei.id)
  await signInAs(page, mei.email)
  for (const [start, end] of [[june(), june(1)], [june(7), june(7)]]) {
    const reply = await page.request.put(`/api/v1/employees/${mei.id}/time_off/request`, { data: { status: 'requested', timeOffTypeId: type, start, end, notes: [{ from: 'employee', note: 'By the sea' }] } })
    expect(reply.status()).toBe(201)
  }
  await signInAs(page, rosa.email)

  await open(page, '/')
  const menu = page.getByRole('button', { name: 'Open the main menu' })
  if (await menu.isVisible()) await menu.click()
  await page.getByRole('link', { name: 'Approvals, 2 waiting' }).click()
  const waiting = page.getByRole('list', { name: 'Waiting for you' }).getByRole('listitem').filter({ hasText: `Mei ${last}` })
  await expect(waiting).toHaveCount(2)
  await expect(waiting.first().getByText('2 days', { exact: false }).first()).toBeVisible()
  await expect(waiting.first().getByText('By the sea')).toBeVisible()
  await expect(waiting.first().getByText('5 days before, 3 days after')).toBeVisible()
  await checkPage(page)
  await waiting.first().getByRole('button', { name: /^Approve/ }).click()
  const approve = page.locator('dialog[open]')
  await checkPage(page)
  await approve.getByRole('button', { name: 'Approve' }).click()
  await expect(waiting).toHaveCount(1)

  await open(page, '/approvals', 'he', 'dark')
  await checkPage(page)
  await open(page, '/approvals')
  await waiting.getByRole('button', { name: /^Refuse/ }).click()
  const refuse = page.locator('dialog[open]')
  await refuse.getByRole('button', { name: 'Refuse' }).click()
  await expect(refuse.getByText('Fill this in.')).toBeVisible()
  await refuse.getByLabel('Note').fill('Too many are away')
  await refuse.getByRole('button', { name: 'Refuse' }).click()
  await expect(waiting).toHaveCount(0)
  await expect(page.getByText('No time off request is waiting for you')).toBeVisible()
  if (await menu.isVisible()) await menu.click()
  await expect(page.getByRole('link', { name: 'Approvals', exact: true })).toBeVisible()
})

/** Someone with days and hours to take, who has asked for Monday and half of Tuesday out of four days. */
async function partly(page: Page) {
  const last = `Azulay${unique()}`
  const mei = await hire(page, 'Mei', last)
  const type = await giveDays(page, `Vacation ${last}`, 9, mei.id)
  await giveDays(page, `Sick ${last}`, 90, mei.id, 'hours')
  await signInAs(page, mei.email)
  const reply = await page.request.put(`/api/v1/employees/${mei.id}/time_off/request`, {
    data: { status: 'requested', timeOffTypeId: type, start: june(), end: june(3), dates: [{ ymd: june(), amount: 1 }, { ymd: june(1), amount: 0.5 }] },
  })
  expect(reply.status()).toBe(201)
  return { last, request: (await reply.json()) as { id: number } }
}

test('changing part of some days keeps the days that were left out', async ({ page }) => {
  const { last } = await partly(page)
  let release = () => {}
  const held = new Promise<void>((resolve) => (release = resolve))
  await page.route('**/time-off/preview', async (route) => (await held, route.continue()))
  await open(page, '/time-off')
  await page.getByRole('button', { name: /^Change/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Change time off' })
  await dialog.getByLabel('Note').fill('On a slow connection')
  release()
  await expect(dialog.getByLabel('Wed')).toHaveValue('0')
  await expect(dialog.getByText('1.5 days in total')).toBeVisible()
  await dialog.getByLabel('Category').selectOption({ label: `Sick ${last}` })
  await expect(dialog.getByLabel('Mon')).toHaveValue('8')
  await expect(dialog.getByLabel('Wed')).toHaveValue('0')
  await expect(dialog.getByText('16 hours in total')).toBeVisible()
})

test('saving at once sends what the form says', async ({ page }) => {
  const { last } = await partly(page)
  await open(page, '/time-off')
  await page.getByRole('button', { name: 'Ask for time off' }).click()
  const dialog = page.getByRole('dialog', { name: 'Ask for time off' })
  await dialog.getByLabel('Category').selectOption({ label: `Vacation ${last}` })
  await dialog.getByLabel('First day').fill(june(7))
  await dialog.getByLabel('Last day').fill(june(7))
  await dialog.getByLabel('Mon').fill('0,5')
  await expect(dialog.getByText('0.5 days in total')).toBeVisible()
  await dialog.getByLabel('Last day').fill(june(9))
  await dialog.getByLabel('Last day').press('Enter')
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('list', { name: 'Requests' }).getByRole('listitem').first().getByText('2.5 days')).toBeVisible()
})

test('a request that ended meanwhile says so', async ({ page }) => {
  const { request } = await partly(page)
  await open(page, '/time-off')
  await page.getByRole('button', { name: /^Change/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Change time off' })
  await expect(dialog.getByText('1.5 days in total')).toBeVisible()
  expect((await page.request.put(`/api/v1/time_off/requests/${request.id}/status`, { data: { status: 'canceled' } })).ok()).toBe(true)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('This request was already decided or cancelled.')).toBeVisible()
})

test('nobody asks for an archived category', async ({ page }) => {
  const last = `Peretz${unique()}`
  const mei = await hire(page, 'Mei', last)
  const type = await giveDays(page, `Vacation ${last}`, 9, mei.id)
  expect((await page.request.put(`/api/serenehr/1/time-off/types/${type}`, { data: { name: `Vacation ${last}`, units: 'days', archived: true } })).ok()).toBe(true)
  await signInAs(page, mei.email)
  await open(page, '/time-off')
  await expect(page.getByText('9 days', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Ask for time off' })).toHaveCount(0)
})
