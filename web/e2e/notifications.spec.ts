import { expect, test } from '@playwright/test'
import { checkPage, giveDays, hire, june, open, signInAs, unique } from './helpers'

test('notifications inbox, real request, mark read, decide clears bell, and preferences', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'Company reminders setting is shared across projects.')

  // Create manager and employee with a time-off balance so real requests generate notifications.
  const tag = unique()
  const manager = await hire(page, 'Mgr', tag)
  const employee = await hire(page, 'Emp', tag, manager.id)
  const typeId = await giveDays(page, `Leave ${tag}`, 10, employee.id)

  // Toggle admin company reminders setting and personal email preference first (while signed in as admin).
  await open(page, '/notifications')
  await expect(page.getByRole('heading', { name: 'Notifications' })).toBeVisible()
  const emailBox = page.getByLabel('Send me emails')
  await expect(emailBox).toBeChecked()
  await emailBox.uncheck()
  await expect(emailBox).not.toBeChecked()
  await emailBox.check()
  await expect(emailBox).toBeChecked()

  const remindersBox = page.getByLabel('Send email reminders')
  await expect(remindersBox).toBeChecked()
  await remindersBox.uncheck()
  await expect(remindersBox).not.toBeChecked()
  await remindersBox.check()
  await expect(remindersBox).toBeChecked()

  // Employee submits a time-off request -> manager gets an unread notification.
  await signInAs(page, employee.email)
  const req1 = await page.request.put(`/api/v1/employees/${employee.id}/time_off/request`, {
    data: { start: june(0), end: june(0), timeOffTypeId: Number(typeId), status: 'requested', dates: [{ ymd: june(0), amount: 1 }] },
  })
  expect(req1.ok()).toBe(true)

  // Manager sees the unread badge on the header bell, opens /notifications, checks list + Mark as read.
  await signInAs(page, manager.email)
  await open(page, '/')
  const bellUnread = page.getByRole('link', { name: 'Notifications (1 unread)' })
  await expect(bellUnread).toBeVisible()
  await bellUnread.click()
  await expect(page.getByRole('heading', { name: 'Notifications' })).toBeVisible()
  await expect(page.getByText('A request is waiting for your approval.')).toBeVisible()
  await checkPage(page)

  const markReadBtn = page.getByRole('button', { name: 'Mark as read' }).first()
  await expect(markReadBtn).toBeVisible()
  await markReadBtn.click()
  await expect(markReadBtn).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Notifications', exact: true })).toBeVisible()

  // Employee submits a 2nd request -> manager decides on /approvals -> bell unread badge clears automatically.
  await signInAs(page, employee.email)
  const req2 = await page.request.put(`/api/v1/employees/${employee.id}/time_off/request`, {
    data: { start: june(1), end: june(1), timeOffTypeId: Number(typeId), status: 'requested', dates: [{ ymd: june(1), amount: 1 }] },
  })
  expect(req2.ok()).toBe(true)

  await signInAs(page, manager.email)
  await open(page, '/approvals')
  await expect(page.getByRole('link', { name: 'Notifications (1 unread)' })).toBeVisible()
  await page.getByRole('button', { name: new RegExp(`Approve.*Emp ${tag}`) }).last().click()
  await page.locator('dialog[open]').getByRole('button', { name: 'Approve' }).click()
  await expect(page.getByRole('link', { name: 'Notifications', exact: true })).toBeVisible()
})

test('notifications page in dark mode and Hebrew RTL', async ({ page }) => {
  await open(page, '/notifications', 'en', 'dark')
  await expect(page.getByRole('heading', { name: 'Notifications' })).toBeVisible()
  await checkPage(page)

  await open(page, '/notifications', 'he', 'light')
  await checkPage(page)
})
