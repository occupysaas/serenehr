import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

/** Letters only, because it becomes a name. */
const letters = () => unique().replace(/\d/g, (d) => 'ghijklmnop'[Number(d)]!)

async function choose(page: Page, text: string) {
  await page.getByLabel('CSV file').setInputFiles({ name: 'people.csv', mimeType: 'text/csv', buffer: Buffer.from(text) })
  await page.getByRole('button', { name: 'Next' }).click()
}
const heading = (page: Page, name: string | RegExp) => page.getByRole('heading', { level: 2, name })
/** The person with this name in the preview. */
const person = (page: Page, name: string) => page.getByRole('list', { name: 'People in the file' }).getByRole('listitem').filter({ has: page.getByText(name, { exact: true }) })
const count = (page: Page, name: string) => page.getByRole('definition').and(page.getByLabel(name, { exact: true }))

test('import a file, correct what was left out, and run it again', async ({ page }) => {
  test.setTimeout(90_000)
  const tag = letters()
  const number = unique()
  // What a column was matched with is kept for the next file, also for other tests.
  const given = `Given ${tag}`
  expect((await page.request.post('/api/v1/employees', { data: { firstName: 'Jonas', lastName: tag, employeeNumber: `${number}-2`, city: 'Bonn' } })).ok()).toBe(true)
  const file = [
    `Employee #;${given};Last name;City;Department;Employment status;Employment status since;Date of birth`,
    `${number}-1;Mei;${tag};"Köln; Süd";Shop ${tag};Retired ${tag};2025-01-31;03/04/1990`,
    `${number}-2;Jonas;${tag};Berlin;;;;`,
    `${number}-3;Noa;${tag};=1+1;;Full-Time;;1990-02-30`,
  ].join('\r\n')

  await open(page, '/people')
  await page.getByRole('link', { name: 'Import' }).click()
  await page.getByRole('link', { name: 'From a file' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Import people' })).toBeVisible()
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByText('Choose a file.')).toBeVisible()
  await checkPage(page)
  await choose(page, 'A,B\n1,"2\n')
  await expect(page.getByText('Line 2 can’t be read')).toBeVisible()
  await choose(page, file)

  // What we recognize is filled in, and the rest can be chosen.
  await expect(heading(page, 'Columns')).toBeFocused()
  await expect(page.getByLabel('Employee #')).toHaveValue('employeeNumber')
  await expect(page.getByLabel(given)).toHaveValue('')
  await expect(page.getByText('Mei · Jonas · Noa')).toBeVisible()
  await page.getByLabel(given).selectOption('First name')
  await expect(page.getByLabel('City').locator('option', { hasText: 'First name' })).toBeDisabled()
  await checkPage(page)
  await page.getByRole('button', { name: 'Next' }).click()

  // What is unclear.
  await expect(heading(page, 'Values')).toBeFocused()
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByText('Fill this in.')).toHaveCount(3)
  await page.getByLabel(`Shop ${tag}`).selectOption('Add it to the list')
  await page.getByLabel(`Retired ${tag}`).selectOption('Add it to the list')
  await page.getByLabel('Do these people still work here?').selectOption('No, they left')
  await page.getByLabel('How dates are written').selectOption({ label: 'Day first, such as 31/12/2026' })
  await checkPage(page)
  await page.getByRole('button', { name: 'Next' }).click()

  await expect(heading(page, 'Preview')).toBeFocused()
  await expect(person(page, `Mei ${tag}`)).toContainText('New')
  await expect(person(page, `Mei ${tag}`)).toContainText('Apr 3, 1990')
  await expect(person(page, `Jonas ${tag}`)).toContainText('City: Bonn → Berlin')
  await expect(person(page, `Noa ${tag}`)).toContainText('Left out')
  await expect(person(page, `Noa ${tag}`)).toContainText('Date of birth: This isn’t a date: 1990-02-30')
  await expect(count(page, 'New')).toHaveText('1')
  await expect(count(page, 'Left out')).toHaveText('1')
  await checkPage(page)
  await page.getByLabel('Show', { exact: true }).selectOption('Left out')
  await expect(person(page, `Mei ${tag}`)).toHaveCount(0)

  // Leaving the page asks first.
  await page.getByRole('link', { name: 'SERENEHR' }).click()
  await page.getByRole('button', { name: 'Keep editing' }).click()

  // Someone changes something in between.
  const found = await (await page.request.get(`/api/v1/employees?filter[displayName]=Jonas ${tag}`)).json()
  expect((await page.request.post(`/api/v1/employees/${found.data[0].employeeId}`, { data: { city: 'Haifa' } })).ok()).toBe(true)
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(page.getByText('Something changed since this preview.')).toBeVisible()
  await page.getByLabel('Show', { exact: true }).selectOption('Everyone')
  await expect(person(page, `Jonas ${tag}`)).toContainText('City: Haifa → Berlin')
  await page.getByRole('button', { name: 'Import', exact: true }).click()

  await expect(heading(page, 'Done')).toBeFocused()
  await checkPage(page)
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Save who was left out' }).click()
  const saved = await readFile(await (await download).path(), 'utf8')
  expect(saved).toContain(`${number}-3,Noa,${tag},'=1+1,,Full-Time,,1990-02-30,Date of birth: This isn’t a date: 1990-02-30`)

  // Corrected, the same file adds the last one, and then nothing.
  for (const [more, same] of [['1', '0'], ['0', '1']] as const) {
    await page.getByRole('button', { name: 'Import another file' }).click()
    await choose(page, saved.replace('1990-02-30', '1990-02-28'))
    await expect(page.getByLabel(given)).toHaveValue('firstName')
    await expect(page.getByLabel('Reason')).toHaveValue('')
    await page.getByRole('button', { name: 'Next' }).click()
    await expect(count(page, 'New')).toHaveText(more)
    await expect(count(page, 'The same')).toHaveText(same)
    if (same === '1') break
    await page.getByRole('button', { name: 'Import', exact: true }).click()
    await expect(heading(page, 'Done')).toBeVisible()
  }
  await expect(page.getByRole('button', { name: 'Import', exact: true })).toBeDisabled()
})

