import { readFile } from 'node:fs/promises'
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

/** Somebody who left long ago and came from another program, so that nothing about them was written today. */
async function imported(page: Page, last: string, ...names: string[]) {
  const field = (key: string, name: string, type = 'text') => ({ key, name, label: name, type, listed: true, options: null, never: false })
  const snapshot = {
    site: 'acme', total: names.length, tables: [], rows: {}, more: {},
    fields: [field('1', 'firstName'), field('2', 'lastName'), field('3', 'hireDate', 'date'), field('4', 'mobilePhone', 'phone'), field('5', 'status', 'status'), field('6', 'terminationDate', 'date')],
    people: names.map((firstName) => ({ id: `${Math.floor(Math.random() * 1e12) + 1e6}`, values: { firstName, lastName: last, hireDate: '2010-01-01', mobilePhone: '555-0100', status: 'Inactive', terminationDate: '2015-01-01' }, held: [] })),
  }
  const choices = { fields: { 1: 'firstName', 2: 'lastName', 3: 'hireDate', 4: 'mobilePhone' }, tables: {}, values: {}, sameName: false, gaps: true, sameSite: '-', seen: '' }
  const post = (path: string) => page.request.post(`/api/serenehr/1/imports/bamboohr${path}`, { multipart: { snapshot: JSON.stringify(snapshot), choices: JSON.stringify(choices) } })
  // Another test can be importing.
  await expect(async () => {
    const preview = await post('/preview')
    expect(preview.ok(), await preview.text()).toBe(true)
    choices.seen = ((await preview.json()) as { digest: string }).digest
    const done = await post('')
    expect(done.ok(), await done.text()).toBe(true)
  }).toPass({ timeout: 20_000 })
}

// A page can still be loading something when its test ends.
test.afterEach(({ page }) => page.unrouteAll({ behavior: 'ignoreErrors' }))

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
  const checks: unknown[] = []
  const sent: unknown[] = []
  await page.route(`**${api}/rules/check`, async (route) => {
    checks.push(route.request().postDataJSON())
    // Somebody who goes on typing meanwhile confirms what the question is about.
    await pay.getByLabel('Kept for').fill('1')
    await route.fulfill({ json: { more: 2 } })
  })
  await page.route(`**${api}/rules`, (route) => (route.request().method() === 'PUT' ? (sent.push(route.request().postDataJSON()), route.fulfill({ status: 409, json: { error: { message: 'x', fields: { reason: 'changed' } } } })) : route.fallback()))
  const [job, pay] = [page.getByRole('group', { name: 'Personal details and job history' }), page.getByRole('group', { name: 'Pay history' })]
  await open(page, '/records/rules?preset=other')
  await expect(page.getByText('The GDPR has none of its own')).toBeVisible()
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
  expect(checks).toHaveLength(1)
  await ask.getByRole('button', { name: 'Confirm the rules' }).click()
  await expect(ask.getByText('Somebody else changed the rules meanwhile.')).toBeVisible()
  expect(sent).toEqual(checks)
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
  // The last day was only written down today, so the name stays for now.
  await expect(kinds.getByText('Due since')).toHaveCount(2)
  await expect(page.getByRole('checkbox', { name: 'Name, number and status' })).toHaveCount(0)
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
  await imported(page, last, 'Dana', 'Ivo')
  const all = (await Promise.all([1, 2, 3].map(async (n) => ((await (await page.request.get(`${api}?page=${n}`)).json()) as { due: Json[] }).due))).flat()
  const ids = all.filter((p) => String(p.name).endsWith(last)).map((p) => String(p.id))
  expect(ids).toHaveLength(2)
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
  await expect(dialog.getByText('The name stays too, until nothing else is left.')).toBeVisible()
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
      Object.assign(json, { requests: [], dueCount: 120, held: 2, due: Array.from({ length: 50 }, (_, i) => ({ id: `${900_000 + i}`, name: `Dana-Maximiliane von Beispielhausen ${i}`, left: '2015-01-01', kinds: ['job', 'pay', 'timeOff', 'reviews', 'voluntary'], everything: i % 2 === 0, seen: 'x' })) })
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

