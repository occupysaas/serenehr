import { expect, request, test, type Browser, type Page } from '@playwright/test'
import { checkPage, giveDays, hire, open, signInAs, unique } from './helpers'
import { password } from './setup'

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

const shortForm = { levels: [{ name: 'Below' }, { name: 'Meets' }, { name: 'Above' }], questions: [{ text: 'What went well?', asks: 'both', kind: 'text', required: true }], overall: true }

/** Makes a round for a department, and returns its id. */
async function addRound(page: Page, name: string, department: string, start = true, due?: [self: string, manager: string]) {
  const options = (await (await page.request.get(`${rounds}/options`)).json()) as { departments: { id: string; name: string }[] }
  const year = new Date().getUTCFullYear()
  const reply = await page.request.post(rounds, { data: {
    name, starts: `${year - 1}-01-01`, ends: `${year - 1}-12-31`, selfDue: due?.[0] ?? `${year}-12-15`, managerDue: due?.[1] ?? `${year}-12-29`,
    places: { departments: [options.departments.find((d) => d.name === department)!.id] },
    ...shortForm,
  } })
  expect(reply.status()).toBe(201)
  const { id } = (await reply.json()) as { id: string }
  // It has copied the form of another test's round.
  expect((await page.request.patch(`${rounds}/${id}`, { data: { version: 1, ...shortForm } })).ok()).toBe(true)
  if (start) expect((await page.request.post(`${rounds}/${id}/start`, { data: { version: 2 } })).status()).toBe(204)
  return id
}

interface Paper { version: number; questions: { id: string }[]; overall: boolean }

/** Writes as somebody else, without the page. With `final` it is finalized. */
async function writes(page: Page, email: string, paper: string, text: string, final = false) {
  // Without the cookie of the other tests, whose session signing in would end.
  const as = await request.newContext({ baseURL: new URL(page.url()).origin, storageState: { cookies: [], origins: [] } })
  expect((await as.post('/api/serenehr/1/session', { data: { email, password } })).ok()).toBe(true)
  const path = `/api/serenehr/1/reviews/${paper}`
  const { version, questions, overall } = (await (await as.get(path)).json()) as Paper
  const note = paper.endsWith('note')
  const saved = await as.patch(path, { data: { version, save: unique(), ...(note ? { note: text } : { answers: questions.map((q) => ({ question: q.id, text })) }), ...(overall && { rating: 1 }) } })
  expect(saved.status()).toBe(200)
  if (final) expect((await as.post(`${path}/final`, { data: { version: version + 1 } })).status()).toBe(200)
  await as.dispose()
}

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

  // It has copied the form of whichever round of another test is the latest.
  const id = new URL(page.url()).searchParams.get('round')
  const { version } = (await (await page.request.get(`${rounds}/${id}`)).json()) as { version: number }
  expect((await page.request.patch(`${rounds}/${id}`, { data: { version, ...shortForm } })).ok()).toBe(true)
  await page.reload()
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
  await questions.last().getByRole('button', { name: 'Delete' }).click()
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
  await open(page, '/')
  await writes(page, noor.email, `${id}/${mei.id}/manager`, 'Begun')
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
  await page.getByRole('link', { name: `Mei ${last}` }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Note')
  await expect(page.getByText('a short note about it')).toBeVisible()
  await page.getByLabel('Your note').fill('She built the depot.')
  await expect(page.getByText('Saved', { exact: true })).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Finalize' }).click()
  const dialog = page.getByRole('dialog', { name: 'Finalize this note?' })
  await expect(dialog).toContainText(`Mei ${last} isn’t shown it`)
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Finalize' }).click()
  await expect(page.getByText('Whoever writes the manager’s review can read it.')).toBeVisible()
  await expect(page.getByText('She built the depot.')).toBeVisible()

  await signInAs(page, ivo.email)
  await open(page, '/reviews', 'en', 'dark')
  await page.getByRole('link', { name: `Mei ${last}` }).click()
  await expect(page.getByLabel('What went well?')).toBeVisible()
  const notes = page.getByRole('group').filter({ hasText: 'Notes' })
  if (!(await notes.getByText('She built the depot.').isVisible())) await notes.getByText('Notes').click()
  await expect(notes.getByText('She built the depot.')).toBeVisible()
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

/** A running round in which Mei is at her self-review. */
async function writing(page: Page, locale = 'en', theme = 'light') {
  const all = await team(page)
  const id = await addRound(page, `Year-end ${all.last}`, all.name)
  const paper = `/reviews/${id}/${all.mei.id}`
  await signInAs(page, all.mei.email)
  await open(page, `${paper}/self`, locale, theme)
  return { ...all, id, paper, field: page.getByLabel('What went well?'), saved: page.getByText('Saved', { exact: true }) }
}

test('write, find it again, finalize and take it back', async ({ page }) => {
  const { last, field, saved, noor, id, mei } = await writing(page)
  await page.getByRole('button', { name: 'Finalize' }).click()
  const missing = page.getByRole('alert').filter({ hasText: 'Something is missing' })
  await missing.getByRole('button', { name: 'What went well?' }).click()
  await expect(field).toBeFocused()
  await checkPage(page)
  await field.fill('The move to the new depot')
  await expect(saved).toBeVisible()
  await expect(missing).toHaveCount(0)
  await page.reload()
  await expect(field).toHaveValue('The move to the new depot')

  // Leaving at once after the last key loses nothing, and doesn't ask.
  await page.goto('/reviews')
  const link = page.getByRole('link', { name: `Mei ${last}` })
  await link.click()
  await field.fill('The move, and two new colleagues')
  await page.goBack()
  await link.click()
  await expect(field).toHaveValue('The move, and two new colleagues')

  await page.getByRole('button', { name: 'Finalize' }).click()
  const dialog = page.getByRole('dialog', { name: 'Finalize your self-review?' })
  await expect(dialog).toContainText('once the manager’s review is final too')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Finalize' }).click()
  await expect(page.getByText('The manager’s review isn’t final yet')).toBeVisible()
  await expect(field).toHaveCount(0)
  await expect(page.getByText('The move, and two new colleagues')).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Take it back' }).click()
  await field.fill('Only the move')
  await expect(saved).toBeVisible()
  await writes(page, noor.email, `${id}/${mei.id}/manager`, 'A good year', true)
  // The page doesn't know that yet, and says that it can be taken back.
  await page.getByRole('button', { name: 'Finalize' }).click()
  await expect(dialog).toContainText('Until then you can take it back')
  await dialog.getByRole('button', { name: 'Finalize' }).click()
  await expect(dialog.getByText('The other side is final now')).toBeVisible()
  await expect(dialog).toContainText('It is open at once')
  await expect(dialog).not.toContainText('Until then you can take it back')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Finalize' }).click()
  await expect(page.getByText('It is open, so nothing can change any more.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Take it back' })).toHaveCount(0)
  await page.goto('/reviews')
  await expect(page.getByRole('listitem').filter({ hasText: `Mei ${last}` }).first()).toContainText('open to read')
})

