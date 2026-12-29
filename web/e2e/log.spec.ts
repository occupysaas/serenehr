import { expect, test } from '@playwright/test'
import { checkPage, open, unique } from './helpers'

test('the log says who added someone and who opened their private fields', async ({ page }) => {
  const last = `Weber${unique()}`
  const { id } = await (await page.request.post('/api/v1/employees', { data: { firstName: 'Jonas', lastName: last, birthDate: '1980-02-03' } })).json()
  await open(page, `/people?employee=${id}`)
  await expect(page.getByRole('dialog', { name: `Jonas ${last}` }).getByText('Feb 3, 1980')).toBeVisible()
  await open(page, '/log')
  await page.getByRole('combobox', { name: 'About' }).fill(last)
  await page.getByRole('option', { name: `Jonas ${last}` }).click()
  const entries = page.getByRole('list', { name: 'Log' }).getByRole('listitem')
  await expect(entries.first()).toContainText(/^Opened\s*Jonas/)
  await expect(entries.first()).toContainText('Date of birth')
  await expect(entries.last()).toContainText('Added: Employee')
  await checkPage(page)
  await page.getByLabel('Show', { exact: true }).selectOption('Changes')
  await expect(entries).toHaveCount(1)
  await expect(entries).toContainText('Added: Employee')
})

test('the log in the dark and from right to left', async ({ page }) => {
  await open(page, '/log', 'he', 'dark')
  await expect(page.getByRole('main').getByRole('listitem').first()).toBeVisible()
  await checkPage(page)
})
