import { expect, test } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

// Nobody has the role HR in these tests, so the administrators approve.
test('someone changes a detail at once, and asks for others', async ({ page }) => {
  const last = `Tanaka${unique()}`
  const mei = await hire(page, 'Mei', last)
  await signInAs(page, mei.email)
  await open(page, `/people?employee=${mei.id}`)
  const profile = page.getByRole('dialog', { name: last })
  const edit = (group: string) => page.getByRole('dialog', { name: group, exact: true })
  await profile.getByRole('button', { name: 'Edit: Name' }).click()
  const name = edit('Name')
  await expect(name.getByLabel('Last name')).toHaveAccessibleDescription('Someone has to approve this.')
  await expect(name.getByLabel('Preferred name')).toHaveAccessibleDescription('')
  await expect(name.getByLabel('Note')).toHaveCount(0)
  await name.getByLabel('Preferred name').fill('Em')
  await name.getByLabel('Last name').fill(`Berg${last}`)
  await name.getByLabel('Note').fill('I married in June')
  await checkPage(page)
  await name.getByRole('button', { name: 'Save' }).click()
  await expect(name).toHaveCount(0)
  await expect(profile.getByRole('status').filter({ hasText: 'Saved: Preferred name.' })).toHaveText('Saved: Preferred name. Someone has to approve: Last name.')
  await expect(profile.getByText(`Asked for: Berg${last}`)).toBeVisible()
  await expect(profile.getByText('Waiting for Ada Bello')).toBeVisible()
  await expect(profile.getByText('I married in June')).toBeVisible()
  await checkPage(page)

  // The address joins it, and what was asked for is still in the form.
  await profile.getByRole('button', { name: 'Edit: Home address' }).click()
  await edit('Home address').getByLabel('City').fill('Porto')
  await edit('Home address').getByRole('button', { name: 'Save' }).click()
  await expect(profile.getByText('Asked for: Porto')).toBeVisible()
  await expect(profile.getByText(`Asked for: Berg${last}`)).toBeVisible()
  await profile.getByRole('button', { name: 'Edit: Name' }).click()
  await expect(name.getByLabel('Last name')).toHaveValue(`Berg${last}`)
  // The note is there too, and isn't replaced without being seen.
  await name.getByLabel('Middle name').fill('Lin')
  await expect(name.getByLabel('Note')).toHaveValue('I married in June')
  await name.getByLabel('Middle name').fill('')
  await name.getByRole('button', { name: 'Close' }).click()

  await profile.getByRole('button', { name: 'Take back' }).click()
  const back = page.getByRole('dialog', { name: 'Take back what you asked for' })
  await checkPage(page)
  await back.getByRole('button', { name: 'Take back' }).click()
  await expect(profile.getByText('Asked for:')).toHaveCount(0)
  await expect(profile.getByRole('button', { name: 'Take back' })).toHaveCount(0)
})

for (const [locale, theme] of [['en', 'dark'], ['he', 'light']] as const) {
  test(`an administrator answers, in ${locale}, ${theme}`, async ({ page }) => {
    const last = `Levi${unique()}`
    const noa = await hire(page, 'Noa', last)
    const texts = locale === 'he'
      ? { approve: 'אישור', refuse: 'דחייה' }
      : { approve: 'Approve', refuse: 'Refuse' }
    const ask = async (fields: Record<string, string>) => {
      await signInAs(page, noa.email)
      expect((await page.request.post(`/api/serenehr/1/employees/${noa.id}/details`, { data: { fields, note: 'We moved' } })).ok()).toBe(true)
    }
    const asked = page.getByRole('main').getByRole('listitem').filter({ hasText: `Noa ${last}` })
    await ask({ city: 'Porto', birthDate: '1990-02-28' })
    await signInAs(page, process.env.E2E_EMAIL!)
    await open(page, '/approvals', locale, theme)
    await expect(asked).toContainText('Porto')
    await expect(asked).toContainText('1990')
    await expect(asked).toContainText('We moved')
    await checkPage(page)
    await asked.getByRole('button', { name: texts.refuse }).click()
    const dialog = page.locator('dialog[open]')
    await dialog.getByRole('button', { name: texts.refuse }).click()
    await expect(dialog.getByRole('alert').filter({ hasText: /./ })).toHaveCount(1)
    await dialog.locator('textarea').fill('Which street?')
    await checkPage(page)
    await dialog.getByRole('button', { name: texts.refuse }).click()
    await expect(asked).toHaveCount(0)

    await signInAs(page, noa.email)
    await page.goto(`/people?employee=${noa.id}`)
    await expect(page.locator('dialog[open]').getByText('Which street?')).toBeVisible()
    await checkPage(page)

    await ask({ city: 'Lisbon' })
    await signInAs(page, process.env.E2E_EMAIL!)
    await page.goto('/approvals')
    await asked.getByRole('button', { name: texts.approve }).click()
    await dialog.getByRole('button', { name: texts.approve }).click()
    await expect(asked).toHaveCount(0)
    const { city } = await (await page.request.get(`/api/v1/employees/${noa.id}?fields=city`)).json()
    expect(city).toBe('Lisbon')
  })
}

test('a role lets people ask to change their own record, and nothing else', async ({ page }) => {
  await open(page, '/roles')
  await page.getByRole('button', { name: 'Add a role' }).click()
  const role = page.locator('dialog[open]')
  const name = `Asks ${unique()}`
  await role.getByLabel('Name of the role').fill(name)
  const own = role.getByRole('tabpanel').filter({ visible: true })
  await own.locator('summary', { hasText: 'Contact' }).click()
  await own.getByLabel('Work email').selectOption('Can ask to change')
  await own.locator('summary', { hasText: 'Job history' }).click()
  await expect(own.getByLabel('Job title').locator('option', { hasText: 'Can ask to change' })).toHaveCount(0)
  await expect(own.getByLabel('Everything', { exact: false }).first().locator('option', { hasText: 'Can ask to change' })).toHaveCount(0)
  await checkPage(page)
  await role.getByRole('tab', { name: 'Everyone', exact: true }).click()
  await own.locator('summary', { hasText: 'Contact' }).click()
  await expect(own.getByLabel('Work email').locator('option', { hasText: 'Can ask to change' })).toHaveCount(0)
  await role.getByRole('button', { name: 'Save' }).click()
  await expect(role).toHaveCount(0)
  const { roles } = await (await page.request.get('/api/serenehr/1/roles')).json()
  expect(roles.find((r: { name: string }) => r.name === name).access).toEqual([{ scope: 'self', field: 'workEmail', level: 'ask' }])
})

test('the rule warns about managers', async ({ page }) => {
  await open(page, '/approvals')
  await page.getByRole('button', { name: 'Edit: Own details' }).click()
  const rule = page.getByRole('dialog', { name: 'Own details' })
  const warning = rule.getByText('Managers will see home addresses')
  await expect(warning).toHaveCount(0)
  await rule.getByRole('combobox', { name: 'Who approves' }).fill('Manager')
  await rule.getByRole('option', { name: 'Manager', exact: true }).click()
  await expect(warning).toBeVisible()
  await checkPage(page)
})
