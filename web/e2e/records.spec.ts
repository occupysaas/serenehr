import { expect, test, type Page, type Route } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

const api = '/api/serenehr/1/records'
type Json = Record<string, unknown>

/** The rules are the whole company's, so tests that run side by side confirm the same ones. */
async function confirmRules(page: Page) {
  const rules = (await (await page.request.get(`${api}/rules`)).json()) as { confirmed: boolean; version: number; periods: { kind: string; us: { required: number; kept: number } }[] }
  if (rules.confirmed) return
  await page.request.put(`${api}/rules`, { data: { version: rules.version, preset: 'us', periods: rules.periods.map((p) => ({ kind: p.kind, required: p.us.required, kept: p.us.kept })) } })
  expect(((await (await page.request.get(`${api}/rules`)).json()) as { confirmed: boolean }).confirmed).toBe(true)
}

/** Somebody who left long ago, with details of two kinds. */
async function former(page: Page, first: string, last: string) {
  const reply = await page.request.post('/api/v1/employees', { data: { firstName: first, lastName: last, hireDate: '2010-01-01', birthDate: '1980-01-01', mobilePhone: '555-0100' } })
  const { id } = (await reply.json()) as { id: string }
  expect((await page.request.post(`/api/v1/employees/${id}/tables/employmentStatus`, { data: { date: '2015-01-01', employmentStatus: 'Terminated' } })).ok()).toBe(true)
  return id
}

/** Changes the answer of the server. */
const changing = (change: (json: Json) => void) => async (route: Route) => {
  if (route.request().method() !== 'GET') return route.fallback()
  const response = await route.fetch()
  const json = (await response.json()) as Json
  change(json)
  await route.fulfill({ response, json })
}

test('the first visit asks for the rules, and the US ones are filled in', async ({ page }) => {
  await page.route(`**${api}?*`, changing((json) => (json.confirmed = false)))
  await page.route(`**${api}/rules`, changing((json) => Object.assign(json, { confirmed: false, preset: '', periods: (json.periods as Json[]).map((p) => ({ ...p, required: null, kept: null })) })))
  let sent: Json = {}
  await page.route(`**${api}/rules`, async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback()
    sent = route.request().postDataJSON() as Json
    await route.fulfill({ status: 204 })
  })
  await open(page, '/')
  if (await page.getByRole('button', { name: 'Menu' }).isVisible()) await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('link', { name: 'Records' }).click()
  await expect(page.getByText('Before anything can be deleted')).toBeVisible()
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['US rules', 'Other rules'])
  await checkPage(page)
  await page.getByRole('link', { name: 'Look at these rules: US rules' }).click()
  const pay = page.getByRole('group', { name: 'Pay history' })
  await expect(pay.getByLabel('Required for')).toHaveValue('60')
  await expect(pay.getByText('5 years')).toHaveCount(2)
  await expect(pay.getByRole('link', { name: '26 CFR 31.6001-1(e)' })).toHaveAttribute('href', 'https://www.ecfr.gov/current/title-26/section-31.6001-1')
  await checkPage(page)
  await page.getByRole('button', { name: 'Confirm the rules' }).click()
  const ask = page.getByRole('dialog', { name: 'Confirm these rules?' })
  await expect(ask.getByText('Nothing is deleted by itself.')).toBeVisible()
  await checkPage(page)
  await ask.getByRole('button', { name: 'Confirm the rules' }).click()
  await expect(page).toHaveURL(/\/records$/)
  expect(sent.preset).toBe('us')
  expect((sent.periods as Json[])[1]).toEqual({ kind: 'pay', required: 60, kept: 60 })
})

test('other rules start empty, and every period has to be filled in', async ({ page }) => {
  await page.route(`**${api}/rules`, changing((json) => Object.assign(json, { confirmed: false, preset: '', periods: (json.periods as Json[]).slice(0, 2).map((p) => ({ ...p, required: null, kept: null })) })))
  await page.route(`**${api}/rules/check`, (route) => route.fulfill({ json: { more: 2 } }))
  await page.route(`**${api}/rules`, (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 409, json: { error: { message: 'x', fields: { reason: 'changed' } } } }) : route.fallback()))
  await open(page, '/records/rules?preset=other')
  await expect(page.getByText('The GDPR has none of its own')).toBeVisible()
  const [job, pay] = [page.getByRole('group', { name: 'Personal details and job history' }), page.getByRole('group', { name: 'Pay history' })]
  await expect(job.getByRole('link')).toHaveCount(0)
  await job.getByLabel('Required for').fill('36')
  await job.getByLabel('Kept for').fill('18')
  await pay.getByLabel('Required for').fill('0')
  await page.getByRole('button', { name: 'Confirm the rules' }).click()
  await expect(job.getByText('This can’t be shorter than what is required.')).toBeVisible()
  await expect(job.getByText('18 months')).toBeVisible()
  await expect(pay.getByText('Fill this in.')).toBeVisible()
  await checkPage(page)
  await job.getByLabel('Kept for').fill('36')
  await pay.getByLabel('Kept for').fill('120')
  await page.getByRole('button', { name: 'Confirm the rules' }).click()
  const ask = page.getByRole('dialog', { name: 'Confirm these rules?' })
  await expect(ask.getByText('2 people more will have something due because of this.')).toBeVisible()
  await ask.getByRole('button', { name: 'Confirm the rules' }).click()
  await expect(ask.getByText('Somebody else changed the rules meanwhile.')).toBeVisible()
})

