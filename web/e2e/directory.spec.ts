import { expect, test, type Page } from '@playwright/test'
import { checkPage, open, unique } from './helpers'

async function hire(page: Page, data: object) {
  return (await (await page.request.post('/api/v1/employees', { data })).json()).id as string
}

test('the directory finds people, and the chart opens by keyboard', async ({ page }) => {
  const last = `Bello${unique()}`
  const top = await hire(page, { firstName: 'Rosa', lastName: last, workEmail: `${last}@example.com`, workPhone: '+1 555 0100', workPhoneExtension: '7' })
  const middle = await hire(page, { firstName: 'Mei', lastName: last, reportsTo: top })
  await hire(page, { firstName: 'Noa', lastName: last, reportsTo: middle })
  await open(page, '/directory')
  await page.getByLabel('Search by name, job or place').fill(last)
  const people = page.getByRole('tabpanel').getByRole('listitem')
  await expect(people).toHaveCount(3)
  await expect(page.getByRole('link', { name: '+1 555 0100 ext. 7' })).toBeVisible()
  await checkPage(page)

  await page.getByRole('tab', { name: 'Who reports to whom' }).click()
  const button = page.getByRole('button', { name: `Mei ${last}: 1 direct report` })
  await expect(page.getByRole('tabpanel').getByText(`Noa ${last}`)).toHaveCount(0)
  await button.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('tabpanel').getByText(`Noa ${last}`)).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('tabpanel').getByText(`Noa ${last}`)).toHaveCount(0)
  // Finding someone opens everyone above.
  await page.getByRole('combobox', { name: 'Find someone in the chart' }).fill(`Noa ${last}`)
  await page.getByRole('option').first().click()
  await expect(page.locator('[aria-current=true]').filter({ hasText: `Noa ${last}` })).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Choose what it shows' }).click()
  await expect(page.getByLabel('Mobile phone')).not.toBeChecked()
  await checkPage(page)
})

for (const [locale, theme] of [['fr', 'dark'], ['he', 'light']] as const) {
  test(`the chart in ${locale}, ${theme}`, async ({ page }) => {
    const top = await hire(page, { firstName: 'Ada', lastName: `Levi${unique()}` })
    await hire(page, { firstName: 'Jonas', lastName: 'Weber', reportsTo: top })
    await open(page, '/directory', locale, theme)
    await page.getByRole('tab').nth(1).click()
    await expect(page.getByRole('tabpanel').getByRole('listitem').first()).toBeVisible()
    await checkPage(page)
  })
}

test('a photo is chosen, shown and removed', async ({ page }) => {
  const id = await hire(page, { firstName: 'Mei', lastName: `Photo${unique()}` })
  await open(page, `/people?employee=${id}`)
  await page.getByRole('button', { name: 'Change the photo' }).click()
  const dialog = page.getByRole('dialog', { name: 'Change the photo' })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Choose a photo first.')).toBeVisible()
  await dialog.getByLabel('New photo').setInputFiles({ name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('no picture') })
  await expect(dialog.getByText(/can’t be read as a picture/)).toBeVisible()
  await dialog.getByLabel('New photo').setInputFiles({ name: 'me.png', mimeType: 'image/png', buffer: await page.screenshot() })
  await expect(dialog.getByRole('img', { name: 'How the photo will look' })).toBeVisible()
  await checkPage(page)
  await dialog.getByRole('button', { name: 'Save' }).click()
  const photo = page.locator(`dialog[open] img[src^="/api/v1/employees/${id}/photo/"]`)
  await expect(photo).toBeVisible()
  await expect.poll(() => photo.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(170)
  await page.getByRole('button', { name: 'Change the photo' }).click()
  await dialog.getByRole('button', { name: 'Remove the photo' }).click()
  await expect(photo).toHaveCount(0)
})
