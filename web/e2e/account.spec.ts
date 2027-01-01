import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

// A step that can't be done says so soon.
test.use({ actionTimeout: 10_000 })

/** Without an n, or it could have "iban" or "bank" in it, which looks like the number of a document. */
const letters = () => unique().replace(/\d/g, (d) => 'ghijklmopq'[Number(d)]!)
/** An id as BambooHR has them, that no other test has. */
const digits = () => String(Math.floor(Math.random() * 1e12) + 1e6)
const secret = 'made-up-key-0123456789'
type Values = Record<string, string | null>
type Answer = { status: number; body: object }

const field = (key: string, name: string, label: string, type = 'text', more: object = {}) => ({ key, name, label, type, listed: true, options: null, never: false, ...more })
const refused = (status: number, reason: string, more: object = {}): Answer => ({ status, body: { error: { message: 'x', fields: { reason, ...more } } } })

/** A made-up account with two people, a field and a table of its own, and a status that we don't have. */
function company(tag = letters()) {
  const [mei, jonas, pet, kit, item, given] = Array.from({ length: 6 }, digits) as [string, string, string, string, string, string]
  return {
    tag, pet, mei, jonas, kit: `kit${kit}`,
    fields: [
      field('1', 'firstName', 'First name'), field('2', 'lastName', 'Last name'), field('3', 'hireDate', 'Hire date', 'date'), field('4', 'city', 'City'),
      field('5', 'status', 'Status', 'status'), field('6', 'ssn', 'SSN', 'text', { never: true }),
      field(pet, `custom${pet}`, `Pet ${tag}`, 'text', { listed: false }), field(`${pet}9`, `custom${pet}9`, 'Passport number', 'text', { listed: false }),
    ],
    tables: [
      { name: 'employmentStatus', label: 'Employment status', dated: true, never: false, columns: [field('20', 'date', 'Date', 'date'), field('21', 'employmentStatus', 'Status', 'list')] },
      { name: `kit${kit}`, label: `Kit ${tag}`, dated: false, never: false, columns: [field(item, `item${item}`, 'Item'), field(given, `given${given}`, 'Given', 'date')] },
    ],
    people: [
      { id: mei, values: { firstName: 'Mei', lastName: tag, hireDate: '2024-02-01', city: 'Bonn', status: 'Active' } as Values, held: [] },
      { id: jonas, values: { firstName: 'Jonas', lastName: tag, hireDate: '2025-03-01', status: 'Active' } as Values, held: ['city'] },
    ],
    own: { [mei]: { [`custom${pet}`]: 'Cat' }, [jonas]: { [`custom${pet}`]: null } } as Record<string, Values>,
    rows: {
      employmentStatus: [{ id: digits(), person: mei, values: { date: '2024-02-01', employmentStatus: `Seasonal ${tag}` } }, { id: digits(), person: jonas, values: { date: '2025-03-01', employmentStatus: 'Full-Time' } }],
      [`kit${kit}`]: [{ id: digits(), person: mei, values: { [`item${item}`]: 'Laptop', [`given${given}`]: '2024-02-02' } }],
    } as Record<string, { id: string; person: string; values: Values }[]>,
  }
}

/** Answers the four reading routes. `spoil` has other answers for the next requests of a route. */
async function serve(page: Page, all: ReturnType<typeof company>, spoil: Record<string, Answer[]> = {}) {
  const asked: { route: string; body: Record<string, unknown> }[] = []
  await page.route(/\/imports\/bamboohr\/(layout|people|table|person)$/, async (route) => {
    const name = route.request().url().split('/').at(-1)!
    const body = route.request().postDataJSON() as Record<string, unknown>
    asked.push({ route: name, body })
    const other = spoil[name]?.shift()
    if (other) return route.fulfill({ status: other.status, json: other.body })
    const answers: Record<string, () => object> = {
      layout: () => ({ site: 'acme', fields: all.fields, tables: all.tables }),
      people: () => ({ people: all.people, next: null, total: all.people.length }),
      table: () => ({ rows: all.rows[body.table as string] ?? [], more: [], hidden: false }),
      person: () => ({ values: Object.fromEntries(Object.entries(all.own[body.person as string] ?? {}).filter(([k]) => (body.fields as string[]).includes(k))), hidden: false }),
    }
    await route.fulfill({ json: answers[name]!() })
  })
  return asked
}
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 2, name, exact: true })
const next = (page: Page) => page.getByRole('button', { name: 'Next', exact: true }).click()
const person = (page: Page, name: string) => page.getByRole('list', { name: 'People in the account' }).locator('> li').filter({ has: page.getByText(name, { exact: true }) })
const count = (page: Page, name: string) => page.getByRole('definition').and(page.getByLabel(name, { exact: true }))
async function connect(page: Page) {
  await page.getByLabel('Name of the account').fill('acme')
  await page.getByLabel('API key').fill(secret)
  await next(page)
}