test('two windows never overwrite each other', async ({ page }) => {
  const { field, saved } = await writing(page)
  const other = await page.context().newPage()
  await other.goto(page.url())
  await other.getByLabel('What went well?').fill('From the other window')
  await expect(other.getByText('Saved', { exact: true })).toBeVisible()
  await field.fill('From this window')
  await expect(page.getByText('This was changed in another window.')).toBeVisible()
  await expect(field).toHaveValue('From this window')
  await checkPage(page)
  await page.getByRole('button', { name: 'Show how it is now' }).click()
  await expect(field).toHaveValue('From the other window')
  await field.fill('From both')
  await expect(saved).toBeVisible()
})

test('without a connection nothing is lost', async ({ page }) => {
  const { field, saved } = await writing(page)
  const path = '**/api/serenehr/1/reviews/*/*/self'
  // The server saves it, but its answer never arrives.
  let lost = 0
  await page.route(path, async (route) => {
    if (route.request().method() !== 'PATCH' || lost) return route.fallback()
    lost++
    await route.fetch()
    await route.abort()
  })
  await field.fill('The first words')
  await expect(page.getByText('Not saved yet')).toBeVisible()
  await field.fill('The first words, and more')
  await expect(saved).toBeVisible()
  expect(lost).toBe(1)
  await page.context().setOffline(true)
  await field.fill('Written in a tunnel')
  await expect(page.getByText('Not saved yet')).toBeVisible()
  await checkPage(page)
  await page.context().setOffline(false)
  await expect(saved).toBeVisible()
  await page.reload()
  await expect(field).toHaveValue('Written in a tunnel')
})

