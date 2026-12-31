import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

const company = 'Bello Bikes'
/** Turns the careers page on. No test turns it off: they share it. */
async function careersOn(page: Page) {
  expect((await page.request.put('/api/serenehr/1/careers-settings', { data: { on: true, name: company, email: 'jobs@example.com' } })).ok()).toBe(true)
}

/** Adds an opening, and returns its id. */
async function addJob(page: Page, title: string, lead: string, more: object = {}) {
  const reply = await page.request.post('/api/serenehr/1/jobs', { data: { title, place: 'remote', employmentType: 'Full-time', lead, description: 'You repair bikes.', ...more } })
  expect(reply.status()).toBe(201)
  return ((await reply.json()) as { id: string }).id
}

test('add an opening, publish it, and everyone can read it', async ({ page, browser, baseURL }) => {
  const last = `Lund${unique()}`
  const title = `Mechanic ${last}`
  await hire(page, 'Rosa', last)
  await hire(page, 'Omar', last)
  await open(page, '/')
  if (await page.getByRole('button', { name: 'Menu' }).isVisible()) await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('link', { name: 'Hiring' }).click()
  await expect(page.getByRole('heading', { name: 'Hiring', level: 1 })).toBeVisible()

  await page.getByRole('button', { name: 'Careers page' }).click()
  const careers = page.getByRole('dialog', { name: 'Careers page' })
  await careers.getByLabel('Show open jobs to everyone').check()
  await careers.getByLabel('Company name').fill('')
  await careers.getByLabel('Address for applications').fill('nowhere')
  await careers.getByRole('button', { name: 'Save' }).click()
  await expect(careers.getByText('Fill this in.')).toBeVisible()
  await expect(careers.getByText('Enter a complete email address.')).toBeVisible()
  await careers.getByLabel('Company name').fill(company)
  await careers.getByLabel('Address for applications').fill('jobs@example.com')
  await checkPage(page)
  await careers.getByRole('button', { name: 'Save' }).click()
  await expect(careers).toHaveCount(0)

  await page.getByRole('button', { name: 'Add an opening' }).click()
  const form = page.getByRole('dialog', { name: 'Add an opening' })
  await form.getByRole('button', { name: 'Save' }).click()
  // The title, the kind of employment, the location and the lead.
  await expect(form.getByText('Fill this in.')).toHaveCount(4)
  await form.getByLabel('Job title').fill(title)
  await form.getByLabel('Where people work').selectOption('Remote')
  await expect(form.getByLabel('Location')).toHaveCount(0)
  await form.getByLabel('Employment', { exact: true }).fill('Full-time')
  await form.getByLabel('Hiring lead').fill(`rosa ${last}`)
  await form.getByRole('option', { name: `Rosa ${last}` }).click()
  await form.getByLabel('Add someone to the team').fill(`omar ${last}`)
  await form.getByRole('option', { name: `Omar ${last}` }).click()
  await expect(form.getByRole('list', { name: 'Hiring team' })).toContainText(`Omar ${last}`)
  await form.getByLabel('Description').fill('You will\n\n- repair bikes\n- ride them')
  await form.getByRole('button', { name: 'Show a preview' }).click()
  const preview = form.getByRole('region', { name: 'Preview' })
  await expect(preview.getByRole('heading', { name: title })).toBeVisible()
  await expect(preview.getByRole('listitem')).toHaveText(['repair bikes', 'ride them'])
  await form.getByLabel('Description').fill('You will\n\n- repair bikes')
  await expect(preview.getByRole('listitem')).toHaveCount(1)
  await checkPage(page)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)

  // It is a draft first.
  const job = page.getByRole('dialog', { name: title })
  await expect(job.getByText('Draft', { exact: true })).toBeVisible()
  await expect(job.getByText(`Rosa ${last}`)).toBeVisible()
  await checkPage(page)
  await job.getByRole('button', { name: 'Publish' }).click()
  const question = page.getByRole('dialog', { name: 'Publish without pay?' })
  await question.getByRole('button', { name: 'Go back' }).click()
  await expect(job.getByText('Draft', { exact: true })).toBeVisible()
  await job.getByRole('button', { name: 'Publish' }).click()
  await question.getByRole('button', { name: 'Publish without pay' }).click()
  await expect(job.getByText('Open', { exact: true })).toBeVisible()
  const path = (await job.getByRole('link', { name: 'Public page' }).getAttribute('href'))!

  // Signed out, and without scripts.
  const visitor = await browser.newContext({ baseURL, javaScriptEnabled: false, storageState: { cookies: [], origins: [] } })
  const site = await visitor.newPage()
  await site.goto(path)
  await expect(site.getByRole('heading', { name: title })).toBeVisible()
  await expect(site.getByText('repair bikes')).toBeVisible()
  await expect(site.getByText(last, { exact: false })).toHaveCount(await site.getByText(title).count())

  await job.getByRole('button', { name: 'Put on hold' }).click()
  await expect(job.getByText('On hold', { exact: true })).toBeFocused()
  expect((await site.goto(path))!.status()).toBe(404)
  await visitor.close()
  await job.getByRole('button', { name: 'Close', exact: true }).click()
  await page.getByLabel('Show', { exact: true }).selectOption({ label: 'On hold' })
  await expect(page.getByRole('list', { name: 'Hiring' }).getByRole('button', { name: title })).toBeVisible()
  await expect(page.getByRole('listitem').filter({ hasText: title })).toContainText('Last active: ')
  await page.getByLabel('Show', { exact: true }).selectOption({ label: 'Filled' })
  await expect(page.getByRole('button', { name: title })).toHaveCount(0)
})

