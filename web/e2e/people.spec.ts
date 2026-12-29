import { expect, test } from '@playwright/test'
import { checkPage, open, unique } from './helpers'

test('an administrator adds an employee, and changes the profile', async ({ page }) => {
  const last = `Tanaka${unique()}`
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

test('job history: a list, a planned change and a correction', async ({ page }) => {
  const mark = unique()
  const title = `Mechanic ${mark}`
  await open(page, '/lists')
  await page.getByRole('button', { name: 'Add a choice' }).first().click()
  const choice = page.locator('dialog[open]')
  await choice.getByLabel('Job title').fill(title)
  await checkPage(page)
  await choice.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('listitem').filter({ hasText: title })).toBeVisible()
  await checkPage(page)

  const add = async (firstName: string) => (await (await page.request.post('/api/v1/employees', { data: { firstName, lastName: `Levi${mark}` } })).json()).id as string
  await add('Rosa')
  const id = await add('Noa')
  await page.goto(`/people?employee=${id}`)
  const profile = page.getByRole('dialog', { name: `Noa Levi${mark}` })
  await profile.getByRole('tab', { name: 'Job' }).click()
  const row = page.getByRole('dialog', { name: /^Job history/ })
  const save = async (date: string, choose: Record<string, string>) => {
    await row.getByLabel('From', { exact: true }).fill(date)
    for (const [field, text] of Object.entries(choose)) {
      await row.getByRole('combobox', { name: field }).fill(text)
      await row.getByRole('option', { name: text }).click()
    }
    await checkPage(page)
    await row.getByRole('button', { name: 'Save' }).click()
    await expect(row).toHaveCount(0)
  }
  await profile.getByRole('button', { name: 'Job history: add a change' }).click()
  await save('2024-01-15', { 'Job title': title })
  await expect(profile.getByText('Now', { exact: true })).toBeVisible()
  // The next one starts with what is true now.
  await profile.getByRole('button', { name: 'Job history: add a change' }).click()
  await expect(row.getByRole('combobox', { name: 'Job title' })).toHaveValue(title)
  await save('2099-01-01', { Manager: `Rosa Levi${mark}` })
  await expect(profile.getByText('Planned')).toBeVisible()
  await profile.getByRole('button', { name: 'Correct the entry from Jan 15, 2024' }).click()
  await save('2024-02-01', {})
  await profile.getByText('1 earlier version').click()
  await expect(profile.getByText(/From Jan 15, 2024/)).toBeVisible()
  await checkPage(page)
  await profile.getByRole('button', { name: 'Remove the entry from Jan 1, 2099' }).click()
  await page.getByRole('dialog', { name: 'Remove the entry?' }).getByRole('button', { name: 'Remove' }).click()
  await expect(profile.getByText('Planned')).toHaveCount(0)

  await profile.getByRole('button', { name: 'Pay history: add a change' }).click()
  const pay = page.getByRole('dialog', { name: /^Pay history/ })
  await pay.getByLabel('Pay', { exact: true }).fill('a lot')
  for (const [field, text] of [['Kind of pay', 'Salary'], ['Paid per', 'Year']] as const) {
    await pay.getByRole('combobox', { name: field }).click()
    await pay.getByRole('option', { name: text }).click()
  }
  await pay.getByRole('button', { name: 'Save' }).click()
  await expect(pay.getByText('Enter an amount, such as 52000.00 USD.')).toBeVisible()
  await pay.getByLabel('Pay', { exact: true }).fill('41000')
  await pay.getByRole('button', { name: 'Save' }).click()
  await expect(profile.getByText('41000.00 USD')).toBeVisible()
})
