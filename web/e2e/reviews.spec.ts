import { execFileSync } from 'node:child_process'
import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

const rounds = '/api/serenehr/1/review-rounds'

/** A department of its own, so that the people of other tests aren't in the round. */
async function team(page: Page) {
  const last = `Lind${unique()}`
  const name = `Workshop ${last}`
  expect((await page.request.put('/api/v1/meta/lists/department', { data: { options: [{ value: name }] } })).ok()).toBe(true)
  const noor = await hire(page, 'Noor', last)
  const ivo = await hire(page, 'Ivo', last)
  const mei = await hire(page, 'Mei', last)
  const move = async (id: string, date: string, manager?: string) =>
    expect((await page.request.post(`/api/v1/employees/${id}/tables/jobInfo`, { data: { date, department: name, ...(manager && { reportsTo: manager }) } })).ok()).toBe(true)
  await move(mei.id, '2020-01-01', noor.id)
  return { last, name, noor, ivo, mei, move }
}

/** Makes a round for a department, and returns its id. */
async function addRound(page: Page, name: string, department: string, start = true) {
  const options = (await (await page.request.get(`${rounds}/options`)).json()) as { departments: { id: string; name: string }[] }
  const year = new Date().getUTCFullYear()
  const form = { levels: [{ name: 'Below' }, { name: 'Meets' }, { name: 'Above' }], questions: [{ text: 'What went well?', asks: 'both', kind: 'text', required: true }], overall: true }
  const reply = await page.request.post(rounds, { data: {
    name, starts: `${year - 1}-01-01`, ends: `${year - 1}-12-31`, selfDue: `${year}-12-15`, managerDue: `${year}-12-29`,
    places: { departments: [options.departments.find((d) => d.name === department)!.id] },
    ...form,
  } })
  expect(reply.status()).toBe(201)
  const { id } = (await reply.json()) as { id: string }
  // It has copied the form of another test's round.
  expect((await page.request.patch(`${rounds}/${id}`, { data: { version: 1, ...form } })).ok()).toBe(true)
  if (start) expect((await page.request.post(`${rounds}/${id}/start`, { data: { version: 2 } })).status()).toBe(204)
  return id
}

const begin = (...args: string[]) => execFileSync('go', ['run', 'e2e/begin.go', ...args])

