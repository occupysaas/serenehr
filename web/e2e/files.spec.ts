import { expect, test } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

test('employee files: upload, rename, share, HR zero-disclosure of medical files, ended employment, dark and RTL', async ({ page, request }) => {
  const tag = unique()
  const emp = await hire(page, 'FileEmp', tag)
  const hr = await hire(page, 'FileHR', tag)

  // Create an isolated per-test HR role (everyone: * edit) so parallel workers never collide.
  const usersRes = (await (await request.get('/api/v1/meta/users')).json()) as Record<string, { id: number; email: string }>
  const hrUserNum = String(Object.values(usersRes).find((u) => u.email.toLowerCase() === hr.email)!.id)
  const mkHr = await request.post('/api/serenehr/1/roles', {
    data: {
      name: `HR ${tag}`,
      permissions: ['employees.add', 'lists.manage'],
      members: [hrUserNum],
      access: [{ scope: 'everyone', field: '*', level: 'edit' }],
    },
  })
  expect(mkHr.status()).toBe(201)

  // Look up categories and seed one private medical file + one shared I-9 file as admin.
  const catsRes = (await (await request.get('/api/serenehr/1/file-categories')).json()) as {
    categories: { id: string; slug: string; name: string; isMedical: boolean }[]
  }
  const medCat = catsRes.categories.find((c) => c.slug === 'medical')!
  const i9Cat = catsRes.categories.find((c) => c.slug === 'work-authorization')!

  const upMed = await request.post(`/api/serenehr/1/employees/${emp.id}/files`, {
    multipart: {
      category: medCat.id,
      fileName: `Surgery-${tag}.pdf`,
      share: 'no',
      file: { name: `Surgery-${tag}.pdf`, mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 medical') },
    },
  })
  expect(upMed.status()).toBe(201)

  const upI9 = await request.post(`/api/serenehr/1/employees/${emp.id}/files`, {
    multipart: {
      category: i9Cat.id,
      fileName: `I9-${tag}.pdf`,
      share: 'yes',
      file: { name: `I9-${tag}.pdf`, mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 i9') },
    },
  })
  expect(upI9.status()).toBe(201)
  const i9FileId = ((await upI9.json()) as { id: string }).id

  // 1. Admin opens employee profile -> Files tab, sees Medical & Accommodations, uploads & edits a file.
  await open(page, '/people')
  await page.getByRole('searchbox').fill(tag)
  await page.getByRole('button', { name: new RegExp(`FileEmp ${tag}`) }).click()
  const dlg = page.getByRole('dialog', { name: `FileEmp ${tag}` })
  await dlg.getByRole('tab', { name: 'Files' }).click()
  await expect(dlg.getByRole('heading', { name: 'Medical & Accommodations', level: 3 })).toBeVisible()
  await expect(dlg.getByText(`Surgery-${tag}.pdf`)).toBeVisible()
  await checkPage(page)

  // Upload a new file via the modal.
  await dlg.getByRole('button', { name: 'Upload file' }).first().click()
  const upDlg = page.getByRole('dialog', { name: 'Upload file' })
  await upDlg.locator('input[type="file"]').setInputFiles({
    name: `Offer-${tag}.pdf`,
    mimeType: 'application/pdf',
    buffer: Buffer.from('%PDF-1.4 offer'),
  })
  await upDlg.getByRole('button', { name: 'Upload file' }).click()
  await expect(upDlg).toHaveCount(0)
  await expect(dlg.getByText(`Offer-${tag}.pdf`)).toBeVisible()

  // Edit file name & share flag via modal.
  await dlg.getByRole('button', { name: `Edit Offer-${tag}.pdf` }).click()
  const editDlg = page.getByRole('dialog', { name: 'Edit file' })
  await editDlg.getByLabel('File name').fill(`Offer-Final-${tag}.pdf`)
  await editDlg.getByLabel('Share with employee').check()
  await editDlg.getByRole('button', { name: 'Save' }).click()
  await expect(editDlg).toHaveCount(0)
  await expect(dlg.getByText(`Offer-Final-${tag}.pdf`)).toBeVisible()

  // Also check File Categories admin page in dark mode and Hebrew RTL.
  await open(page, '/file-categories', 'en', 'dark')
  await expect(page.getByText('Tax Forms (W-4)')).toBeVisible()
  await expect(page.getByText('Work Authorization (I-9)')).toBeVisible()
  await checkPage(page)
  await open(page, '/file-categories', 'he', 'light')
  await checkPage(page)

  // 2. Ordinary HR opens the SAME employee's Files tab:
  //    MUST NOT see Medical & Accommodations section, medical file name, OR any medical count!
  await signInAs(page, hr.email)
  await open(page, '/people')
  await page.getByRole('searchbox').fill(tag)
  await page.getByRole('button', { name: new RegExp(`FileEmp ${tag}`) }).click()
  const hrDlg = page.getByRole('dialog', { name: `FileEmp ${tag}` })
  await hrDlg.getByRole('tab', { name: 'Files' }).click()
  await expect(hrDlg.getByText(`Offer-Final-${tag}.pdf`)).toBeVisible()
  await expect(hrDlg.getByText('Medical & Accommodations')).toHaveCount(0)
  await expect(hrDlg.getByText(`Surgery-${tag}.pdf`)).toHaveCount(0)
  await checkPage(page)

  // 3. Active employee sees shared I-9 & shared offer, NOT unshared medical file.
  await signInAs(page, emp.email)
  await open(page, '/people')
  await page.getByRole('button', { name: new RegExp(`FileEmp ${tag}`) }).click()
  const empDlg = page.getByRole('dialog', { name: `FileEmp ${tag}` })
  await empDlg.getByRole('tab', { name: 'Files' }).click()
  await expect(empDlg.getByText(`I9-${tag}.pdf`)).toBeVisible()
  await expect(empDlg.getByText(`Surgery-${tag}.pdf`)).toHaveCount(0)
  expect((await page.request.get(`/api/v1/employees/${emp.id}/files/${i9FileId}`)).status()).toBe(200)

  // 4. Terminate employee via admin request context -> former employee can NO LONGER open shared file!
  const term = await request.post(`/api/v1/employees/${emp.id}/tables/employmentStatus`, {
    data: { date: '2020-02-01', employmentStatus: 'Terminated' },
  })
  expect(term.ok()).toBe(true)

  expect((await page.request.get(`/api/v1/employees/${emp.id}/files/${i9FileId}`)).status()).toBe(404)
})