test('change, delete and bring back an opening', async ({ page }) => {
  const last = `Lund${unique()}`
  const rosa = await hire(page, 'Rosa', last)
  const omar = await hire(page, 'Omar', last)
  await addJob(page, `Cook ${last}`, rosa.id, { team: [omar.id], compensation: '20 EUR an hour' })
  await open(page, '/hiring')
  await page.getByRole('button', { name: `Cook ${last}` }).click()
  const job = page.getByRole('dialog', { name: `Cook ${last}` })
  await expect(job.getByText('20 EUR an hour')).toBeVisible()
  await job.getByRole('button', { name: 'Change', exact: true }).click()
  const form = page.getByRole('dialog', { name: 'Change the opening' })
  await expect(form.getByLabel('Hiring lead')).toHaveValue(`Rosa ${last}`)
  await form.getByLabel('Pay').fill('')
  await form.getByLabel('Experience').selectOption('Entry level')
  await form.getByRole('button', { name: `Take out Omar ${last}` }).click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
  await expect(job.getByText('20 EUR an hour')).toHaveCount(0)
  await expect(job.locator('dd').getByText('Entry level')).toBeVisible()
  await expect(job.getByText(`Omar ${last}`)).toHaveCount(0)
  await job.getByRole('button', { name: 'Delete' }).click()
  await page.getByRole('dialog', { name: 'Delete the opening?' }).getByRole('button', { name: 'Delete' }).click()
  await expect(job).toHaveCount(0)
  await expect(page.getByRole('button', { name: `Cook ${last}` })).toHaveCount(0)
  await page.getByLabel('Show', { exact: true }).selectOption({ label: 'Deleted' })
  await page.getByRole('button', { name: `Cook ${last}` }).click()
  await job.getByRole('button', { name: 'Bring back' }).click()
  await expect(job.getByText('Draft', { exact: true })).toBeVisible()
  await expect(job.getByRole('button', { name: 'Bring back' })).toHaveCount(0)
})