test('look at somebody and delete one kind', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const id = await former(page, 'Dana', last)
  const name = `Dana ${last}`
  await open(page, '/records')
  await page.getByRole('combobox', { name: 'Look at somebody’s records' }).fill(last)
  await page.getByRole('option', { name }).click()
  await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
  const kinds = page.getByRole('list', { name: 'What there is' })
  await expect(kinds.getByRole('listitem')).toHaveCount(3)
  await expect(kinds.getByText('Due since')).toHaveCount(3)
  await checkPage(page)
  await page.getByRole('checkbox', { name: 'Photo and voluntary details' }).check()
  await page.getByRole('button', { name: 'Delete what is chosen' }).click()
  const dialog = page.getByRole('dialog', { name: `Delete records of ${name}` })
  const go = dialog.getByRole('button', { name: 'Delete for good' })
  await expect(dialog.getByText('Personal details and job history: Due since')).toBeVisible()
  await expect(go).toBeDisabled()
  await dialog.getByLabel(`Type ${name} to confirm`).fill('Dana')
  await expect(go).toBeDisabled()
  await dialog.getByLabel(`Type ${name} to confirm`).fill(` dana ${last.toUpperCase()} `)
  await checkPage(page)

  // Something changes before the button is used, and nothing is deleted.
  expect((await page.request.post(`/api/v1/performance/employees/${id}/goals`, { data: { title: 'A goal', description: '', dueDate: '2030-01-01', sharedWithEmployeeIds: [Number(id)] } })).status()).toBe(201)
  await go.click()
  await expect(dialog.getByText('This changed meanwhile, and nothing was deleted.')).toBeVisible()
  await expect(dialog.getByText('Goals and reviews: Required until')).toBeVisible()
  await expect(go).toBeDisabled()
  await dialog.getByLabel(`Type ${name} to confirm`).fill(name)
  await go.click()
  await expect(dialog).toBeHidden()
  await expect(kinds.getByRole('listitem')).toHaveCount(3)
  await expect(page.getByRole('checkbox', { name: 'Name, number and status' })).toHaveCount(0)
})

test('everything of several people goes at once', async ({ page }) => {
  await confirmRules(page)
  const last = `Aaberg${unique()}`
  const ids = [await former(page, 'Dana', last), await former(page, 'Ivo', last)]
  const all = (await Promise.all([1, 2, 3].map(async (n) => ((await (await page.request.get(`${api}?page=${n}`)).json()) as { due: Json[] }).due))).flat()
  await page.route(`**${api}?*`, changing((json) => Object.assign(json, { due: all.filter((p) => ids.includes(p.id as string)), dueCount: 2 })))
  await open(page, '/records')
  const list = page.getByRole('list', { name: 'People with something due' })
  await expect(list.getByRole('listitem')).toHaveCount(2)
  await expect(list.getByText('Everything')).toHaveCount(2)
  await page.getByRole('checkbox', { name: 'Everybody on this page' }).check()
  await page.getByRole('button', { name: 'Delete what is due' }).click()
  const dialog = page.getByRole('dialog', { name: 'Delete what is due of 2 people' })
  await expect(dialog.getByText('It says [Redacted] where the name was.')).toBeVisible()
  await dialog.getByLabel('Type how many people it is (2) to confirm').fill('2')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Delete for good' }).click()
  await expect(dialog).toBeHidden()
  for (const id of ids) expect((await page.request.get(`${api}/people/${id}`)).status()).toBe(404)
})

