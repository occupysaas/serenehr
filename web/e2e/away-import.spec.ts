import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

// A step that can't be done says so soon.
test.use({ actionTimeout: 10_000 })

const letters = () => unique().replace(/\d/g, (d) => 'ghijklmnop'[Number(d)]!)
const digits = () => String(Math.floor(Math.random() * 1e12) + 1e6)
const secret = 'made-up-key-0123456789'
type Answer = { status: number; body: object }
const today = () => new Date().toISOString().slice(0, 10)
const shift = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString().slice(0, 10)
const reading = /\/imports\/bamboohr\/(time-off\/(layout|person|requests)|holidays)$/

/** An account whose two people are here already, with days off that accrue and hours by hand. */
async function company(page: Page) {
  const tag = letters()
  const [mei, jonas, vacation, sick, full, hand, holiday] = Array.from({ length: 7 }, digits) as [string, string, string, string, string, string, string]
  const site = `acme-${tag}`
  const field = (key: string, name: string, type = 'text') => ({ key, name, label: name, type, listed: true, options: null, never: false })
  const bring = async (site: string, ids: Record<string, string>) => {
    const snapshot = {
      site, total: Object.keys(ids).length, tables: [], rows: {}, more: {}, fields: [field('1', 'firstName'), field('2', 'lastName'), field('3', 'hireDate', 'date'), field('5', 'status', 'status')],
      people: Object.entries(ids).map(([id, firstName]) => ({ id, values: { firstName, lastName: tag, hireDate: '2024-02-01', status: 'Active' }, held: [] })),
    }
    const choices = { fields: { 1: 'firstName', 2: 'lastName', 3: 'hireDate' }, tables: {}, values: {}, sameName: false, gaps: true, sameSite: '-', seen: '' }
    const post = (path: string) => page.request.post(`/api/serenehr/1/imports/bamboohr${path}`, { multipart: { snapshot: JSON.stringify(snapshot), choices: JSON.stringify(choices) } })
    // Another test can be importing.
    await expect(async () => {
      const preview = await post('/preview')
      expect(preview.ok(), await preview.text()).toBe(true)
      choices.seen = ((await preview.json()) as { digest: string }).digest
      const done = await post('')
      expect(done.ok(), await done.text()).toBe(true)
    }).toPass({ timeout: 30_000 })
  }
  // The tests of people import from acme. They would be asked whether it is the same company as
  // this one, if nobody had come from acme before.
  await bring('acme', { [digits()]: 'Pia' })
  await bring(site, { [mei]: 'Mei', [jonas]: 'Jonas' })
  const made = async (path: string, data: object) => ((await (await page.request.post(`/api/serenehr/1/time-off/types${path}`, { data })).json()) as { id: string }).id
  const type = await made('', { name: `Vacation ${tag}`, units: 'days' })
  const policy = await made(`/${type}/policies`, { name: `Ours ${tag}`, kind: 'accruing', schedule: { every: 'month', carryOver: '01-01', levels: [{ after: 0, unit: 'days', amount: '2' }] } })
  const balance = (of: string, units: string, amount: string, kind: string) => ({ type: of, units, amount, used: '0', kind })
  const request = (id: string, person: string, state: string, day: string) => ({ id, person, type: vacation, typeName: `Vacation ${tag}`, units: 'days', state, start: day, end: day, created: '2025-11-01', amount: '1', days: [{ day, amount: '1' }], note: '', answer: '' })
  return {
    tag, site, type, policy, full,
    layout: { site, types: [{ id: vacation, name: `vacation ${tag}`, units: 'days' }, { id: sick, name: `Sick ${tag}`, units: 'hours' }],
      policies: [{ id: full, type: vacation, name: `Full-time ${tag}`, kind: 'accruing' }, { id: hand, type: sick, name: `By hand ${tag}`, kind: 'manual' }] },
    people: {
      [mei]: { balances: [balance(vacation, 'days', '12.5', 'accruing')], policies: [{ policy: full, type: vacation }], hidden: false },
      [jonas]: { balances: [balance(vacation, 'days', '3', 'accruing'), balance(sick, 'hours', '20.25', 'manual')], policies: [{ policy: full, type: vacation }, { policy: hand, type: sick }], hidden: false },
    } as Record<string, { balances: object[]; policies: object[]; hidden: boolean }>,
    requests: [request(digits(), mei, 'approved', shift(-400)), request(digits(), mei, 'approved', shift(40)), request(digits(), jonas, 'requested', shift(30))],
    holidays: [{ id: holiday, name: `Founders ${tag}`, start: '2031-03-01', end: null, public: true, countries: [], audience: { mode: 'ALL_EMPLOYEES', lists: [], specific: [], additional: [], exempt: [] }, pay: null }],
    mei, jonas,
  }
}
type Company = Awaited<ReturnType<typeof company>>