test('somebody with the same name, and more than 100 people', async ({ page }) => {
  const tag = letters()
  const number = unique()
  await page.request.post('/api/v1/employees', { data: { firstName: 'P', lastName: `${tag}a` } })
  const lines = Array.from({ length: 120 }, (_, i) => `${number}-${i},P,${tag}${i ? `b${i}` : 'a'}`)
  await open(page, '/people/import/file')
  await choose(page, `Employee #,First name,Last name\n${lines.join('\n')}`)
  await page.getByRole('button', { name: 'Next' }).click()
  const list = page.getByRole('list', { name: 'People in the file' })
  await expect(list.getByRole('listitem').filter({ hasText: 'New' })).toHaveCount(99)
  await expect(person(page, `P ${tag}a`)).toContainText('Someone with this name is already here')
  await page.getByRole('navigation', { name: 'Parts of the list' }).getByRole('button', { name: 'Next' }).click()
  await expect(list.getByText(`P ${tag}b119`)).toBeVisible()
  await expect(list.getByText(`P ${tag}b99`, { exact: true })).toHaveCount(0)
  await page.getByLabel('Add people who have the same name as someone who is here').check()
  await expect(count(page, 'New')).toHaveText('120')
  await checkPage(page)
  // Another file is another question.
  await page.getByRole('button', { name: 'Back' }).click()
  await expect(page.getByLabel('First name')).toHaveValue('firstName')
  await page.getByRole('button', { name: 'Back' }).click()
  await choose(page, `Employee #,First name,Last name\n${number}-x,P,${tag}a`)
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(count(page, 'Left out')).toHaveText('1')
  await expect(page.getByLabel('Add people who have the same name as someone who is here')).not.toBeChecked()
})

test('who may not add people has no import', async ({ page }) => {
  const { email } = await hire(page, 'Mei', `Out${letters()}`)
  await signInAs(page, email)
  await open(page, '/people')
  await expect(page.getByRole('link', { name: 'Import' })).toHaveCount(0)
  await page.goto('/people/import/file')
  await expect(page.getByText('You can’t import people')).toBeVisible()
  await expect(page.getByLabel('CSV file')).toHaveCount(0)
  await checkPage(page)
})

for (const [locale, theme, next] of [['de', 'dark', 'Weiter'], ['he', 'light', 'הבא']] as const) {
  test(`an import in ${locale}, ${theme}`, async ({ page }) => {
    const tag = letters()
    await open(page, '/people/import/file', locale, theme)
    await checkPage(page)
    await page.locator('input[type=file]').setInputFiles({ name: 'x.csv', mimeType: 'text/csv', buffer: Buffer.from(
      `Personalnummer;Vorname;Nachname;Abteilung;Vergütung\n${tag};נועה <b>x</b>;${'Donaudampfschiff'.repeat(5)};"Abteilung ${tag}";52.000\n;Ohne;Nummer;;\n`) })
    await page.getByRole('button', { name: next }).click()
    await expect(page.locator('select').first()).toHaveValue('employeeNumber')
    await checkPage(page)
    await page.getByRole('button', { name: next }).click()
    await expect(page.getByText(`Abteilung ${tag}`).first()).toBeVisible()
    await checkPage(page)
    for (const select of await page.locator('main select').all()) await select.selectOption({ index: 1 })
    await page.getByRole('button', { name: next }).click()
    await expect(page.getByText('<b>x</b>').first()).toBeVisible()
    await checkPage(page)
  })
}
