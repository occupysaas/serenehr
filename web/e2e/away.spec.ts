import { expect, test, type Page } from '@playwright/test'
import { checkPage, giveDays, hire, open, signInAs, unique } from './helpers'

/** A Monday in the second week of next month, and the days after it. It is always within a year. */
function soon(after = 0) {
  const now = new Date()
  const day = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 8))
  while (day.getUTCDay() !== 1) day.setUTCDate(day.getUTCDate() + 1)
  day.setUTCDate(day.getUTCDate() + after)
  return day.toISOString().slice(0, 10)
}

/** Records approved time off, as an administrator. */
async function off(page: Page, person: string, type: string, dates: { ymd: string; amount: number }[]) {
  const reply = await page.request.put(`/api/v1/employees/${person}/time_off/request`, { data: { status: 'approved', timeOffTypeId: Number(type), start: dates[0]!.ymd, end: dates.at(-1)!.ymd, dates } })
  expect(reply.status()).toBe(201)
}

/** Rosa leads Mei and Noa. Mei is away for a day and a half. */
async function team(page: Page) {
  const last = `Lind${unique()}`
  const rosa = await hire(page, 'Rosa', last)
  const mei = await hire(page, 'Mei', last, rosa.id)
  const noa = await hire(page, 'Noa', last, rosa.id)
  const type = await giveDays(page, `Secret ${last}`, 10, mei.id)
  await off(page, mei.id, type, [{ ymd: soon(), amount: 1 }, { ymd: soon(1), amount: 0.5 }])
  return { last, rosa, mei, noa, type }
}

const month = () => soon().slice(0, 7)
const long = (day: string) => new Intl.DateTimeFormat('en', { weekday: 'long', month: 'long', day: 'numeric', timeZone: 'UTC' }).format(new Date(`${day}T00:00:00Z`))

test('colleagues see who is away, and not why', async ({ page }, info) => {
  const { last, rosa, noa } = await team(page)
  await signInAs(page, noa.email)
  await open(page, '/away')
  await page.getByRole('button', { name: 'Next month' }).click()
  await expect(page).toHaveURL(new RegExp(`month=${month()}`))
  if (info.project.name === 'phone') {
    const day = page.getByRole('listitem').filter({ has: page.getByRole('heading', { name: long(soon()) }) })
    await expect(day.getByText(`Mei ${last}`)).toBeVisible()
    const part = page.getByRole('listitem').filter({ has: page.getByRole('heading', { name: long(soon(1)) }) })
    await expect(part.getByText('Part of the day')).toBeVisible()
    await expect(page.getByRole('heading', { name: long(soon(2)) })).toHaveCount(0)
    await expect(page.getByRole('table')).toHaveCount(0)
  } else {
    const row = page.getByRole('row').filter({ has: page.getByRole('rowheader', { name: `Mei ${last}` }) })
    await expect(row.getByRole('cell', { name: 'Away', exact: true })).toHaveCount(1)
    await expect(row.getByRole('cell', { name: 'Away for part of the day' })).toHaveCount(1)
    await expect(page.getByRole('row')).toHaveCount(2)
  }
  await expect(page.locator('body')).not.toContainText('Secret')
  await expect(page.getByLabel('Show').getByRole('option', { name: 'Direct reports' })).toHaveCount(0)
  await checkPage(page)
  await page.goBack()
  await expect(page).not.toHaveURL(/month=/)

  await signInAs(page, rosa.email)
  await open(page, `/away?month=${month()}`, 'en', 'dark')
  await page.getByLabel('Show').selectOption('Direct reports')
  await expect(page).toHaveURL(/show=reports/)
  await expect(page.getByText(`Mei ${last}`).filter({ visible: true }).first()).toBeVisible()
  await checkPage(page)
  await open(page, `/away?month=${month()}`, 'he')
  await expect(page.getByText(`Mei ${last}`).filter({ visible: true }).first()).toBeVisible()
  await checkPage(page)
  await open(page, '/away?month=2020-01')
  await expect(page.getByText('Nobody is away')).toBeVisible()
  await expect(page.getByText(/^Colleagues are shown from/)).toBeVisible()
})