async function serve(page: Page, all: Company, spoil: Record<string, Answer[]> = {}) {
  const asked: { route: string; body: Record<string, unknown> }[] = []
  await page.route(reading, async (route) => {
    const name = reading.exec(route.request().url())![1]!
    const body = route.request().postDataJSON() as Record<string, unknown>
    asked.push({ route: name, body })
    const other = spoil[name]?.shift()
    if (other) return route.fulfill({ status: other.status, json: other.body })
    const answers: Record<string, () => object> = {
      'time-off/layout': () => all.layout,
      'time-off/person': () => all.people[body.person as string]!,
      'time-off/requests': () => ({ requests: all.requests.filter((q) => q.start.startsWith(String(body.year))) }),
      holidays: () => ({ holidays: all.holidays, pages: 1 }),
    }
    await route.fulfill({ json: answers[name]!() })
  })
  return asked
}
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 2, name, exact: true })
const next = (page: Page) => page.getByRole('button', { name: 'Next', exact: true }).click()
const person = (page: Page, name: string) => page.getByRole('list', { name: 'People in the account' }).locator('> li').filter({ has: page.getByText(name, { exact: true }) })
async function connect(page: Page, all: Company) {
  await page.getByLabel('Name of the account').fill(all.site)
  await page.getByLabel('API key').fill(secret)
  await next(page)
}
const path = '/people/import/bamboohr/time-off'

test('bring time off over', async ({ page }) => {
  test.setTimeout(90_000)
  const all = await company(page)
  const asked = await serve(page, all)
  const later: string[] = []
  page.on('request', (r) => { if (/time-off(\/report|\/preview)?$/.test(r.url())) later.push(r.postData() ?? '') })
  await open(page, '/people/import')
  await page.getByRole('link', { name: 'From BambooHR' }).click()
  await expect(heading(page, 'People and their history')).toBeVisible()
  await checkPage(page)
  await page.getByRole('link', { name: 'Import time off and holidays' }).click()
  await connect(page, all)

  await expect(heading(page, 'What to copy')).toBeFocused()
  await expect(page.getByLabel('Balances and requests')).toBeChecked()
  await expect(page.getByLabel('Notes of requests')).not.toBeChecked()
  await checkPage(page)
  await next(page)

  await expect(heading(page, 'What was found')).toBeFocused()
  await expect(page.getByText('Delete the key in BambooHR now')).toBeVisible()
  const waiting = page.getByRole('list', { name: 'Requests that wait for an answer' })
  await expect(waiting).toContainText(`Jonas ${all.tag}`)
  await expect(page.getByText('Notes of requests stay in BambooHR.')).toBeVisible()
  await checkPage(page)
  await next(page)

  // The policy that accrues needs an answer.
  await expect(heading(page, 'Where it goes')).toBeFocused()
  await expect(page.getByLabel(`vacation ${all.tag}`, { exact: true })).toHaveValue(all.type)
  await expect(page.getByLabel(`Sick ${all.tag}`, { exact: true })).toHaveValue('new')
  await next(page)
  await expect(page.getByText('Fill this in.')).toBeVisible()
  const policy = page.getByLabel(`Policy Full-time ${all.tag}`)
  await expect(policy).toBeFocused()
  await policy.selectOption('Keep the balance only')
  await expect(page.getByText('Nobody earns anything with it until you give them another policy.')).toBeVisible()
  await checkPage(page)
  await policy.selectOption(`Ours ${all.tag}`)
  await expect(page.getByLabel('Time is earned here from')).toHaveValue(shift(1))
  await checkPage(page)
  await next(page)

  await expect(heading(page, 'Preview')).toBeFocused()
  await expect(person(page, `Mei ${all.tag}`)).toContainText('0 days → 12.5 days')
  await expect(person(page, `Mei ${all.tag}`)).toContainText(`gets Ours ${all.tag}`)
  await expect(person(page, `Jonas ${all.tag}`)).toContainText('20.25 hours')
  await expect(person(page, `Jonas ${all.tag}`)).toContainText('It waits for an answer in BambooHR.')
  await expect(page.getByRole('list', { name: 'Holidays' })).toContainText(`Founders ${all.tag}`)
  await checkPage(page)
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(heading(page, 'Done')).toBeFocused()
  await checkPage(page)
  expect(asked.every((a) => a.body.key === secret)).toBe(true)
  expect(later.length).toBeGreaterThan(2)
  expect(later.join()).not.toContain(secret)

  // What everyone can see afterwards.
  const people = (await (await page.request.get('/api/v1/employees/directory', { headers: { Accept: 'application/json' } })).json()) as { employees: { id: string; firstName: string; lastName: string }[] }
  const mei = people.employees.find((p) => p.lastName === all.tag && p.firstName === 'Mei')!.id
  await open(page, `/people?employee=${mei}`)
  await page.getByRole('tab', { name: 'Time off' }).click()
  await expect(page.getByText('12.5 days').first()).toBeVisible()
  await expect(page.getByText('Imported from BambooHR').first()).toBeVisible()
})