test('somebody asks for a copy and for deletion', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const name = `Dana ${last}`
  const id = await former(page, 'Dana', last)
  const categories = ((await (await page.request.get('/api/serenehr/1/file-categories')).json()) as { categories: { id: string; slug: string }[] }).categories
  const upload = { category: categories.find((c) => c.slug === 'medical')!.id, fileName: 'Note.pdf', share: 'no', file: { name: 'Note.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 x') } }
  expect((await page.request.post(`/api/serenehr/1/employees/${id}/files`, { multipart: upload })).status()).toBe(201)
  await open(page, '/records')
  await page.getByRole('button', { name: 'Note a request' }).click()
  const note = page.getByRole('dialog', { name: 'Note a request' })
  await note.getByRole('checkbox', { name: 'A copy of their records' }).uncheck()
  await note.getByRole('button', { name: 'Save' }).click()
  await expect(note.getByText('Fill this in.')).toBeVisible()
  await checkPage(page)
  await note.getByRole('checkbox', { name: 'A copy of their records' }).check()
  await note.getByRole('checkbox', { name: 'Deletion' }).check()
  await note.getByRole('combobox', { name: 'Who asked' }).fill(last)
  await note.getByRole('option', { name }).click()
  await note.getByRole('button', { name: 'Save' }).click()

  await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
  const requests = page.getByRole('list', { name: 'Requests from people' })
  await expect(requests.getByText('Copy and deletion')).toBeVisible()
  await expect(page.getByText('Because they asked, everything that no law asks for can go now.')).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Make a copy' }).click()
  const copy = page.getByRole('dialog', { name: `Copy of the records of ${name}` })
  await expect(copy.getByText('Files that aren’t shared with the person (1)')).toBeVisible()
  await checkPage(page)
  const [download] = await Promise.all([page.waitForEvent('download'), copy.getByRole('link', { name: 'Download the copy' }).click()])
  expect(download.suggestedFilename()).toMatch(/\.zip$/)
  expect((await readFile(await download.path())).subarray(0, 2).toString()).toBe('PK')
  await copy.getByRole('button', { name: 'Close' }).last().click()

  await requests.getByRole('button', { name: 'Move the day' }).click()
  const move = page.getByRole('dialog', { name: 'Move the day' })
  await move.getByRole('button', { name: 'Save' }).click()
  await expect(move.getByText('Fill this in.')).toBeVisible()
  await move.getByLabel('Reason').fill('Many files')
  await checkPage(page)
  await move.getByRole('button', { name: 'Save' }).click()
  await expect(requests.getByText('Many files')).toBeVisible()
  await expect(requests.getByRole('button', { name: 'Move the day' })).toHaveCount(0)

  await page.getByRole('button', { name: 'Delete what can go' }).click()
  const remove = page.getByRole('dialog', { name: `Delete records of ${name}` })
  await remove.getByLabel(/^Type/).fill(name)
  await remove.getByRole('button', { name: 'Delete for good' }).click()
  await expect(remove).toBeHidden()
  await requests.getByRole('button', { name: 'Close the request' }).click()
  await page.getByRole('dialog', { name: 'Close the request?' }).getByRole('button', { name: 'Close the request' }).click()
  await expect(requests.getByText('Answered')).toBeVisible()
  await expect(page.getByText('Because they asked')).toHaveCount(0)
})