test('the sign-in ends in the middle of a sentence', async ({ page }) => {
  const { field, saved, mei, noor } = await writing(page)
  await page.context().clearCookies()
  await field.fill('Written without a session')
  const again = page.getByRole('link', { name: 'Sign in again' })
  await expect(again).toBeVisible()
  await expect(field).toHaveValue('Written without a session')
  await checkPage(page)
  const [tab] = await Promise.all([page.waitForEvent('popup'), again.click()])
  const signIn = async (email: string) => {
    await tab.getByLabel('Email').fill(email)
    await tab.getByLabel('Password').fill(password)
    await tab.getByRole('button', { name: 'Sign in' }).click()
    await expect(tab.getByRole('heading', { level: 1 })).not.toHaveText('Sign in')
  }
  await signIn(noor.email)
  await expect(page.getByText('You signed in with another account')).toBeVisible()
  await expect(field).toHaveValue('Written without a session')
  await tab.context().clearCookies()
  await tab.goto('/sign-in')
  await signIn(mei.email)
  await expect(saved).toBeVisible()
  await page.reload()
  await expect(field).toHaveValue('Written without a session')
})

test('somebody else got the review before the first word', async ({ page }) => {
  const { name, noor, ivo, mei, move, last } = await team(page)
  const id = await addRound(page, `Year-end ${last}`, name)
  const boss = await request.newContext({ baseURL: new URL((await page.request.get('/healthz')).url()).origin, storageState: 'e2e/.session.json' })
  await signInAs(page, noor.email)
  await open(page, `/reviews/${id}/${mei.id}/manager`)
  expect((await boss.post(`/api/v1/employees/${mei.id}/tables/jobInfo`, { data: { date: new Date().toISOString().slice(0, 10), department: name, reportsTo: ivo.id } })).ok()).toBe(true)
  await boss.dispose()
  void move
  await page.getByLabel('What went well?').fill('Too late')
  await expect(page.getByText('You don’t write this any more')).toBeVisible()
  await expect(page.getByLabel('What went well?')).toHaveValue('Too late')
  await checkPage(page)
  await page.goto(`/reviews/${id}/${ivo.id}/manager`)
  await expect(page.getByText('There is nothing for you to write here.')).toBeVisible()
  await checkPage(page)
})

for (const [locale, theme] of [['de', 'light'], ['he', 'dark']] as const)
  test(`a long text in ${locale}, ${theme}`, async ({ page }) => {
    const { field } = await writing(page, locale, theme)
    await field.fill('ä'.repeat(10_001))
    await expect(page.getByText(/10[.,]001/)).toBeVisible()
    await checkPage(page)
    await field.fill('ä'.repeat(10_000))
    await expect(page.getByText(locale === 'de' ? 'Gespeichert' : 'נשמר', { exact: true })).toBeVisible()
    await checkPage(page)
    await page.getByRole('button', { name: locale === 'de' ? 'Abschließen' : 'סיום' }).click()
    await page.getByRole('dialog').getByRole('button', { name: locale === 'de' ? 'Abschließen' : 'סיום' }).click()
    await expect(field).toHaveCount(0)
    await checkPage(page)
  })

/** Another window in which somebody else is signed in. */
async function windowOf(browser: Browser, email: string, path: string, locale = 'en', theme = 'light') {
  const page = await (await browser.newContext({ storageState: { cookies: [], origins: [] } })).newPage()
  await signInAs(page, email)
  await open(page, path, locale, theme)
  return page
}
const day = (after: number) => new Date(Date.now() + after * 86_400_000).toISOString().slice(0, 10)

test('both read each other once both are final, and so does HR', async ({ page, browser }) => {
  const { last, name, noor, ivo, mei, move } = await team(page)
  const title = `Year-end ${last}`
  await move(mei.id, day(0), ivo.id)
  const id = await addRound(page, title, name)
  const profile = async () => {
    await open(page, `/people?employee=${mei.id}`)
    await page.getByRole('dialog').getByRole('tab', { name: 'Reviews' }).click()
  }
  await open(page, '/')
  await writes(page, noor.email, `${id}/${mei.id}/note`, 'Led the move.', true)
  await writes(page, mei.email, `${id}/${mei.id}/self`, 'I led the move.', true)
  await profile()
  await expect(page.getByText('No open reviews')).toBeVisible()
  await writes(page, ivo.email, `${id}/${mei.id}/manager`, 'A calm year.', true)

  const hers = await windowOf(browser, mei.email, '/reviews')
  await hers.getByRole('tab', { name: 'About me' }).click()
  await hers.getByRole('link', { name: title }).click()
  await expect(hers.getByText('I led the move.')).toBeVisible()
  await expect(hers.getByText('A calm year.')).toBeVisible()
  await expect(hers.getByText('Meets')).toBeVisible()
  await expect(hers.getByText('Led the move.', { exact: true })).toHaveCount(0)
  await checkPage(hers)

  const his = await windowOf(browser, ivo.email, '/reviews', 'en', 'dark')
  await his.getByRole('link', { name: `Mei ${last}` }).click()
  await expect(his.getByText('I led the move.')).toBeVisible()
  await expect(his.getByText('Led the move.', { exact: true })).toBeVisible()
  await checkPage(his)

  // Whoever wrote only a note isn't shown them.
  const not = await windowOf(browser, noor.email, `/reviews/${id}/${mei.id}`)
  await expect(not.getByText('There is nothing for you to read here.')).toBeVisible()
  await checkPage(not)

  await profile()
  await checkPage(page)
  await page.getByRole('dialog').getByRole('link', { name: title }).click()
  await expect(page.getByText('A calm year.')).toBeVisible()
  await open(page, '/log')
  const opened = page.getByRole('listitem').filter({ hasText: `Mei ${last}` })
  await expect(opened.filter({ hasText: 'Reviews that are open' }).first()).toContainText('Opened')
  await expect(opened.filter({ hasText: 'finalized' }).first()).toBeVisible()
  await expect(page.getByText('A calm year.')).toHaveCount(0)
  for (const one of [hers, his, not]) await one.context().close()
})