test('a lead changes the text, the team only looks, and nobody else has the page', async ({ page }) => {
  const last = `Lund${unique()}`
  const rosa = await hire(page, 'Rosa', last)
  const omar = await hire(page, 'Omar', last)
  const mei = await hire(page, 'Mei', last)
  await careersOn(page)
  const title = `Baker ${last}`
  await addJob(page, title, rosa.id, { team: [omar.id], status: 'Open' })

  await signInAs(page, rosa.email)
  await open(page, '/hiring')
  await expect(page.getByRole('button', { name: 'Careers page' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Add an opening' })).toHaveCount(0)
  await page.getByRole('button', { name: title }).click()
  const job = page.getByRole('dialog', { name: title })
  await job.getByRole('button', { name: 'Still hiring' }).click()
  await expect(job.getByText('Thank you. It stays open.')).toBeVisible()
  await job.getByRole('button', { name: 'Change', exact: true }).click()
  const form = page.getByRole('dialog', { name: 'Change the opening' })
  await expect(form.getByLabel('Hiring lead')).toHaveCount(0)
  await form.getByLabel('Description').fill('You bake bread.')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(job.getByText('You bake bread.')).toBeVisible()
  await job.getByRole('button', { name: 'Mark as filled' }).click()
  await expect(job.getByText('Filled', { exact: true })).toBeVisible()
  await expect(job.getByRole('button', { name: 'Publish' })).toHaveCount(0)
  await expect(job.getByRole('button', { name: 'Delete' })).toHaveCount(0)

  await signInAs(page, omar.email)
  await open(page, '/hiring')
  await page.getByRole('button', { name: title }).click()
  await expect(job.getByText('You bake bread.')).toBeVisible()
  await expect(job.getByRole('button')).toHaveCount(1)

  await signInAs(page, mei.email)
  await open(page, '/')
  if (await page.getByRole('button', { name: 'Menu' }).isVisible()) await page.getByRole('button', { name: 'Menu' }).click()
  await expect(page.getByRole('link', { name: 'Goals' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Hiring' })).toHaveCount(0)
  await open(page, '/hiring')
  await expect(page.getByText('No openings here')).toBeVisible()
})

test('says why something could not be saved', async ({ page }) => {
  const last = `Lund${unique()}`
  const rosa = await hire(page, 'Rosa', last)
  const omar = await hire(page, 'Omar', last)
  const title = `Painter ${last}`
  const id = await addJob(page, title, rosa.id, { status: 'Open' })
  await open(page, '/hiring')
  await page.getByRole('button', { name: title }).click()
  const job = page.getByRole('dialog', { name: title })
  await job.getByRole('button', { name: 'Change', exact: true }).click()
  const form = page.getByRole('dialog', { name: 'Change the opening' })
  await form.getByLabel('Hiring lead').fill(`omar ${last}`)
  await form.getByRole('option', { name: `Omar ${last}` }).click()
  // Omar leaves before it is saved.
  expect((await page.request.post(`/api/v1/employees/${omar.id}/tables/employmentStatus`, { data: { date: '2020-01-01', employmentStatus: 'Terminated' } })).ok()).toBe(true)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Someone may have left')).toBeVisible()
  // Then someone else changes the opening.
  expect((await page.request.patch(`/api/serenehr/1/jobs/${id}`, { data: { status: 'On Hold' } })).ok()).toBe(true)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Someone else changed this opening meanwhile')).toBeVisible()
  await form.getByRole('button', { name: 'Cancel' }).click()
  await form.getByRole('button', { name: 'Discard' }).click()
  // The dialog behind still has it open.
  await job.getByRole('button', { name: 'Still hiring' }).click()
  await expect(job.getByText('The opening changed meanwhile')).toBeVisible()
  await expect(job.getByText('On hold', { exact: true })).toBeVisible()
})

for (const [locale, theme, add, change] of [['de', 'dark', 'Stelle hinzufügen', 'Ändern'], ['he', 'light', 'הוספת משרה', 'שינוי']] as const) {
  test(`in ${locale}, ${theme}`, async ({ page }) => {
    const last = `Lund${unique()}`
    const rosa = await hire(page, 'Rosa', last)
    await careersOn(page)
    await addJob(page, `Smith ${last}`, rosa.id, { status: 'Open' })
    await open(page, '/hiring', locale, theme)
    await expect(page.getByRole('button', { name: add })).toBeVisible()
    await expect(page.getByRole('button', { name: `Smith ${last}` })).toBeVisible()
    await checkPage(page)
    await page.getByRole('button', { name: `Smith ${last}` }).click()
    await expect(page.getByRole('button', { name: change, exact: true })).toBeVisible()
    await checkPage(page)
    await page.getByRole('button', { name: change, exact: true }).click()
    await expect(page.getByRole('dialog').last().getByRole('combobox').first()).toBeVisible()
    await checkPage(page)
    // The public page, in the same language.
    await page.goto(`/careers?lang=${locale}`)
    await checkPage(page)
  })
}