test('somebody who works here asks for deletion', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const reply = await page.request.post('/api/v1/employees', { data: { firstName: 'Mei', lastName: last, hireDate: '2020-01-01', mobilePhone: '555-0100' } })
  const { id } = (await reply.json()) as { id: string }
  await open(page, `/records/people/${id}`)
  await expect(page.getByRole('button', { name: /^Delete what/ })).toHaveCount(0)
  await page.getByRole('button', { name: 'Note a request' }).click()
  const note = page.getByRole('dialog', { name: 'Note a request' })
  await note.getByRole('checkbox', { name: 'A copy of their records' }).uncheck()
  await note.getByRole('checkbox', { name: 'Deletion' }).check()
  await note.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('While they work here, only the photo')).toBeVisible()
  await page.getByRole('button', { name: 'Delete what can go' }).click()
  const remove = page.getByRole('dialog', { name: `Delete records of Mei ${last}` })
  await expect(remove.getByRole('listitem').first()).toHaveText('Photo and voluntary details')
  await remove.getByLabel(/^Type/).fill(`Mei ${last}`)
  await remove.getByRole('button', { name: 'Delete for good' }).click()
  await expect(remove).toBeHidden()
  const left = (await (await page.request.get(`/api/v1/employees/${id}?fields=mobilePhone,firstName`)).json()) as Json
  expect(left.mobilePhone ?? '').toBe('')
  expect(left.firstName).toBe('Mei')
})

test('a hold for two people', async ({ page }) => {
  await confirmRules(page)
  const last = `Lind${unique()}`
  const [dana, ivo] = [await former(page, 'Dana', last), await former(page, 'Ivo', last)]
  const title = `Claim ${last}`
  await open(page, '/records')
  await page.getByRole('link', { name: 'Holds' }).click()
  await page.getByRole('button', { name: 'Start a hold' }).click()
  const dialog = page.getByRole('dialog', { name: 'Start a hold' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await dialog.getByLabel('Name', { exact: true }).fill(title)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Choose at least one.')).toBeVisible()
  for (const first of ['Dana', 'Ivo']) {
    await dialog.getByRole('combobox', { name: 'Whose records' }).fill(`${first} ${last}`)
    await dialog.getByRole('option', { name: `${first} ${last}` }).click()
  }
  await expect(dialog.getByRole('list', { name: 'Whose records' }).getByRole('listitem')).toHaveCount(2)
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Save' }).click()
  const hold = page.getByRole('listitem').filter({ hasText: title })
  await expect(hold.getByText(`Dana ${last}, Ivo ${last}`)).toBeVisible()
  await checkPage(page)

  // Nothing of theirs goes, and what was there before a change is kept.
  expect((await page.request.post('/api/v1/employees/' + dana, { data: { city: 'Bonn' } })).ok()).toBe(true)
  expect((await page.request.post('/api/v1/employees/' + dana, { data: { city: 'Mainz' } })).ok()).toBe(true)
  await page.goto(`/records/people/${dana}`)
  await expect(page.getByText('on hold').first()).toBeVisible()
  await expect(page.getByRole('button', { name: /^Delete what/ })).toHaveCount(0)
  await page.getByRole('button', { name: 'Show them' }).click()
  const kept = page.getByRole('list', { name: 'Earlier versions' }).getByRole('listitem')
  await kept.first().getByText('Before a change: ').click()
  await expect(kept.first().getByText('Bonn')).toBeVisible()
  await checkPage(page)

  const categories = ((await (await page.request.get('/api/serenehr/1/file-categories')).json()) as { categories: { id: string; slug: string }[] }).categories
  const upload = { category: categories.find((c) => c.slug === 'medical')!.id, fileName: 'Note.pdf', share: 'no', file: { name: 'Note.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 x') } }
  const file = (await (await page.request.post(`/api/serenehr/1/employees/${ivo}/files`, { multipart: upload })).json()) as { id: string }
  expect(file.id).toBeTruthy()
  await page.goto(`/people?employee=${ivo}`)
  await page.getByRole('tab', { name: 'Files' }).click()
  await page.getByRole('dialog').getByRole('button', { name: /^(Delete|Remove).*Note/ }).click()
  await page.getByRole('dialog').last().getByRole('button', { name: /^(Delete|Remove)/ }).last().click()
  await expect(page.getByText(/administrator/).last()).toBeVisible()

  await page.goto('/records/holds')
  await hold.getByRole('button', { name: `Edit: ${title}` }).click()
  const change = page.getByRole('dialog', { name: 'Change the hold' })
  await change.getByLabel('Reason').fill('Case 12')
  await change.getByRole('button', { name: 'Save' }).click()
  await expect(hold.getByText('Case 12')).toBeVisible()
  await hold.getByRole('button', { name: `End the hold: ${title}` }).click()
  await page.getByRole('dialog', { name: `End the hold “${title}”?` }).getByRole('button', { name: 'End the hold' }).click()
  await expect(page.getByRole('list', { name: 'Ended' }).getByText(title)).toBeVisible()
  await page.goto(`/records/people/${dana}`)
  await expect(page.getByRole('button', { name: 'Delete what is due' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Earlier versions' })).toHaveCount(0)
})

test('the list of deletions', async ({ page }) => {
  await confirmRules(page)
  const row = (id: string, more: Json) => ({ id, employee: `9${id}`, sources: [], kinds: ['pay', 'voluntary'], whole: false, action: 'delete', by: 'Ada Bello', at: '2026-05-01T10:00:00Z', reason: '', allowed: null, ...more })
  let allowed = ''
  await page.route(/\/records\/deleted(\?before=\d+)?$/, async (route) => {
    const second = route.request().url().includes('before=2')
    await route.fulfill({ json: second ? { deleted: [row('1', {})], more: false } : { deleted: [row('3', { whole: true, sources: ['4711'], allowed: allowed ? '2026-06-01T10:00:00Z' : null }), row('2', { reason: 'They asked' })], more: true } })
  })
  await page.route('**/records/deleted/*/allow', async (route) => {
    allowed = route.request().url()
    await route.fulfill({ status: 204 })
  })
  await open(page, '/records')
  await page.getByRole('link', { name: 'Deletions' }).click()
  const list = page.getByRole('list', { name: 'Deletions' })
  await expect(list.getByText('Number 93 · BambooHR number 4711')).toBeVisible()
  await expect(list.getByText('Pay history, Photo and voluntary details')).toBeVisible()
  await checkPage(page)
  await list.getByRole('button', { name: 'Allow again: Number 93' }).click()
  await page.getByRole('dialog', { name: 'Let an import bring this again?' }).getByRole('button', { name: 'Allow again' }).click()
  await expect(list.getByText('An import may bring it again since Jun 1, 2026')).toBeVisible()
  expect(allowed).toMatch(/\/3\/allow$/)
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: 'Download as a file' }).click()])
  expect(await readFile(await download.path(), 'utf8')).toContain('employee,bamboohr,kinds')
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(list.getByText('Number 91')).toBeVisible()
})