test('bring a company over, and again', async ({ page }) => {
  test.setTimeout(60_000)
  const all = company()
  const asked = await serve(page, all)
  const later: string[] = []
  page.on('request', (r) => { if (/bamboohr(\/report|\/preview)?$/.test(r.url())) later.push(r.postData() ?? '') })
  await open(page, '/people')
  await page.getByRole('link', { name: 'Import' }).click()
  await checkPage(page)
  await page.getByRole('link', { name: 'From BambooHR' }).click()
  await page.getByRole('link', { name: 'Import people', exact: true }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Import from BambooHR' })).toBeVisible()
  await next(page)
  await expect(page.getByText('Fill this in.')).toHaveCount(2)
  await expect(page.getByLabel('API key')).toHaveAttribute('type', 'password')
  await checkPage(page)
  await connect(page)

  // Ours are ticked. Others are only a proposal.
  await expect(heading(page, 'What to copy')).toBeFocused()
  await expect(page.getByLabel('City')).toBeChecked()
  await expect(page.getByLabel(`Pet ${all.tag}`)).not.toBeChecked()
  await expect(page.getByText('This looks like the number of a document.')).toBeVisible()
  await expect(page.getByText('SSN')).toBeVisible()
  await page.getByLabel('All other fields and tables').check()
  await expect(page.getByLabel(`Pet ${all.tag}`)).toBeChecked()
  await expect(page.getByLabel('Passport number')).not.toBeChecked()
  await checkPage(page)
  await next(page)

  // The gap has to be accepted.
  await expect(heading(page, 'What was found')).toBeFocused()
  await expect(page.getByText('Delete the key in BambooHR now')).toBeVisible()
  await expect(page.getByRole('row', { name: /^City 1 1$/ }).first()).toBeVisible()
  await checkPage(page)
  await next(page)
  await expect(page.getByText('Tick this to go on.')).toBeVisible()
  await page.getByLabel('Import although something is missing').check()
  await next(page)

  await expect(heading(page, 'Where it goes')).toBeFocused()
  await expect(page.getByLabel('City')).toHaveValue('city')
  await expect(page.getByLabel(`Pet ${all.tag}`)).toHaveValue('new')
  await expect(page.getByLabel('Name of the new table')).toHaveValue(`Kit ${all.tag}`)
  await checkPage(page)
  await next(page)

  // A new status needs an answer.
  await expect(heading(page, 'Values')).toBeFocused()
  await expect(page.getByLabel(`Seasonal ${all.tag}`)).toHaveValue('')
  await page.getByLabel(`Seasonal ${all.tag}`).selectOption('Add it to the list')
  await page.getByLabel('Do these people still work here?').selectOption('Yes, they work here')
  await checkPage(page)
  await next(page)

  await expect(heading(page, 'Preview')).toBeFocused()
  await expect(count(page, 'New')).toHaveText('2')
  await expect(person(page, `Mei ${all.tag}`)).toContainText(`Pet ${all.tag}: Cat`)
  await expect(person(page, `Mei ${all.tag}`)).toContainText(`Seasonal ${all.tag}`)
  await expect(person(page, `Mei ${all.tag}`)).toContainText('Item: Laptop')
  await expect(page.getByRole('list', { name: 'New fields and tables' })).toContainText(`Kit ${all.tag}`)
  await checkPage(page)
  await page.getByRole('link', { name: 'SERENEHR' }).click()
  await page.getByRole('button', { name: 'Keep editing' }).click()
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(heading(page, 'Done')).toBeFocused()
  await checkPage(page)

  // The key was only in what was read.
  expect(asked.every((a) => a.body.key === secret)).toBe(true)
  expect(later.length).toBeGreaterThan(3)
  expect(later.join()).not.toContain(secret)
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, location.href, history.state]))).not.toContain(secret)

  // The second time everything is known.
  await page.getByRole('button', { name: 'Import again' }).click()
  await expect(page.getByLabel('API key')).toHaveValue('')
  await connect(page)
  await expect(page.getByLabel(`Pet ${all.tag}`)).toBeChecked()
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await expect(page.getByLabel(`Pet ${all.tag}`)).not.toHaveValue('new')
  await next(page)
  await expect(count(page, 'The same')).toHaveText('2')
  await expect(page.getByRole('button', { name: 'Import', exact: true })).toBeDisabled()

  // Something was corrected there.
  await page.getByRole('link', { name: 'SERENEHR' }).click()
  await page.getByRole('button', { name: 'Discard' }).click()
  all.rows[all.kit]![0]!.values[all.tables[1]!.columns[0]!.name] = 'Phone'
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await next(page)
  await expect(person(page, `Mei ${all.tag}`)).toContainText('Item: Laptop → Phone')
})

