import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

const post = async (page: Page, path: string, data: object) => expect((await page.request.post(path, { data })).ok()).toBe(true)

/** A new department with two people. The first has a birth date and leads the second. */
async function department(page: Page) {
  const name = `Dept ${unique()}`
  expect((await page.request.put('/api/v1/meta/lists/department', { data: { options: [{ value: name }] } })).ok()).toBe(true)
  const last = `Lund${unique()}`
  const zoe = await hire(page, 'Zoe', last)
  const ivo = await hire(page, 'Ivo', last)
  for (const [one, boss] of [[zoe, undefined], [ivo, zoe.id]] as const) {
    await post(page, `/api/v1/employees/${one.id}`, { hireDate: '2020-01-01', birthDate: '1990-02-03' })
    await post(page, `/api/v1/employees/${one.id}/tables/jobInfo`, { date: '2020-01-01', department: name, reportsTo: boss })
  }
  return { name, last, zoe, ivo }
}

test('how many people work here, now and before', async ({ page }) => {
  const { name, ivo } = await department(page)
  await post(page, `/api/v1/employees/${ivo.id}/tables/employmentStatus`, { date: '2023-05-10', employmentStatus: 'Terminated' })
  await open(page, '/')
  if (await page.getByRole('button', { name: 'Menu' }).isVisible()) await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('link', { name: 'Reports' }).click()
  await expect(page.getByRole('heading', { name: 'Reports', level: 1 })).toBeVisible()
  await expect(page.getByText('Of the people whom you can see')).toBeVisible()
  await page.getByLabel('Split by').selectOption('Department')
  const row = page.getByRole('table', { name: 'Department' }).getByRole('row').filter({ hasText: name })
  await expect(row.getByRole('cell')).toHaveText('1')
  await checkPage(page)
  await page.getByLabel('Day', { exact: true }).fill('2023-05-31')
  await expect(row.getByRole('cell')).toHaveText('1')
  await page.getByRole('table', { name: 'The 12 months before' }).getByRole('button', { name: 'Apr 30, 2023' }).click()
  await expect(page.getByLabel('Day', { exact: true })).toHaveValue('2023-04-30')
  await expect(row.getByRole('cell')).toHaveText('2')
  // The choice is in the address.
  await page.reload()
  await expect(row.getByRole('cell')).toHaveText('2')
})

test('who joined and who left', async ({ page }) => {
  const { last, ivo } = await department(page)
  await post(page, `/api/v1/employees/${ivo.id}/tables/employmentStatus`, { date: '2023-05-10', employmentStatus: 'Terminated', terminationType: 'Voluntary' })
  await open(page, '/reports?tab=moves')
  await page.getByLabel('From', { exact: true }).fill('2020-01-01')
  await page.getByLabel('Until', { exact: true }).fill('2023-12-31')
  await expect(page.getByRole('list', { name: 'Joined' }).getByRole('listitem').filter({ hasText: `Zoe ${last}` })).toContainText('Jan 1, 2020')
  const left = page.getByRole('list', { name: 'Left' }).getByRole('listitem').filter({ hasText: `Ivo ${last}` })
  await expect(left).toContainText('May 10, 2023')
  await expect(left).toContainText('Voluntary')
  await checkPage(page)
  await page.getByLabel('Until', { exact: true }).fill('2026-01-01')
  await expect(page.getByText('at most 5 years')).toBeVisible()
  await checkPage(page)
})

test('make a list, export it, save it and share it', async ({ page }) => {
  const { name, last } = await department(page)
  await open(page, '/reports?tab=lists')
  await page.getByRole('button', { name: 'New list' }).click()
  const dialog = page.locator('dialog[open]')
  await expect(dialog.getByRole('list', { name: 'Fields' }).getByRole('listitem')).toHaveCount(1)
  for (const field of ['Department', 'Date of birth']) {
    await dialog.getByRole('combobox', { name: 'Add a field' }).fill(field)
    await dialog.locator('[role=option]').getByText(field, { exact: true }).click()
  }
  await dialog.getByRole('button', { name: 'Move up: Date of birth' }).click()
  await dialog.getByRole('button', { name: 'Add a filter' }).click()
  const filter = dialog.getByRole('group', { name: 'Filter 1' })
  await filter.getByLabel('Field').selectOption('Department')
  await dialog.getByRole('button', { name: 'Show the list' }).click()
  await expect(filter.getByText('Fill this in.')).toBeVisible()
  await filter.getByRole('combobox', { name: 'One of' }).fill(name)
  await filter.getByRole('option', { name }).click()
  await dialog.getByLabel('Sort by').selectOption('Name shown to others')
  await dialog.getByLabel('Order', { exact: true }).selectOption('Z to A, newest first')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Show the list' }).click()
  await expect(dialog).toHaveCount(0)
  const table = page.getByRole('table')
  await expect(table.getByRole('columnheader')).toHaveText(['Name shown to others', 'Date of birth', 'Department'])
  await expect(table.getByRole('row')).toHaveText(['Name shown to othersDate of birthDepartment', `Zoe ${last}Feb 3, 1990${name}`, `Ivo ${last}Feb 3, 1990${name}`])
  await expect(page.getByText('2 people')).toBeVisible()
  await checkPage(page)

  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Export' }).click()
  const file = await download
  expect(file.suggestedFilename()).toMatch(/\.csv$/)
  expect(await readFile(await file.path(), 'utf8')).toBe(`\ufeffName shown to others,Date of birth,Department\r\nZoe ${last},1990-02-03,${name}\r\nIvo ${last},1990-02-03,${name}\r\n`)

  await page.getByRole('button', { name: 'Save', exact: true }).click()
  const title = `Birthdays ${unique()}`
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Fill this in.')).toBeVisible()
  await dialog.getByLabel('Name of the list').fill(title)
  await dialog.getByLabel('Share it').check()
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: title })).toBeVisible()
  await expect(page).toHaveURL(/list=\d+/)
})