test('make a round, look at it and start it', async ({ page }) => {
  const { last, name } = await team(page)
  const title = `Year-end ${last}`
  const asked = `How does ${last} work with others?`
  await open(page, '/')
  if (await page.getByRole('button', { name: 'Menu' }).isVisible()) await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('link', { name: 'Reviews' }).click()
  await page.getByRole('button', { name: 'New round' }).click()
  const form = page.getByRole('dialog', { name: 'New round' })
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Fill this in.')).toHaveCount(1)
  await form.getByLabel('Name').fill(title)
  await form.getByLabel('Manager reviews due').fill('2020-01-01')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('This can’t be before the self-reviews are due.')).toBeVisible()
  await form.getByLabel('Manager reviews due').fill('2099-01-01')
  await checkPage(page)
  await form.getByRole('button', { name: 'Save' }).click()

  const round = page.getByRole('dialog', { name: title })
  await expect(round.getByText('Draft', { exact: true })).toBeVisible()
  await round.getByRole('button', { name: 'Choose people' }).click()
  const who = page.getByRole('dialog', { name: 'Choose people' })
  await who.getByLabel('Departments').fill(name)
  await who.getByRole('option', { name }).click()
  await checkPage(page)
  await who.getByRole('button', { name: 'Save' }).click()
  await expect(round.getByText('1 person', { exact: true })).toBeVisible()
  await expect(round.getByRole('listitem').filter({ hasText: `Mei ${last}` })).toContainText(`Manager’s review: Noor ${last}`)
  await checkPage(page)

  await round.getByRole('tab', { name: 'Questions' }).click()
  const questions = round.getByRole('list', { name: 'Questions' }).getByRole('listitem')
  const before = await questions.count()
  await round.getByRole('button', { name: 'Add a question' }).click()
  const question = page.getByRole('dialog', { name: 'Add a question' })
  await question.getByLabel('Question').fill(asked)
  await question.getByLabel('Who answers').selectOption('The manager')
  await question.getByLabel('Answered with').selectOption('The rating scale')
  await checkPage(page)
  await question.getByRole('button', { name: 'Save' }).click()
  await expect(questions).toHaveCount(before + 1)
  await questions.last().getByRole('button', { name: 'Move up' }).click()
  await expect(questions.nth(before - 1)).toContainText(asked)
  await expect(questions.nth(before - 1).getByRole('paragraph').first()).toBeFocused()
  await questions.first().getByRole('button', { name: 'Delete' }).click()
  await page.getByRole('dialog', { name: 'Delete this question?' }).getByRole('button', { name: 'Delete' }).click()
  await expect(questions).toHaveCount(before)
  await round.getByRole('button', { name: 'Change the scale' }).click()
  const scale = page.getByRole('dialog', { name: 'Rating scale' })
  await scale.getByRole('button', { name: 'Add a level' }).click()
  await scale.getByLabel('Level 4', { exact: true }).fill('Far above')
  await checkPage(page)
  await scale.getByRole('button', { name: 'Save' }).click()
  await expect(round.getByRole('list', { name: 'Rating scale' }).getByText('Far above')).toBeVisible()
  await checkPage(page)

  await round.getByRole('tab', { name: 'Dates' }).click()
  await expect(round.getByText('Jan 1, 2099')).toBeVisible()
  await round.getByRole('tab', { name: 'Preview' }).click()
  const manager = round.getByRole('region', { name: 'What the manager sees' })
  await expect(manager.getByText(asked)).toBeVisible()
  await expect(manager.getByText('Overall rating')).toBeVisible()
  await expect(round.getByRole('region', { name: 'What the person sees' }).getByText(asked)).toHaveCount(0)
  await checkPage(page)

  await round.getByRole('button', { name: 'Start' }).click()
  const start = page.getByRole('dialog', { name: 'Start this round?' })
  await expect(start.getByText('Nobody can write yet')).toBeVisible()
  await start.getByRole('button', { name: 'Start' }).click()
  await expect(round.getByText('Running', { exact: true })).toBeVisible()
  await round.getByRole('tab', { name: 'Questions' }).click()
  await expect(round.getByRole('button', { name: 'Add a question' })).toHaveCount(0)
  await round.getByRole('button', { name: 'Close' }).click()
  await expect(page.getByRole('listitem').filter({ hasText: title })).toContainText('1 person')
})

test('decide after the manager changed and somebody joined', async ({ page }) => {
  const { last, name, noor, ivo, mei, move } = await team(page)
  const title = `Year-end ${last}`
  const id = await addRound(page, title, name)
  begin(id, mei.id, 'manager', noor.id)
  const today = new Date().toISOString().slice(0, 10)
  await move(mei.id, today, ivo.id)
  await move(ivo.id, today, noor.id)
  await open(page, `/reviews?round=${id}`)
  const round = page.getByRole('dialog', { name: title })
  const row = (who: string) => round.getByRole('listitem').filter({ hasText: `${who} ${last}` }).first()
  await expect(round.getByText('Needs a decision: 2')).toBeVisible()
  const meis = round.getByRole('listitem').filter({ has: page.getByText(`Mei ${last}`, { exact: true }) })
  await expect(meis).toContainText(`The manager is now Ivo ${last}. Noor ${last} has begun to write.`)
  await checkPage(page)
  await meis.getByRole('button', { name: `Give to Ivo ${last}` }).click()
  const give = page.getByRole('dialog', { name: 'Give the review to somebody else?' })
  await expect(give).toContainText('What was written is kept, and only its writer sees it.')
  await checkPage(page)
  await give.getByRole('button', { name: 'Give to' }).click()
  await expect(meis).toContainText(`Manager’s review: Ivo ${last}`)
  await expect(meis).toContainText(`Notes: Noor ${last}`)
  await round.getByLabel('Show').selectOption('Only those to decide about')
  await expect(round.getByRole('listitem')).toHaveCount(1)
  await row('Ivo').getByRole('button', { name: 'Add' }).click()
  await expect(round.getByText('Nobody needs a decision.')).toBeVisible()
  await round.getByLabel('Show').selectOption('Everyone')

  await meis.getByRole('button', { name: `More for Mei ${last}` }).click()
  await page.getByRole('menuitem', { name: 'Choose who writes' }).click()
  const choose = page.getByRole('dialog', { name: 'Choose who writes' })
  await choose.getByLabel('Who writes').fill(`noor ${last}`)
  await choose.getByRole('option', { name: `Noor ${last}` }).click()
  await choose.getByRole('button', { name: 'Save' }).click()
  await expect(meis).toContainText(`Manager’s review: Noor ${last} (has begun)`)

  // Somebody else decided since the page was read.
  const now = ((await (await page.request.get(`${rounds}/${id}/people?search=Mei`)).json()) as { people: { seen: string }[] }).people[0]!
  expect((await page.request.post(`${rounds}/${id}/people/${mei.id}`, { data: { do: 'selfOnly', seen: now.seen } })).ok()).toBe(true)
  await meis.getByRole('button', { name: `More for Mei ${last}` }).click()
  await page.getByRole('menuitem', { name: 'Take out' }).click()
  await expect(round.getByText('Something about this person changed meanwhile.')).toBeVisible()
  await expect(meis).toContainText('No manager’s review')

  await round.getByRole('button', { name: 'End' }).click()
  await page.getByRole('dialog', { name: 'End this round?' }).getByRole('button', { name: 'End' }).click()
  await expect(round.getByText('Ended', { exact: true })).toBeVisible()
  await expect(meis.getByRole('button')).toHaveCount(0)
  await round.getByRole('button', { name: 'Open again' }).click()
  await page.getByRole('dialog', { name: 'Open this round again?' }).getByRole('button', { name: 'Open again' }).click()
  await expect(round.getByText('Running', { exact: true })).toBeVisible()
})