test('somebody who decides by name needs a successor, and only names can go', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const ivo = await hire(page, 'Ivo', last)
  expect((await page.request.post(`/api/v1/employees/${ivo.id}/tables/employmentStatus`, { data: { date: '2015-01-01', employmentStatus: 'Terminated' } })).ok()).toBe(true)
  await page.route(`**${api}/people/${ivo.id}`, changing((json) => Object.assign(json, { passOn: [{ what: 'rule', kind: 'details', count: 1 }, { what: 'waiting', kind: 'timeOff', count: 2 }], settings: { early: false, action: 'redact' } })))
  let sent: Json = {}
  await page.route(`**${api}/delete`, async (route) => {
    sent = route.request().postDataJSON() as Json
    await route.fulfill({ status: 409, json: { error: { message: 'x', fields: { reason: 'yourself' } } } })
  })
  await open(page, `/records/people/${ivo.id}`)
  await page.getByRole('button', { name: 'Delete what is due' }).click()
  const dialog = page.getByRole('dialog', { name: `Delete records of Ivo ${last}` })
  await expect(dialog.getByText('Own details: a step of who approves')).toBeVisible()
  await expect(dialog.getByText('Time off: 2 requests that wait')).toBeVisible()
  await expect(dialog.getByText('The name goes, and facts')).toBeVisible()
  await dialog.getByLabel(/^Type/).fill(`Ivo ${last}`)
  await dialog.getByRole('button', { name: 'Delete for good' }).click()
  await expect(dialog.getByText('Fill this in.')).toBeVisible()
  await dialog.getByRole('combobox', { name: 'Who decides instead' }).fill('Ada')
  await dialog.getByRole('option', { name: 'Ada Bello' }).first().click()
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Delete for good' }).click()
  await expect(dialog.getByText('Another administrator has to delete your own records.')).toBeVisible()
  expect(sent.passTo).toMatch(/^\d+$/)
})

test('before its time it needs a reason, if the server allows it at all', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const id = await former(page, 'Noor', last)
  await page.route(`**${api}/people/${id}`, changing((json) => Object.assign(json, { settings: { early: true, action: 'delete' }, kinds: (json.kinds as Json[]).map((k) => ({ ...k, isDue: false, over: false, required: '2050-01-01', due: '2060-01-01' })) })))
  await open(page, `/records/people/${id}`)
  await expect(page.getByText('Required until Jan 1, 2050, and due on Jan 1, 2060')).toHaveCount(3)
  await page.getByRole('checkbox', { name: 'Name, number and status' }).check()
  await expect(page.getByRole('checkbox', { name: 'Photo and voluntary details' })).toBeChecked()
  await page.getByRole('button', { name: 'Delete what is chosen' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel(/^Type/).fill(`Noor ${last}`)
  await dialog.getByRole('button', { name: 'Delete for good' }).click()
  await expect(dialog.getByText('Fill this in.')).toBeVisible()
  await expect(dialog.getByText('Leave out names.')).toBeVisible()
})

test('an ordinary page says why something can’t be deleted', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const id = await former(page, 'Omar', last)
  expect((await page.request.post(`/api/v1/performance/employees/${id}/goals`, { data: { title: 'Learn to weld', description: '', dueDate: '2030-01-01', sharedWithEmployeeIds: [Number(id)] } })).status()).toBe(201)
  await open(page, `/people?employee=${id}`)
  await page.getByRole('tab', { name: 'Goals' }).click()
  await page.getByRole('button', { name: 'Learn to weld' }).click()
  await page.getByRole('dialog', { name: 'Learn to weld' }).getByRole('button', { name: 'Delete', exact: true }).click()
  await page.getByRole('dialog', { name: 'Delete the goal' }).getByRole('button', { name: 'Delete', exact: true }).click()
  await expect(page.getByText('This person left, and this has to be kept for some time.')).toBeVisible()
})

test('only administrators see it', async ({ page }) => {
  const { email } = await hire(page, 'Mei', `Lind${unique()}`)
  await signInAs(page, email)
  await open(page, '/records')
  await expect(page.getByText('Only administrators see this page').first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Records' })).toHaveCount(0)
  for (const path of ['/records/rules', '/records/people/1']) {
    await page.goto(path)
    await expect(page.getByText('Only administrators see this page').first()).toBeVisible()
  }
})

for (const [locale, theme] of [['de', 'dark'], ['he', 'light']] as const) {
  test(`many people with something due, in ${locale} and ${theme}`, async ({ page }) => {
    await confirmRules(page)
    await page.route(`**${api}?*`, changing((json) => {
      Object.assign(json, { dueCount: 120, held: 2, due: Array.from({ length: 50 }, (_, i) => ({ id: `${900_000 + i}`, name: `Dana-Maximiliane von Beispielhausen ${i}`, left: '2015-01-01', kinds: ['job', 'pay', 'timeOff', 'reviews', 'voluntary'], everything: i % 2 === 0, seen: 'x' })) })
    }))
    await open(page, '/records', locale, theme)
    await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(50)
    await checkPage(page)
    const id = await former(page, 'Dana', `Lind${unique()}`)
    await page.goto(`/records/people/${id}`)
    await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(3)
    await checkPage(page)
    await page.goto('/records/rules')
    await expect(page.getByRole('group').first()).toBeVisible()
    await checkPage(page)
  })
}