test('open a list that someone else shares', async ({ page }) => {
  const { name, last, zoe } = await department(page)
  const { fields } = await (await page.request.get('/api/serenehr/1/reports/fields')).json()
  const option = fields.find((f: { name: string }) => f.name === 'department').options.find((o: { label: string }) => o.label === name).value
  const title = `Birthdays ${unique()}`
  const { id } = await (await page.request.post('/api/serenehr/1/reports/lists', { data: { name: title, shared: true, choices: {
    fields: ['displayName', 'birthDate', 'department'], who: 'working', day: '', sort: 'displayName', down: true, filters: [{ field: 'department', any: [option] }],
  } } })).json()
  const dialog = page.locator('dialog[open]')
  const table = page.getByRole('table')
  // Zoe gets those whom she may see, and not Ivo's birth date.
  await signInAs(page, zoe.email)
  await open(page, `/reports?tab=lists&list=${id}`)
  await expect(table.getByRole('row')).toHaveText(['Name shown to othersDate of birthDepartment', `Zoe ${last}Feb 3, 1990${name}`, `Ivo ${last}No access${name}`])
  await expect(page.getByRole('button', { name: 'Remove' })).toHaveCount(0)
  await checkPage(page)
  // She changes it for herself.
  await page.getByRole('button', { name: 'Change', exact: true }).click()
  await dialog.getByRole('button', { name: 'Take out Department' }).click()
  await dialog.getByRole('button', { name: 'Show the list' }).click()
  await expect(table.getByRole('columnheader')).toHaveText(['Name shown to others', 'Date of birth'])
  await page.getByRole('button', { name: 'Save as a new list' }).click()
  await dialog.getByLabel('Name of the list').fill(`Mine ${title}`)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: `Mine ${title}` })).toBeVisible()

  await signInAs(page, process.env.E2E_EMAIL!)
  await page.goto('/reports?tab=lists')
  await expect(page.getByRole('link', { name: `Mine ${title}` })).toHaveCount(0)
  await page.getByRole('link', { name: title }).click()
  await page.getByRole('button', { name: 'Remove' }).click()
  await dialog.getByRole('button', { name: 'Remove' }).click()
  await expect(page.getByRole('link', { name: title })).toHaveCount(0)
})

for (const [locale, theme] of [['en', 'dark'], ['he', 'light']] as const) {
  test(`reports in ${locale}, ${theme}`, async ({ page }) => {
    await department(page)
    await open(page, '/reports?by=department', locale, theme)
    await expect(page.getByRole('table')).toHaveCount(2)
    await checkPage(page)
    await page.goto('/reports?tab=moves&from=2020-01-01&to=2020-12-31')
    await expect(page.getByRole('main').getByRole('listitem').first()).toBeVisible()
    await checkPage(page)
    const { id } = await (await page.request.post('/api/serenehr/1/reports/lists', { data: { name: `List ${unique()}`, shared: false, choices: {
      fields: ['displayName', 'birthDate', 'payRate', 'workWeek', 'supervisor'], who: 'all', day: '', sort: 'hireDate', down: true,
      filters: [{ field: 'hireDate', from: '2019-01-01' }, { field: 'gender', given: false }, { field: 'displayName', contains: 'Lund' }, { field: 'status', any: ['Active'] }],
    } } })).json()
    await page.goto(`/reports?tab=lists&list=${id}`)
    await expect(page.getByRole('table')).toBeVisible()
    await checkPage(page)
    await page.getByRole('main').getByRole('button', { name: locale === 'he' ? 'שינוי' : 'Change', exact: true }).click()
    await expect(page.locator('dialog[open]').getByRole('group')).toHaveCount(4)
    await checkPage(page)
  })
}

test('whoever sees nobody else has no reports', async ({ page }) => {
  const one = await hire(page, 'Uma', `Berg${unique()}`)
  await signInAs(page, one.email)
  await open(page, '/reports')
  await expect(page.getByText('Reports are for people who may see the records of others')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Reports' })).toHaveCount(0)
  await checkPage(page)
})