test('old entries of the log', async ({ page }) => {
  await confirmRules(page)
  let due = 1234
  let sent: Json = {}
  await page.route(`**${api}?*`, changing((json) => Object.assign(json, { logDue: due, logBefore: '2021-01-01', logSeen: 'abc' })))
  await page.route(`**${api}/log/delete`, async (route) => {
    sent = route.request().postDataJSON() as Json
    due = 0
    await route.fulfill({ json: { deleted: 1234 } })
  })
  await open(page, '/records')
  await page.getByRole('button', { name: 'Delete old entries' }).click()
  const dialog = page.getByRole('dialog', { name: 'Delete old entries' })
  await expect(dialog.getByText('1234 entries are from before Jan 1, 2021')).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Delete for good' })).toBeDisabled()
  await dialog.getByLabel(/^Type/).fill('1234')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Delete for good' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('button', { name: 'Delete old entries' })).toHaveCount(0)
  expect(sent).toEqual({ seen: 'abc', typed: '1234' })
})

test('holds and deletions are for administrators only, and can be read in Hebrew', async ({ page }) => {
  await confirmRules(page)
  await open(page, '/records/holds', 'he', 'dark')
  await expect(page.getByRole('heading', { level: 1, name: 'השהיות' })).toBeVisible()
  await checkPage(page)
  await page.goto('/records/deleted')
  await expect(page.getByRole('heading', { level: 1, name: 'מחיקות' })).toBeVisible()
  await checkPage(page)
  const { email } = await hire(page, 'Mei', `Lind${unique()}`)
  await signInAs(page, email)
  for (const path of ['/records/holds', '/records/deleted']) {
    await open(page, path)
    await expect(page.getByText('Only administrators see this page').first()).toBeVisible()
  }
})