test('more time for somebody who is away, and then on without it', async ({ page }) => {
  const { last, name, noor, mei } = await team(page)
  const title = `Year-end ${last}`
  const type = await giveDays(page, `Leave ${last}`, 200, mei.id)
  const away = await page.request.put(`/api/v1/employees/${mei.id}/time_off/request`, { data: { status: 'approved', start: day(-3), end: day(20), timeOffTypeId: Number(type) } })
  expect(away.ok()).toBe(true)
  const id = await addRound(page, title, name, true, [day(-9), day(-2)])
  await open(page, `/reviews?round=${id}`)
  const round = page.getByRole('dialog', { name: title })
  await round.getByLabel('Show').selectOption('Not finished')
  const row = round.getByRole('listitem').filter({ hasText: `Mei ${last}` })
  await expect(row).toContainText('Self-review: late')
  await expect(row).toContainText('away until')
  await expect(row).toContainText('Manager’s review: late')
  await checkPage(page)
  const choose = async (what: string) => {
    await row.getByRole('button', { name: `More for Mei ${last}` }).click()
    await page.getByRole('menuitem', { name: what }).click()
  }
  await choose('Give more time')
  const more = page.getByRole('dialog', { name: 'Give more time' })
  await more.getByRole('button', { name: 'Save' }).click()
  await expect(more.getByText('Choose at least one later day.')).toBeVisible()
  await more.getByLabel('Self-review due').fill(day(-20))
  await more.getByRole('button', { name: 'Save' }).click()
  await expect(more.getByText('This must be later than the day that counts now, and not in the past.')).toBeVisible()
  await checkPage(page)
  await more.getByLabel('Self-review due').fill(day(30))
  await more.getByRole('button', { name: 'Save' }).click()
  // The manager's review moved along.
  await expect(row).toContainText('Manager’s review: due')
  await expect(row).not.toContainText('late')

  await writes(page, noor.email, `${id}/${mei.id}/manager`, 'A calm year.', true)
  await round.getByLabel('Show').selectOption('Everyone')
  await expect(row).toContainText('(final)')
  await choose('Go on without the self-review')
  const without = page.getByRole('dialog', { name: 'Go on without it?' })
  await expect(without).toContainText('It opens at once, and that can’t be undone.')
  await checkPage(page)
  await without.getByRole('button', { name: 'Go on without the self-review' }).click()
  await expect(row).toContainText('The texts are open')
  await row.getByRole('button', { name: `More for Mei ${last}` }).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Take out'])
  await page.keyboard.press('Escape')
  await round.getByLabel('Show').selectOption('Not finished')
  await expect(round.getByText('Everyone has finished.')).toBeVisible()
})

test('words never go into the paper of who signed in meanwhile', async ({ page, browser }) => {
  const { last, name, noor, ivo, mei, move } = await team(page)
  const id = await addRound(page, `Year-end ${last}`, name)
  const path = `/reviews/${id}/${mei.id}/manager`
  const window = await windowOf(browser, noor.email, path)
  const field = window.getByLabel('What went well?')
  await expect(field).toBeEditable()
  await move(mei.id, day(0), ivo.id)
  await signInAs(window, ivo.email)
  await field.fill('Written by Noor')
  await expect(window.getByText('You signed in with another account')).toBeVisible()
  await expect(field).toHaveValue('Written by Noor')
  const paper = (await (await window.request.get(`/api/serenehr/1${path}`)).json()) as { version: number; answers: unknown[] }
  expect([paper.version, paper.answers]).toEqual([0, []])
})