test('waiting, stopping and another key', async ({ page }) => {
  const all = company()
  const down = refused(502, 'down')
  const asked = await serve(page, all, { layout: [refused(422, 'key')], people: [refused(429, 'busy', { wait: '2' })], table: [refused(422, 'forbidden')], person: [refused(429, 'busy', { wait: '600' }), down] })
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  await expect(page.getByText('BambooHR doesn’t accept this key.')).toBeVisible()
  await expect(page.getByLabel('API key')).toBeFocused()
  await next(page)
  await page.getByLabel(`Pet ${all.tag}`).check()
  await next(page)
  await expect(heading(page, 'Reading')).toBeFocused()
  await expect(page.getByText('BambooHR asks to wait.')).toBeVisible()
  await checkPage(page)

  // A refused key starts again.
  await expect(page.getByText('This key may not read this.')).toBeVisible()
  await expect(heading(page, 'Connect')).toBeVisible()
  await expect(page.getByLabel('API key')).toHaveValue('')
  await page.getByLabel('API key').fill(`${secret}x`)
  await next(page)
  // What was ticked stays.
  await expect(page.getByLabel(`Pet ${all.tag}`)).toBeChecked()
  asked.length = 0
  await next(page)
  await expect(page.getByText('Goes on in about 600 seconds.')).toBeVisible()
  expect(asked.map((a) => a.route)).toEqual(['people', 'table', 'person'])
  await page.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText('Stopped. What was read is still here.')).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(heading(page, 'What was found')).toBeVisible({ timeout: 15_000 })
  expect(asked.filter((a) => a.route === 'people')).toHaveLength(1)
  expect(asked.at(-1)!.body.key).toBe(`${secret}x`)
})

test('an account that had another name', async ({ page }) => {
  const all = company()
  await serve(page, all)
  const sent: string[] = []
  await page.route(/\/imports\/bamboohr\/report$/, async (route) => {
    sent.push(route.request().postData() ?? '')
    const reply = await route.fetch()
    await route.fulfill({ response: reply, json: { ...((await reply.json()) as object), otherSite: 'old-acme' } })
  })
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await expect(page.getByText('Fill this in.')).toBeVisible()
  await page.getByLabel('Is it the same company as old-acme?').selectOption('No, another company')
  await checkPage(page)
  await expect.poll(() => sent.at(-1)).toContain('"sameSite":"-"')
  await next(page)
  await expect(heading(page, 'Where it goes')).toBeVisible()
})

test('answers stay, and late ones don’t count', async ({ page }) => {
  const all = company()
  // Nobody knows this name for the status, so it is matched by hand.
  const status = all.tables[0]!.columns[1]!
  status.name = 'kindOfWork'
  for (const row of all.rows.employmentStatus!) row.values.kindOfWork = row.values.employmentStatus!
  await serve(page, all)
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  const column = page.getByRole('group', { name: 'Table: Employment status' }).getByLabel('Status')
  await expect(column).not.toBeChecked()
  await column.check()
  await page.getByLabel(`Pet ${all.tag}`).check()

  // Another account has other fields with the same numbers.
  await page.getByRole('button', { name: 'Back' }).click()
  await page.unrouteAll()
  await serve(page, all)
  await page.route(/\/imports\/bamboohr\/layout$/, (route) => route.fulfill({ json: { site: route.request().postDataJSON().site, fields: all.fields, tables: all.tables } }))
  await page.getByLabel('Name of the account').fill('acme-two')
  await next(page)
  await expect(page.getByLabel(`Pet ${all.tag}`)).not.toBeChecked()
  await page.getByRole('button', { name: 'Back' }).click()
  await connect(page)
  await column.check()
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await page.getByRole('combobox', { name: 'Status', exact: true }).selectOption('Employment status')

  // Back while the preview is on its way.
  let go = () => {}
  const held = new Promise<void>((then) => (go = then))
  await page.route(/\/imports\/bamboohr\/preview$/, async (route) => {
    await held
    await route.fallback()
  }, { times: 1 })
  await next(page)
  await page.getByRole('button', { name: 'Back' }).click()
  await expect(heading(page, 'What was found')).toBeVisible()
  const late = page.waitForResponse(/\/imports\/bamboohr\/preview$/)
  go()
  await late
  await next(page)
  await expect(heading(page, 'Where it goes')).toBeVisible()

  // Answers are still there after a look at the matches.
  await next(page)
  await page.getByLabel(`Seasonal ${all.tag}`).selectOption('Add it to the list')
  await page.getByLabel('Do these people still work here?').selectOption('Yes, they work here')
  await page.getByRole('button', { name: 'Back' }).last().click()
  await expect(heading(page, 'Where it goes')).toBeVisible()
  await next(page)
  await expect(page.getByLabel(`Seasonal ${all.tag}`)).toHaveValue('add')
  await next(page)
  await expect(person(page, `Mei ${all.tag}`)).toContainText(`Employment status: Seasonal ${all.tag}`)
})