test('what a manager, an earlier one and the person see', async ({ page }) => {
  const { last, name, noor, ivo, mei, move } = await team(page)
  const title = `Year-end ${last}`
  await move(mei.id, new Date().toISOString().slice(0, 10), ivo.id)
  await addRound(page, title, name)
  await signInAs(page, noor.email)
  await open(page, '/reviews')
  await expect(page.getByRole('tab')).toHaveText(['To write'])
  await page.getByRole('button', { name: `Mei ${last}` }).click()
  const note = page.getByRole('dialog', { name: `Mei ${last}` })
  await expect(note).toContainText('a short note')
  await expect(note).toContainText('You can’t write here yet.')
  await checkPage(page)

  await signInAs(page, ivo.email)
  await open(page, '/reviews', 'en', 'dark')
  await page.getByRole('button', { name: `Mei ${last}` }).click()
  await expect(page.getByRole('dialog', { name: `Mei ${last}` }).getByText('What went well?')).toBeVisible()
  await checkPage(page)

  await signInAs(page, mei.email)
  await open(page, '/reviews')
  await expect(page.getByRole('tab')).toHaveText(['To write', 'About me'])
  await page.getByRole('tab', { name: 'About me' }).click()
  const about = page.getByRole('listitem').filter({ hasText: title })
  await expect(about).toContainText(`Ivo ${last} writes about you.`)
  await expect(about).toContainText(`Noor ${last}`)
  await checkPage(page)
})

test('a change that came too late keeps what was typed', async ({ page }) => {
  const { last, name } = await team(page)
  const id = await addRound(page, `Year-end ${last}`, name, false)
  await open(page, `/reviews?round=${id}`)
  const round = page.getByRole('dialog', { name: `Year-end ${last}` })
  await round.getByRole('tab', { name: 'Dates' }).click()
  await round.getByRole('button', { name: 'Change' }).click()
  const form = page.getByRole('dialog', { name: 'Name and dates' })
  await form.getByLabel('Name').fill('What I typed')
  expect((await page.request.patch(`${rounds}/${id}`, { data: { version: 2, name: `Theirs ${last}` } })).ok()).toBe(true)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Somebody else changed the round meanwhile.')).toBeVisible()
  await expect(form.getByLabel('Name')).toHaveValue('What I typed')
  await form.getByRole('button', { name: 'Show how it is now' }).click()
  await expect(form.getByLabel('Name')).toHaveValue(`Theirs ${last}`)
})