test('a calendar app reads who is away, until that ends', async ({ page, browser }, info) => {
  // The setting is everyone's, so a second one at the same time would be in the way.
  test.skip(info.project.name === 'phone', 'checked here in a narrow window')
  const window = page.viewportSize()!
  const { last, noa } = await team(page)
  const admin = await browser.newContext({ storageState: 'e2e/.session.json' })
  const ada = await admin.newPage()
  await signInAs(page, noa.email)
  await open(page, `/away?month=${month()}`)
  const button = page.getByRole('button', { name: 'Use in a calendar app' })
  await button.click()
  const dialog = page.getByRole('dialog', { name: 'Use in a calendar app' })
  await expect(dialog.getByText(/The company that makes the app gets them too/)).toBeVisible()
  await dialog.getByLabel('What it has').selectOption('Everyone whom I see here')
  await checkPage(page)
  await page.setViewportSize({ width: 412, height: 839 })
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Make an address' }).click()
  const address = await dialog.getByLabel('Your address').inputValue()
  expect(address).toMatch(/^http.*\.ics$/)
  await expect(dialog.getByRole('button', { name: 'Copy' })).toBeVisible()
  await checkPage(page)
  await page.setViewportSize(window)
  await checkPage(page)
  const text = await (await page.request.get(address)).text()
  expect(text.replaceAll('\r\n ', '')).toContain(`Mei ${last} is away`)
  expect(text).not.toContain('Secret')
  await dialog.getByRole('button', { name: 'Close' }).click()

  // It is shown once.
  await button.click()
  await expect(dialog.getByText(/^You have an address since/)).toBeVisible()
  await expect(dialog.getByLabel('Your address')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'End the address' }).click()
  await expect(dialog.getByRole('button', { name: 'Make an address' })).toBeVisible()
  expect((await page.request.get(address)).status()).toBe(404)
  await dialog.getByRole('button', { name: 'Close' }).click()

  // An administrator switches them off for everyone.
  const change = async (on: boolean) => {
    await open(ada, '/away')
    await ada.getByRole('button', { name: 'Settings' }).click()
    const settings = ada.getByRole('dialog', { name: 'Who is away: settings' })
    await expect(settings.getByLabel('Everyone who works here sees everyone')).not.toBeChecked()
    await settings.getByLabel('People can use it in their calendar app').setChecked(on)
    await expect(settings.getByText('All addresses end at once.')).toHaveCount(on ? 0 : 1)
    if (!on) await checkPage(ada)
    await settings.getByRole('button', { name: 'Save' }).click()
    await expect(settings).toHaveCount(0)
  }
  await change(false)
  await page.reload()
  await expect(page.getByLabel('Show')).toBeVisible()
  await expect(button).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Settings' })).toHaveCount(0)
  await change(true)
  await admin.close()
})

test('an approver sees who else is away', async ({ page }) => {
  const { last, rosa, noa, type } = await team(page)
  await giveDays(page, `Holiday ${last}`, 10, noa.id)
  const types = (await (await page.request.get('/api/v1/meta/time_off/types')).json()) as { timeOffTypes: { id: string; name: string }[] }
  const other = types.timeOffTypes.find((one) => one.name === `Holiday ${last}`)!.id
  expect(other).not.toBe(type)
  await signInAs(page, noa.email)
  for (const day of [soon(), soon(3)]) {
    expect((await page.request.put(`/api/v1/employees/${noa.id}/time_off/request`, { data: { status: 'requested', timeOffTypeId: Number(other), start: day, end: day } })).status()).toBe(201)
  }
  await signInAs(page, rosa.email)
  await open(page, '/approvals')
  const rows = page.getByRole('list', { name: 'Waiting for you' }).getByRole('listitem').filter({ hasText: `Noa ${last}` })
  await expect(rows.filter({ hasText: `Also away: Mei ${last}` })).toHaveCount(1)
  await expect(rows.filter({ hasText: 'Nobody else whom you can see is away.' })).toHaveCount(1)
  await checkPage(page)
})
