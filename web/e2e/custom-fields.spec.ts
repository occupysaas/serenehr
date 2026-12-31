import { expect, test } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

test.describe.serial('custom fields', () => {
test('an administrator creates custom fields and grid/history tables, uses them on profiles, and hides them from users without access', async ({ page }) => {
  test.setTimeout(60_000)
  const tag = unique()
  const fieldName = `Badge ${tag}`
  const gridName = `Certs ${tag}`
  const histName = `Bonus ${tag}`
  const secretVal = `SECRET-${tag}`

  // 1. Open /custom-fields and create a custom field (verifying sensitive is checked by default).
  await open(page, '/custom-fields')
  await checkPage(page)

  await page.getByRole('button', { name: 'Add a custom field' }).click()
  const fieldDialog = page.getByRole('dialog', { name: 'Add a custom field' })
  await expect(fieldDialog.getByLabel('Sensitive')).toBeChecked()
  await fieldDialog.getByLabel('Label').fill(fieldName)
  await checkPage(page)
  await fieldDialog.getByRole('button', { name: 'Save' }).click()
  await expect(fieldDialog).toHaveCount(0)
  await expect(page.getByRole('listitem').filter({ hasText: fieldName })).toBeVisible()

  // 2. Switch to Tables tab and create a grid table (undated) and a history table (dated).
  await page.getByRole('tab', { name: 'Tables' }).click()
  await page.getByRole('button', { name: 'Add a custom table' }).click()
  const gridDialog = page.getByRole('dialog', { name: 'Add a custom table' })
  await gridDialog.getByLabel('Table name').fill(gridName)
  await gridDialog.getByLabel('Table kind').selectOption('grid')
  await gridDialog.getByLabel('Label').first().fill('Cert Name')
  await expect(gridDialog.getByLabel('Sensitive').first()).toBeChecked()
  await gridDialog.getByRole('button', { name: 'Save' }).click()
  await expect(gridDialog).toHaveCount(0)
  await expect(page.getByRole('heading', { name: gridName })).toBeVisible()

  await page.getByRole('button', { name: 'Add a custom table' }).click()
  const histDialog = page.getByRole('dialog', { name: 'Add a custom table' })
  await histDialog.getByLabel('Table name').fill(histName)
  await histDialog.getByLabel('Table kind').selectOption('history')
  await histDialog.getByLabel('Label').first().fill('Bonus Note')
  await histDialog.getByRole('button', { name: 'Save' }).click()
  await expect(histDialog).toHaveCount(0)
  await expect(page.getByRole('heading', { name: histName })).toBeVisible()
  await checkPage(page)

  // 3. Hire an employee, set custom field + grid row + history row in their profile.
  const person = await hire(page, 'Nora', `Custom${tag}`)
  await open(page, '/people')
  await page.getByRole('button', { name: new RegExp(`Nora Custom${tag}`) }).click()
  const profile = page.getByRole('dialog', { name: `Nora Custom${tag}` })
  await expect(profile.getByRole('heading', { name: 'Custom fields' })).toBeVisible()
  await profile.getByRole('button', { name: 'Edit: Custom fields' }).click()
  const editCustom = page.getByRole('dialog', { name: 'Custom fields' })
  await editCustom.getByLabel(fieldName).fill(secretVal)
  await editCustom.getByRole('button', { name: 'Save' }).click()
  await expect(editCustom).toHaveCount(0)
  await expect(profile.getByText(secretVal)).toBeVisible()

  // Job tab: add undated grid row and dated history row.
  await profile.getByRole('tab', { name: 'Job' }).click()
  await profile.getByRole('button', { name: `${gridName}: add a change` }).click()
  const addGrid = page.getByRole('dialog', { name: `${gridName}: add a change` })
  await expect(addGrid.getByLabel('From')).toHaveCount(0)
  await addGrid.getByLabel('Cert Name').fill(`First Aid ${tag}`)
  await addGrid.getByRole('button', { name: 'Save' }).click()
  await expect(addGrid).toHaveCount(0)
  await expect(profile.getByText(`First Aid ${tag}`)).toBeVisible()

  await profile.getByRole('button', { name: `${histName}: add a change` }).click()
  const addHist = page.getByRole('dialog', { name: `${histName}: add a change` })
  await expect(addHist.getByLabel('From')).toBeVisible()
  await addHist.getByLabel('Bonus Note').fill(`Launch ${tag}`)
  await addHist.getByRole('button', { name: 'Save' }).click()
  await expect(addHist).toHaveCount(0)
  await expect(profile.getByText(`Launch ${tag}`)).toBeVisible()
  await checkPage(page)

  // 4. Sign in as Nora (no custom field grants): she sees nothing from the custom field or tables!
  await signInAs(page, person.email)
  await open(page, '/people')
  await page.getByRole('button', { name: new RegExp(`Nora Custom${tag}`) }).click()
  const ownProfile = page.getByRole('dialog', { name: `Nora Custom${tag}` })
  await expect(ownProfile.getByText(secretVal)).toHaveCount(0)
  await expect(ownProfile.getByText(fieldName)).toHaveCount(0)
  await ownProfile.getByRole('tab', { name: 'Job' }).click()
  await expect(ownProfile.getByText(gridName)).toHaveCount(0)
  await expect(ownProfile.getByText(histName)).toHaveCount(0)
  await expect(ownProfile.getByText(`First Aid ${tag}`)).toHaveCount(0)
})

test('custom fields handle required int 0, comma choices, and table archive/restore', async ({ page }) => {
  const tag = unique()
  const intField = `Floor ${tag}`
  const multiField = `Regions ${tag}`
  const tblName = `ArchiveTbl ${tag}`

  await open(page, '/custom-fields')

  // Create required int field in the Personal section so it never interferes with Custom fields edits in parallel projects.
  await page.getByRole('button', { name: 'Add a custom field' }).click()
  let dlg = page.getByRole('dialog', { name: 'Add a custom field' })
  await dlg.getByLabel('Label').fill(intField)
  await dlg.getByLabel('Type').selectOption('int')
  await dlg.getByLabel('Profile section').selectOption('personal')
  await dlg.getByLabel('Required').check()
  await dlg.getByRole('button', { name: 'Save' }).click()
  await expect(dlg).toHaveCount(0)

  try {
    // Create multilist field with a comma inside an option name.
    await page.getByRole('button', { name: 'Add a custom field' }).click()
    dlg = page.getByRole('dialog', { name: 'Add a custom field' })
    await dlg.getByLabel('Label').fill(multiField)
    await dlg.getByLabel('Type').selectOption('multilist')
    await dlg.getByLabel('Choices').fill('Sales, Europe\nR&D, North')
    await dlg.getByRole('button', { name: 'Save' }).click()
    await expect(dlg).toHaveCount(0)

    // Create custom table, archive it, and restore it.
    await page.getByRole('tab', { name: 'Tables' }).click()
    await page.getByRole('button', { name: 'Add a custom table' }).click()
    dlg = page.getByRole('dialog', { name: 'Add a custom table' })
    await dlg.getByLabel('Table name').fill(tblName)
    await dlg.getByLabel('Label').first().fill('Note')
    await dlg.getByRole('button', { name: 'Save' }).click()
    await expect(dlg).toHaveCount(0)
    const tblSection = page.locator('section').filter({ has: page.getByRole('heading', { name: tblName }) })
    await tblSection.getByRole('button', { name: 'Archive', exact: true }).click()
    const archSection = page.locator('section').filter({ has: page.getByRole('heading', { name: 'Archived tables' }) })
    await expect(archSection.getByText(tblName)).toBeVisible()
    await archSection.getByRole('listitem').filter({ hasText: tblName }).getByRole('button', { name: 'Restore', exact: true }).click()
    await expect(page.getByRole('heading', { name: tblName })).toBeVisible()

    // Hire an employee and save "0" in the required int field (About the person section) and "Sales, Europe" in the multilist (Custom fields).
    const person = await hire(page, 'Zoe', `Edge${tag}`)
    await open(page, '/people')
    await page.getByRole('button', { name: new RegExp(`Zoe Edge${tag}`) }).click()
    const profile = page.getByRole('dialog', { name: `Zoe Edge${tag}` })
    await profile.getByRole('button', { name: 'Edit: About the person' }).click()
    const editPersonal = page.getByRole('dialog', { name: 'About the person' })
    // Fill any required Floor fields created by a parallel project in the same DB, too.
    for (const input of await editPersonal.locator('input[aria-required="true"]').all()) {
      if (!(await input.inputValue())) await input.fill('0')
    }
    await editPersonal.getByLabel(intField).fill('0')
    await editPersonal.getByRole('button', { name: 'Save' }).click()
    await expect(editPersonal).toHaveCount(0)
    // Re-open About the person to verify "0" round-tripped cleanly!
    await profile.getByRole('button', { name: 'Edit: About the person' }).click()
    const editPersonalAgain = page.getByRole('dialog', { name: 'About the person' })
    await expect(editPersonalAgain.getByLabel(intField)).toHaveValue('0')
    await editPersonalAgain.getByRole('button', { name: 'Cancel' }).click()
    await expect(editPersonalAgain).toHaveCount(0)

    await profile.getByRole('button', { name: 'Edit: Custom fields' }).click()
    const edit = page.getByRole('dialog', { name: 'Custom fields' })
    await edit.getByLabel(multiField).click()
    await page.getByRole('option', { name: 'Sales, Europe' }).click()
    await edit.getByRole('button', { name: 'Save' }).click()
    await expect(edit).toHaveCount(0)
    await expect(profile.getByRole('tabpanel', { name: 'Personal' }).getByText('Sales, Europe')).toBeVisible()
    // Re-open Custom fields to verify "Sales, Europe" round-tripped cleanly!
    await profile.getByRole('button', { name: 'Edit: Custom fields' }).click()
    const editAgain = page.getByRole('dialog', { name: 'Custom fields' })
    await expect(editAgain.getByRole('list', { name: multiField }).getByText('Sales, Europe')).toBeVisible()
    await editAgain.getByRole('button', { name: 'Cancel' }).click()
    await expect(editAgain).toHaveCount(0)
    void person
  } finally {
    // Always archive the required int field so other projects/tests never see a required empty custom field.
    await open(page, '/custom-fields')
    const item = page.getByRole('list', { name: 'Fields' }).getByRole('listitem').filter({ hasText: intField })
    if (await item.count()) {
      await item.getByRole('button', { name: 'Archive', exact: true }).click()
      await expect(item).toHaveCount(0)
    }
  }
})

test('custom fields page checks dark mode and RTL Hebrew', async ({ page }) => {
  await open(page, '/custom-fields', 'en', 'dark')
  await checkPage(page)
  await open(page, '/custom-fields', 'he', 'light')
  await checkPage(page)
})
})