test('several people run a round', async ({ page }) => {
  const { last, name, noor, ivo, mei, move } = await team(page)
  const title = `Year-end ${last}`
  const id = await addRound(page, title, name, false)
  await open(page, `/reviews?round=${id}`)
  const round = page.getByRole('dialog', { name: title })
  const change = async (data: object) => {
    const { version } = (await (await page.request.get(`${rounds}/${id}`)).json()) as { version: number }
    expect((await page.request.patch(`${rounds}/${id}`, { data: { version, ...data } })).ok()).toBe(true)
  }
  const question = (text: string) => ({ text, asks: 'both', kind: 'text', required: true })

  // While a question moves, no other can be opened: it would be replaced when the new ones come.
  await round.getByRole('tab', { name: 'Questions' }).click()
  await change({ questions: [question('One?'), question('Two?')] })
  await page.reload()
  await round.getByRole('tab', { name: 'Questions' }).click()
  let go = () => {}
  const wait = new Promise<void>((done) => (go = done))
  await page.route(`**${rounds}/${id}`, async (route) => {
    if (route.request().method() === 'GET') await wait
    await route.continue()
  })
  await round.getByRole('button', { name: 'Move down' }).first().click()
  await expect(round.getByRole('button', { name: 'Change', exact: true }).first()).toBeDisabled()
  await expect(round.getByRole('button', { name: 'Add a question' })).toBeDisabled()
  go()
  await expect(round.getByRole('list', { name: 'Questions' }).getByRole('listitem').first()).toContainText('Two?')
  await expect(round.getByRole('button', { name: 'Change', exact: true }).first()).toBeEnabled()
  await page.unroute(`**${rounds}/${id}`)

  // Somebody else changed the draft since: it isn't deleted or started unseen.
  for (const [what, dialog] of [['Delete', 'Delete this round?'], ['Start', 'Start this round?']] as const) {
    if (what === 'Delete') {
      await round.getByRole('button', { name: 'More for this round' }).click()
      await page.getByRole('menuitem', { name: 'Delete' }).click()
    } else await round.getByRole('button', { name: 'Start' }).click()
    await change({ questions: [question(`After ${what}?`)] })
    const step = page.getByRole('dialog', { name: dialog })
    await step.getByRole('button', { name: what }).click()
    await expect(step.getByText('Somebody else changed the round meanwhile.')).toBeVisible()
    await expect(round.getByRole('list', { name: 'Questions' })).toContainText(`After ${what}?`)
    if (what === 'Delete') await step.getByRole('button', { name: 'Cancel' }).click()
    else await step.getByRole('button', { name: what }).click()
  }
  await expect(round.getByText('Running', { exact: true })).toBeVisible()

  // Who was taken out, and isn't on the page now, can be added again.
  await round.getByRole('tab', { name: 'People' }).click()
  await round.getByRole('button', { name: `More for Mei ${last}` }).click()
  await page.getByRole('menuitem', { name: 'Take out' }).click()
  await expect(round.getByText('Not in the round')).toBeVisible()
  await round.getByLabel('Show').selectOption('Only those to decide about')
  await expect(round.getByText('Nobody needs a decision.')).toBeVisible()
  const add = async () => {
    await round.getByRole('button', { name: 'Add someone' }).click()
    const dialog = page.getByRole('dialog', { name: 'Add someone' })
    await dialog.getByLabel('Person').fill(`mei ${last}`)
    await dialog.getByRole('option', { name: `Mei ${last}` }).click()
    await dialog.getByRole('button', { name: 'Save' }).click()
    return dialog
  }
  await expect(await add()).toHaveCount(0)
  const again = await add()
  await expect(again.getByText('This person is in the round already.')).toBeVisible()
  await again.getByRole('button', { name: 'Cancel' }).click()
  await page.getByRole('button', { name: 'Discard' }).click()

  // A begun review whose writer can't go on is given away with the same explanation.
  begin(id, mei.id, 'manager', noor.id)
  await move(mei.id, new Date().toISOString().slice(0, 10), ivo.id)
  expect((await page.request.post(`/api/v1/employees/${noor.id}/tables/employmentStatus`, { data: { date: new Date().toISOString().slice(0, 10), employmentStatus: 'Terminated' } })).ok()).toBe(true)
  await round.getByLabel('Show').selectOption('Everyone')
  await expect(round.getByText(`Noor ${last} had begun to write and can’t go on.`)).toBeVisible()
  await round.getByRole('button', { name: `Give to Ivo ${last}` }).click()
  await expect(page.getByRole('dialog', { name: 'Give the review to somebody else?' })).toContainText(`Noor ${last} has begun to write.`)
})