test('people who are here already are only linked', async ({ page }) => {
  const all = company()
  all.fields.push(field('8', 'employeeNumber', 'Employee #'))
  all.people = [all.people[0]!]
  all.people[0]!.values.employeeNumber = all.tag
  all.tables = []
  expect((await page.request.post('/api/v1/employees', { data: { firstName: 'Mei', lastName: all.tag, employeeNumber: all.tag, city: 'Bonn', hireDate: '2024-02-01' } })).ok()).toBe(true)
  await serve(page, all)
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  await next(page)
  await next(page)
  await next(page)
  await expect(count(page, 'The same')).toHaveText('1')
  await expect(page.getByText('The import remembers who is who')).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(heading(page, 'Done')).toBeVisible()
})

test('who may add people but isn’t an administrator', async ({ page }) => {
  const all = company()
  await serve(page, all)
  const { email } = await hire(page, 'Rosa', `Office${letters()}`)
  const users = (await (await page.request.get('/api/v1/meta/users')).json()) as Record<string, { id: number; email: string }>
  const user = String(Object.values(users).find((u) => u.email.toLowerCase() === email)!.id)
  const names = ['firstName', 'lastName', 'hireDate', 'city']
  const made = await page.request.post('/api/serenehr/1/roles', { data: { name: `Office ${letters()}`, permissions: ['employees.add'], members: [user], access: names.map((f) => ({ scope: 'everyone', field: f, level: 'edit' })) } })
  expect(made.ok(), await made.text()).toBe(true)
  await signInAs(page, email)
  await open(page, '/people/import/bamboohr/people')
  await connect(page)
  await expect(page.getByLabel('City')).toBeChecked()
  await expect(page.getByLabel(`Pet ${all.tag}`)).toHaveCount(0)
  await expect(page.getByText('Only an administrator can add these.')).toBeVisible()
  await checkPage(page)
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await next(page)
  await expect(count(page, 'New')).toHaveText('2')
})

test('who may not add people can’t connect', async ({ page }) => {
  const { email } = await hire(page, 'Mei', `Out${letters()}`)
  await signInAs(page, email)
  for (const path of ['/people/import', '/people/import/file', '/people/import/bamboohr/people']) {
    await page.goto(path)
    await expect(page.getByText('You can’t import people')).toBeVisible()
    await expect(page.locator('main input')).toHaveCount(0)
  }
})

for (const [locale, theme] of [['de', 'dark'], ['he', 'light']] as const) {
  test(`from BambooHR in ${locale}, ${theme}`, async ({ page }) => {
    const all = company()
    const long = `<b>x</b> ${'Donaudampfschiff'.repeat(5)}`
    all.fields.at(-2)!.label = `${long} נועה`
    all.tables[1]!.label = long
    all.people[0]!.values.firstName = long
    await serve(page, all)
    await open(page, '/people/import', locale, theme)
    await checkPage(page)
    await page.locator('main a[href="/people/import/bamboohr"]').click()
    await page.locator('main a[href="/people/import/bamboohr/people"]').click()
    await page.locator('main input').first().fill('acme')
    await page.locator('main input').last().fill(secret)
    const forward = page.locator('main button[type=submit]')
    await forward.click()
    await page.locator('#all-others').check()
    await checkPage(page)
    await forward.click()
    await page.locator('main input[type=checkbox]').last().check()
    await checkPage(page)
    await forward.click()
    await expect(page.locator('main select').first()).toHaveValue('firstName')
    await checkPage(page)
    await forward.click()
    await expect(page.getByText(`Seasonal ${all.tag}`).first()).toBeVisible()
    await page.locator('main select:not([hidden])').last().selectOption('add')
    await page.locator('main select').last().selectOption('yes')
    await checkPage(page)
    await page.locator('main form:visible button[type=submit]').click()
    await expect(page.getByText('<b>x</b>').first()).toBeVisible()
    await checkPage(page)
  })
}