test('gaps, a policy that only keeps the balance, and again', async ({ page }) => {
  test.setTimeout(90_000)
  const all = await company(page)
  all.people[all.jonas]!.hidden = true
  await serve(page, all, { 'time-off/person': [{ status: 429, body: { error: { message: 'x', fields: { reason: 'busy', wait: '1' } } } }] })
  await open(page, path)
  await connect(page, all)
  await page.getByLabel('Holidays', { exact: true }).uncheck()
  await next(page)
  await expect(page.getByRole('list', { name: 'The key can’t see their balances' })).toContainText(`Jonas ${all.tag}`)
  await next(page)
  await expect(page.getByText('Tick this to go on.')).toBeVisible()
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await page.getByLabel(`Policy Full-time ${all.tag}`).selectOption('Keep the balance only')
  await next(page)
  await expect(page.getByText('Nobody earns time with these policies')).toBeVisible()
  await expect(person(page, `Jonas ${all.tag}`)).toContainText('BambooHR didn’t show the balance.')
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(heading(page, 'Done')).toBeVisible()
  await expect(page.getByText('Nobody earns time with these policies')).toBeVisible()
  await page.getByRole('button', { name: 'Import again' }).click()
  await expect(page.getByLabel('API key')).toHaveValue('')
  await connect(page, all)
  await page.getByLabel('Holidays', { exact: true }).uncheck()
  await next(page)
  await page.getByLabel('Import although something is missing').check()
  await next(page)
  await next(page)
  await expect(page.getByRole('button', { name: 'Import', exact: true })).toBeDisabled()
})

test('after midnight it has to be read again', async ({ page }) => {
  test.setTimeout(60_000)
  const all = await company(page)
  const asked = await serve(page, all)
  await open(page, path)
  await connect(page, all)
  await next(page)
  await next(page)
  await page.getByLabel(`Policy Full-time ${all.tag}`).selectOption('Keep the balance only')
  await next(page)
  await expect(heading(page, 'Preview')).toBeVisible()
  await page.route(/\/time-off$/, (route) => route.fulfill({ status: 409, json: { error: { message: 'x', fields: { reason: 'day' } } } }))
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(page.getByText('A new day has begun since everything was read.')).toBeVisible()
  await checkPage(page)
  asked.length = 0
  await page.getByRole('button', { name: 'Read again' }).click()
  await expect(heading(page, 'Connect')).toBeFocused()
  expect(asked).toHaveLength(0)
})