test('who runs a round that they are in', async ({ page }) => {
  const { last, name, noor, ivo, move } = await team(page)
  await move(noor.id, '2020-01-01', ivo.id)
  const users = (await (await page.request.get('/api/v1/meta/users')).json()) as Record<string, { email: string }>
  const number = Object.entries(users).find(([, u]) => u.email === noor.email)![0]
  const access = ['jobTitle', 'department', 'division', 'location', 'supervisor', 'hireDate', 'employmentHistoryStatus'].map((field) => ({ scope: 'everyone', field, level: 'view' }))
  expect((await page.request.post('/api/serenehr/1/roles', { data: { name: `Reviews ${unique()}`, members: [number], permissions: ['reviews.manage'], access } })).ok()).toBe(true)
  const id = await addRound(page, `Year-end ${last}`, name, false)
  await signInAs(page, noor.email)
  await open(page, `/reviews?round=${id}`)
  const round = page.getByRole('dialog', { name: `Year-end ${last}` })
  const own = round.getByRole('listitem').filter({ has: page.getByText(`Noor ${last}`, { exact: true }) })
  await own.getByRole('button', { name: `More for Noor ${last}` }).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Take out'])
  await page.keyboard.press('Escape')
  await round.getByRole('button', { name: 'Start' }).click()
  await page.getByRole('dialog', { name: 'Start this round?' }).getByRole('button', { name: 'Start' }).click()
  await expect(round.getByText('Running', { exact: true })).toBeVisible()
  await round.getByRole('button', { name: 'Close' }).click()
  await expect(page.getByRole('tab')).toHaveText(['To write', 'About me', 'Rounds'])
  await expect(page.getByRole('tab', { name: 'Rounds' })).toHaveAttribute('aria-selected', 'true')
  await page.getByRole('tab', { name: 'About me' }).click()
  await expect(page.getByText(`Ivo ${last} writes about you.`)).toBeVisible()
})

test('without access to everyone’s job the page says what is missing', async ({ page }) => {
  const { noor } = await team(page)
  const users = (await (await page.request.get('/api/v1/meta/users')).json()) as Record<string, { email: string }>
  const number = Object.entries(users).find(([, u]) => u.email === noor.email)![0]
  expect((await page.request.post('/api/serenehr/1/roles', { data: { name: `Reviews ${unique()}`, members: [number], permissions: ['reviews.manage'], access: [{ scope: 'everyone', field: 'jobTitle', level: 'view' }] } })).ok()).toBe(true)
  await signInAs(page, noor.email)
  await open(page, '/reviews')
  await expect(page.getByText('Department, Division, Location, Manager, Hire date, Employment status')).toBeVisible()
  await expect(page.getByRole('button', { name: 'New round' })).toHaveCount(0)
  await checkPage(page)
})

for (const [locale, theme] of [['de', 'light'], ['he', 'dark']] as const)
  test(`long names in ${locale}, ${theme}`, async ({ page }) => {
    const { last, name, noor, ivo, mei, move } = await team(page)
    const title = `Jahresgespräche-und-Zielvereinbarungen-${'sehr'.repeat(12)}-${last}`
    expect((await page.request.post(`/api/v1/employees/${ivo.id}`, { data: { firstName: `Maximiliana-Alexandrina-${'Ivo'.repeat(10)}` } })).ok()).toBe(true)
    const id = await addRound(page, title, name)
    begin(id, mei.id, 'manager', noor.id)
    await move(mei.id, new Date().toISOString().slice(0, 10), ivo.id)
    await open(page, `/reviews?round=${id}`, locale, theme)
    const round = page.getByRole('dialog', { name: title })
    await expect(round.getByRole('listitem').first()).toBeVisible()
    for (const tab of await round.getByRole('tab').all()) {
      await tab.click()
      await checkPage(page)
    }
  })
