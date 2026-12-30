import { expect, test } from '@playwright/test'
import { checkPage, giveDays, hire, june, open, signInAs, unique } from './helpers'

test('someone asks for time off, changes it and cancels it', async ({ page }) => {
  const last = `Levi${unique()}`
  const category = `Vacation ${last}`
  const rosa = await hire(page, 'Rosa', last)
  const mei = await hire(page, 'Mei', last, rosa.id)
  await giveDays(page, category, 5, mei.id)
  await signInAs(page, mei.email)

  await open(page, '/time-off')
  await expect(page.getByText('No requests yet')).toBeVisible()
  await page.getByRole('button', { name: 'Ask for time off' }).click()
  const dialog = page.getByRole('dialog', { name: 'Ask for time off' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Enter a date.')).toHaveCount(2)
  await dialog.getByLabel('First day').fill(june())
  await dialog.getByLabel('Last day').fill(june(8))
  // Seven working days, and only five to take.
  await expect(dialog.getByText('The balance isn’t enough')).toBeVisible()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByLabel('Last day')).toBeFocused()
  await dialog.getByLabel('Last day').fill(june(1))
  await expect(dialog.getByText('2 days in total')).toBeVisible()
  await expect(dialog.getByText('5 days before, 3 days after')).toBeVisible()
  const tuesday = dialog.getByLabel('Tue')
  await tuesday.fill('2')
  await expect(dialog.getByText('Enter a number from 0 to 1.')).toBeVisible()
  await tuesday.fill('0,5')
  await expect(dialog.getByText('5 days before, 3.5 days after')).toBeVisible()
  await dialog.getByLabel('Note').fill('By the sea')
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toHaveCount(0)

  const row = page.getByRole('list', { name: 'Requests' }).getByRole('listitem').filter({ hasText: category })
  await expect(row.getByText(`Waiting for Rosa ${last}`)).toBeVisible()
  await expect(row.getByText('1.5 days')).toBeVisible()
  await expect(row.getByText('By the sea')).toBeVisible()
  await checkPage(page)

  // The change starts with what was asked for.
  await open(page, '/time-off', 'en', 'dark')
  await row.getByRole('button', { name: 'Change' }).click()
  const change = page.getByRole('dialog', { name: 'Change time off' })
  await expect(change.getByLabel('Tue')).toHaveValue('0.5')
  await expect(change.getByLabel('Note')).toHaveValue('By the sea')
  await change.getByLabel('Mon').fill('0')
  await expect(change.getByText('0.5 days in total')).toBeVisible()
  await checkPage(page)
  await change.getByRole('button', { name: 'Save' }).click()
  await expect(change).toHaveCount(0)
  await expect(row).toHaveCount(2)
  await expect(row.nth(1).getByText('Replaced')).toBeVisible()

  await row.first().getByRole('button', { name: 'Cancel' }).click()
  await page.locator('dialog[open]').getByRole('button', { name: 'Cancel the request' }).click()
  await expect(row.first().getByText('Cancelled')).toBeVisible()
  await expect(row.first().getByRole('button')).toHaveCount(0)
})