test('only holidays, and who may do what', async ({ page }) => {
  test.setTimeout(60_000)
  const all = await company(page)
  await serve(page, all)
  const { email } = await hire(page, 'Rosa', `Days${letters()}`)
  const users = (await (await page.request.get('/api/v1/meta/users')).json()) as Record<string, { id: number; email: string }>
  const user = String(Object.values(users).find((u) => u.email.toLowerCase() === email)!.id)
  const made = await page.request.post('/api/serenehr/1/roles', { data: { name: `Days ${letters()}`, permissions: ['employees.add', 'holidays.manage'], members: [user], access: [] } })
  expect(made.ok(), await made.text()).toBe(true)
  await signInAs(page, email)
  await open(page, path)
  await connect(page, all)
  await expect(page.getByLabel('Balances and requests')).toBeDisabled()
  await expect(page.getByText('You may not change the time off of everyone.')).toBeVisible()
  await checkPage(page)
  await next(page)
  // There is nothing to choose for holidays.
  await next(page)
  await expect(heading(page, 'Preview')).toBeVisible()
  await expect(page.getByRole('list', { name: 'Holidays' })).toContainText(`Founders ${all.tag}`)
})

test('an account that nobody came from, and nobody who may not', async ({ page }) => {
  const all = await company(page)
  all.layout.site = `nobody-${all.tag}`
  await serve(page, all)
  await open(page, path)
  await connect(page, { ...all, site: `nobody-${all.tag}` })
  await expect(page.getByText('Nobody here came from this account yet. Import its people first.')).toBeVisible()
  // Before anybody came at all.
  await page.route(/\/imports\/bamboohr\/parts/, (route) => route.fulfill({ json: { people: [], from: 2026, today: today(), last: { people: null, timeOff: null, files: null }, can: { timeOff: true, newTypes: true, holidays: true, files: true } } }))
  await open(page, '/people/import/bamboohr')
  await expect(page.getByText('Import the people first.').first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Import time off and holidays' })).toHaveCount(0)
  await checkPage(page)
  const { email } = await hire(page, 'Mei', `Out${letters()}`)
  await signInAs(page, email)
  for (const at of ['/people/import/bamboohr', path]) {
    await page.goto(at)
    await expect(page.getByText('You can’t import people')).toBeVisible()
    await expect(page.locator('main input')).toHaveCount(0)
  }
})

for (const [locale, theme] of [['de', 'dark'], ['he', 'light']] as const) {
  test(`time off from BambooHR in ${locale}, ${theme}`, async ({ page }) => {
    test.setTimeout(60_000)
    const all = await company(page)
    const long = `<b>x</b> ${'Donaudampfschiff'.repeat(5)}`
    all.layout.types[1]!.name = `${long} נועה ${all.tag}`
    all.layout.policies[0]!.name = long
    all.people[all.mei]!.hidden = true
    await serve(page, all)
    await open(page, '/people/import/bamboohr', locale, theme)
    await checkPage(page)
    await page.locator(`main a[href="${path}"]`).click()
    await page.locator('main input').first().fill(all.site)
    await page.locator('main input').last().fill(secret)
    const forward = page.locator('main button[type=submit]')
    await forward.click()
    await expect(page.locator('main input[type=checkbox]')).toHaveCount(3)
    await checkPage(page)
    await forward.click()
    // The step before has three.
    await expect(page.locator('main input[type=checkbox]')).toHaveCount(1)
    await page.locator('main input[type=checkbox]').check()
    await checkPage(page)
    await forward.click()
    await expect(page.getByText('<b>x</b>').first()).toBeVisible()
    await page.locator('main select').nth(1).selectOption(all.policy)
    await checkPage(page)
    await forward.click()
    await expect(page.getByText(`Jonas ${all.tag}`).first()).toBeVisible()
    await checkPage(page)
  })
}
