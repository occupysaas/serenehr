import { expect, test } from '@playwright/test'
import { checkPage, open } from './helpers'

test('an administrator adds an employee, and changes the profile', async ({ page }) => {
  const last = `Tanaka${Date.now()}`
  await open(page, '/people')
  await page.getByRole('button', { name: 'Add an employee' }).click()
  const form = page.locator('dialog[open]')
  await form.getByRole('button', { name: 'Add an employee' }).click()
  await expect(form.getByText('Fill this in.')).toHaveCount(2)
  await checkPage(page)
  await form.getByLabel('First name').fill('Mei')
  await form.getByLabel('Last name').fill(last)
  await form.getByLabel('Hire date').fill('2024-05-01')
  await form.getByRole('button', { name: 'Add an employee' }).click()

  const profile = page.getByRole('dialog', { name: `Mei ${last}` })
  await expect(profile).toBeVisible()
  await expect(page).toHaveURL(/employee=\d+/)
  await checkPage(page)
  await profile.getByRole('tab', { name: 'Job' }).click()
  await expect(profile.getByText('May 1, 2024')).toBeVisible()
  await checkPage(page)
  await profile.getByRole('tab', { name: 'Personal' }).click()
  await profile.getByRole('button', { name: 'Edit: Contact' }).click()
  const edit = page.getByRole('dialog', { name: 'Contact', exact: true })
  await edit.getByLabel('Work email').fill('nonsense')
  await edit.getByRole('button', { name: 'Save' }).click()
  await expect(edit.getByText('Enter a complete email address.')).toBeVisible()
  await edit.getByLabel('Work email').fill(`${last}@example.com`)
  await edit.getByRole('button', { name: 'Save' }).click()
  await expect(profile.getByRole('link', { name: `${last}@example.com` }).first()).toBeVisible()

  // Saving a profile must not submit the form behind it, which adds someone.
  const { meta } = await (await page.request.get(`/api/v1/employees?filter[lastName]=${last}`)).json()
  expect(meta.total).toBe(1)

  // Reloading opens the same profile, and only the X closes it.
  await page.reload()
  await expect(profile).toBeVisible()
  await profile.getByRole('button', { name: 'Close' }).click()
  await expect(profile).toHaveCount(0)
  await page.getByLabel('Search by name').fill(last)
  await expect(page.getByRole('listitem').filter({ hasText: last })).toHaveCount(1)
  await checkPage(page)
})

for (const [locale, theme] of [['de', 'light'], ['he', 'dark']] as const) {
  test(`the list and a profile in ${locale}, ${theme}`, async ({ page, request }) => {
    const { id } = await (await request.post('/api/v1/employees', { data: { firstName: 'Jonas', lastName: 'Weber', linkedinUrl: 'https://example.com/a-very-long-address-that-does-not-fit-into-one-column-of-a-phone' } })).json()
    await open(page, '/people', locale, theme)
    await expect(page.getByRole('main').getByRole('listitem').first()).toBeVisible()
    await checkPage(page)
    await open(page, `/people?employee=${id}`, locale, theme)
    await expect(page.locator('dialog[open] dl').first()).toBeVisible()
    await checkPage(page)
  })
}