test('while it is being finalized, nothing can be typed or closed', async ({ page }) => {
  const { field, saved } = await writing(page)
  await field.fill('The move')
  await expect(saved).toBeVisible()
  let go = () => {}
  const waits = new Promise<void>((done) => (go = done))
  await page.route('**/self/final', async (route) => {
    await waits
    await route.fallback()
  })
  await page.getByRole('button', { name: 'Finalize' }).click()
  const dialog = page.getByRole('dialog', { name: 'Finalize your self-review?' })
  await dialog.getByRole('button', { name: 'Finalize' }).click()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()
  await expect(page.locator('textarea')).not.toBeEditable()
  go()
  await expect(page.getByText('The manager’s review isn’t final yet')).toBeVisible()
  await expect(dialog).toHaveCount(0)
})

test('end a round in which somebody hasn’t finished', async ({ page, browser }) => {
  const { last, name, noor, mei } = await team(page)
  const title = `Year-end ${last}`
  const id = await addRound(page, title, name)
  await open(page, `/reviews?round=${id}`)
  await writes(page, noor.email, `${id}/${mei.id}/manager`, 'A calm year.', true)
  await writes(page, mei.email, `${id}/${mei.id}/self`, 'Only begun')
  const round = page.getByRole('dialog', { name: title })
  await round.getByRole('button', { name: 'End' }).click()
  const end = page.getByRole('dialog', { name: 'End this round?' })
  await expect(end).toContainText('1 person hasn’t finished.')
  await expect(end).toContainText('Something about 1 person is final and opens now')
  await checkPage(page)
  await end.getByRole('button', { name: 'End' }).click()
  await expect(round.getByText('Ended', { exact: true })).toBeVisible()

  const hers = await windowOf(browser, mei.email, '/reviews')
  await expect(hers.getByRole('tab')).toHaveText(['Earlier'])
  await checkPage(hers)
  await hers.getByRole('link', { name: 'What you had begun' }).click()
  await expect(hers.getByText('Only begun')).toBeVisible()
  await expect(hers.getByText('You can’t write here any more.')).toBeVisible()
  await hers.goBack()
  await hers.getByRole('link', { name: title }).click()
  await expect(hers.getByText('A calm year.')).toBeVisible()
  await expect(hers.getByText('The self-review wasn’t finished.')).toBeVisible()
  await expect(hers.getByText('Only begun')).toHaveCount(0)
  await checkPage(hers)

  await round.getByRole('button', { name: 'Open again' }).click()
  await page.getByRole('dialog', { name: 'Open this round again?' }).getByRole('button', { name: 'Open again' }).click()
  await expect(round.getByText('Running', { exact: true })).toBeVisible()
  await open(hers, `/reviews/${id}/${mei.id}/self`)
  await expect(hers.getByText('Only begun')).toBeVisible()
  await expect(hers.getByRole('button', { name: 'Finalize' })).toHaveCount(0)
  await hers.context().close()
})

for (const [locale, theme] of [['de', 'dark'], ['he', 'light']] as const)
  test(`reading long texts in ${locale}, ${theme}`, async ({ page, browser }) => {
    const { last, name, noor, mei } = await team(page)
    const id = await addRound(page, `Year-end ${last}`, name)
    await open(page, '/')
    await writes(page, mei.email, `${id}/${mei.id}/self`, 'ä'.repeat(10_000), true)
    await writes(page, noor.email, `${id}/${mei.id}/manager`, 'ש'.repeat(10_000), true)
    const hers = await windowOf(browser, mei.email, `/reviews/${id}/${mei.id}`, locale, theme)
    await expect(hers.getByText('What went well?')).toBeVisible()
    await checkPage(hers)
    await hers.context().close()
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
  await writes(page, noor.email, `${id}/${mei.id}/manager`, 'Begun')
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
    await open(page, '/')
    await writes(page, noor.email, `${id}/${mei.id}/manager`, 'Begun')
    await move(mei.id, new Date().toISOString().slice(0, 10), ivo.id)
    await open(page, `/reviews?round=${id}`, locale, theme)
    const round = page.getByRole('dialog', { name: title })
    await expect(round.getByRole('listitem').first()).toBeVisible()
    for (const tab of await round.getByRole('tab').all()) {
      await tab.click()
      await checkPage(page)
    }
  })
