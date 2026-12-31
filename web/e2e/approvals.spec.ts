import { execFileSync } from 'node:child_process'
import { expect, test } from '@playwright/test'
import { checkPage, open, unique } from './helpers'
import { password } from './setup'

// Rules are for the whole company, so one test changes them.
test('an administrator decides who approves time off', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'The other project would change the same rule.')
  await open(page, '/approvals')
  await page.getByRole('button', { name: 'Edit: Time off' }).click()
  const rule = page.getByRole('dialog', { name: 'Time off' })
  await rule.getByRole('button', { name: 'Add a step' }).click()
  await rule.getByRole('button', { name: 'Save' }).click()
  await expect(rule.getByText('Choose at least one.')).toBeVisible()
  const second = rule.getByRole('group', { name: 'Step 2' })
  for (const who of ['Role: HR', 'Manager’s manager']) {
    await second.getByRole('combobox', { name: 'Who approves' }).fill(who)
    await second.getByRole('option', { name: who }).click()
  }
  await second.getByLabel('How many are needed').selectOption('All of them are needed')
  await checkPage(page)
  await rule.getByRole('button', { name: 'Save' }).click()
  await expect(rule).toHaveCount(0)
  await expect(page.getByText('Step 2 · All of them are needed')).toBeVisible()
  await expect(page.getByRole('listitem').filter({ hasText: 'Step 2' }).getByText('Role: HR').first()).toBeVisible()
  await checkPage(page)

  await page.goto('/roles')
  await page.getByRole('button', { name: 'Remove the role HR' }).click()
  await page.locator('dialog[open]').getByRole('button', { name: 'Remove' }).click()
  await expect(page.getByText('This role approves requests.')).toBeVisible()

  await page.goto('/approvals')
  await page.getByRole('button', { name: 'Edit: Time off' }).click()
  await rule.getByRole('button', { name: 'Remove step 2' }).click()
  await rule.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Step 2')).toHaveCount(0)
})

test('someone stands in', async ({ page }) => {
  const last = `Levi${unique()}`
  const add = async (firstName: string) => (await (await page.request.post('/api/v1/employees', { data: { firstName, lastName: last } })).json()) as { id: string }
  await add('Noa')
  await add('Omar')
  const { id } = await add('Rosa')
  const email = `${last}@example.com`.toLowerCase()
  execFileSync('../serenehr', ['add-user', '-email', email, '-name', `Rosa ${last}`], { input: password })
  expect((await page.request.put(`/api/serenehr/1/employees/${id}/account`, { data: { email } })).ok()).toBe(true)
  await open(page, '/approvals', 'en', 'dark')
  await page.getByRole('button', { name: 'Add a stand-in' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add a stand-in' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Enter a date.')).toHaveCount(2)
  const choose = async (field: string, name: string) => {
    await dialog.getByRole('combobox', { name: field }).fill(name)
    await dialog.getByRole('option', { name }).click()
  }
  await choose('Who is away', `Noa ${last}`)
  await choose('Who stands in', `Omar ${last}`)
  const year = new Date().getUTCFullYear() + 1
  await dialog.getByLabel('First day').fill(`${year}-03-02`)
  await dialog.getByLabel('Last day').fill(`${year}-03-06`)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('This person can’t sign in. Choose someone else.')).toBeVisible()
  await checkPage(page)
  await choose('Who stands in', `Rosa ${last}`)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toHaveCount(0)
  const row = page.getByRole('list', { name: 'Stand-ins' }).getByRole('listitem').filter({ hasText: `Rosa ${last} for Noa ${last}` })
  await expect(row.getByText(/Mar 2, \d+ to Mar 6/)).toBeVisible()
  await checkPage(page)
  await row.getByRole('button', { name: `Remove Rosa ${last} for Noa ${last}` }).click()
  await page.locator('dialog[open]').getByRole('button', { name: 'Remove' }).click()
  await expect(row).toHaveCount(0)
})
