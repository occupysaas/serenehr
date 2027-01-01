import { expect, test, type Page } from '@playwright/test'
import { checkPage, hire, open, signInAs, unique } from './helpers'

test.use({ actionTimeout: 10_000 })

const letters = () => unique().replace(/\d/g, (d) => 'ghijklmnop'[Number(d)]!)
const digits = () => String(Math.floor(Math.random() * 1e12) + 1e6)
const secret = 'made-up-key-0123456789'
const path = '/people/import/bamboohr/files'
type Answer = { status: number; body: object }

/** An account with two people who are here. The lists and the copies are made up, and the rest is our server's. */
async function company(page: Page) {
  const tag = letters()
  const [mei, jonas, contracts, health, one, two, big, none] = Array.from({ length: 8 }, digits) as [string, string, string, string, string, string, string, string]
  const site = `acme-${tag}`
  const field = (key: string, name: string) => ({ key, name, label: name, type: 'text', listed: true, options: null, never: false })
  const bring = async (site: string, ids: Record<string, string>) => {
    const snapshot = { site, total: Object.keys(ids).length, tables: [], rows: {}, more: {}, fields: [field('1', 'firstName'), field('2', 'lastName')], people: Object.entries(ids).map(([id, firstName]) => ({ id, values: { firstName, lastName: tag }, held: [] })) }
    const choices = { fields: { 1: 'firstName', 2: 'lastName' }, tables: {}, values: {}, sameName: false, gaps: true, sameSite: '-', seen: '' }
    const post = (path: string) => page.request.post(`/api/serenehr/1/imports/bamboohr${path}`, { multipart: { snapshot: JSON.stringify(snapshot), choices: JSON.stringify(choices) } })
    await expect(async () => {
      const preview = await post('/preview')
      expect(preview.ok(), await preview.text()).toBe(true)
      choices.seen = ((await preview.json()) as { digest: string }).digest
      expect((await post('')).ok()).toBe(true)
    }).toPass({ timeout: 30_000 })
  }
  // As in the tests of time off: those of people import from acme.
  await bring('acme', { [digits()]: 'Pia' })
  await bring(site, { [mei]: 'Mei', [jonas]: 'Jonas' })
  const file = (id: string, name: string, size: number) => ({ id, name, originalName: name, size, created: '2024-01-15T12:30:00Z', shared: false })
  return {
    tag, site, mei, jonas, one, two,
    lists: {
      [mei]: [{ id: contracts, name: `Contracts ${tag}`, files: [file(one, 'contract.pdf', 3 * 1024 * 1024), file(big, 'film.mov', 30 * 1024 * 1024)] }, { id: health, name: `Health ${tag}`, files: [file(two, 'letter.pdf', 512 * 1024)] }],
      [jonas]: [{ id: contracts, name: `Contracts ${tag}`, files: [file(none, 'nothing.txt', 0)] }],
    } as Record<string, { id: string; name: string; files: object[] }[]>,
  }
}
type Company = Awaited<ReturnType<typeof company>>

async function serve(page: Page, all: Company, spoil: Record<string, Answer[]> = {}) {
  const copied: string[] = []
  await page.route(/\/imports\/bamboohr\/files\/(list|copy)$/, async (route) => {
    const body = route.request().postDataJSON() as { key: string; person: string; file?: { id: string } }
    expect(body.key).toBe(secret)
    const other = spoil[body.file?.id ?? 'list']?.shift()
    if (other) return route.fulfill({ status: other.status, json: other.body })
    if (body.file) copied.push(body.file.id)
    await route.fulfill({ json: body.file ? { copied: true } : { categories: all.lists[body.person] ?? [], hidden: !all.lists[body.person] } })
  })
  return copied
}
const refused = (status: number, reason: string, more: object = {}): Answer => ({ status, body: { error: { message: 'x', fields: { reason, ...more } } } })
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 2, name, exact: true })
const next = (page: Page) => page.getByRole('button', { name: 'Next', exact: true }).click()
async function connect(page: Page, all: Company) {
  await page.getByLabel('Name of the account').fill(all.site)
  await page.getByLabel('API key').fill(secret)
  await next(page)
}

test('copy files, with one that waits and one that fails', async ({ page }) => {
  test.setTimeout(90_000)
  const all = await company(page)
  const copied = await serve(page, all, { [all.one]: [refused(429, 'busy', { wait: '60' })], [all.two]: [refused(422, 'otherSize')] })
  await open(page, '/people/import/bamboohr')
  await page.getByRole('link', { name: 'Import files' }).click()
  await connect(page, all)

  await expect(heading(page, 'Where it goes')).toBeFocused()
  await next(page)
  await expect(page.getByText('Fill this in.')).toHaveCount(2)
  const contracts = page.getByRole('group', { name: `Contracts ${all.tag}` })
  const health = page.getByRole('group', { name: `Health ${all.tag}` })
  await expect(contracts).toContainText('3 files')
  await expect(contracts).toContainText('33 megabytes')
  await contracts.getByLabel('Does it hold medical files?').selectOption('No')
  await health.getByLabel('Does it hold medical files?').selectOption('Yes')
  await expect(health.getByText('Only people with access to this medical category see them.')).toBeVisible()
  await expect(health.getByLabel('Goes to').locator('option', { hasText: 'Tax Forms' })).toHaveCount(0)
  await expect(health.getByLabel('Goes to')).toHaveValue('new')
  await checkPage(page)
  await next(page)

  await expect(heading(page, 'What will be copied')).toBeFocused()
  await expect(page.getByText('2 files will be copied, with 3.5 megabytes.')).toBeVisible()
  const not = page.getByRole('list', { name: 'These can’t be copied' })
  await expect(not).toContainText(`\u2068Mei ${all.tag}\u2069: \u2068film.mov\u2069 · It is larger than 25 MB.`)
  await expect(not).toContainText(`\u2068Jonas ${all.tag}\u2069: \u2068nothing.txt\u2069 · It is empty.`)
  await checkPage(page)
  await page.getByRole('button', { name: 'Copy', exact: true }).click()

  await expect(heading(page, 'Copying')).toBeFocused()
  await expect(page.getByText('BambooHR asks to wait.')).toBeVisible()
  await page.getByRole('button', { name: 'Stop' }).click()
  await checkPage(page)
  // Leaving the page asks first.
  await page.getByRole('link', { name: 'SERENEHR' }).click()
  await page.getByRole('button', { name: 'Keep editing' }).click()
  await page.getByRole('button', { name: 'Continue' }).click()

  await expect(heading(page, 'Done')).toBeFocused()
  await expect(page.getByText('1 file was copied.')).toBeVisible()
  await expect(page.getByRole('list', { name: 'These weren’t copied' })).toContainText(`\u2068Mei ${all.tag}\u2069: \u2068letter.pdf\u2069 · It has another size than BambooHR’s list says.`)
  await checkPage(page)
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(page.getByText('2 files were copied.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0)
  await expect(page.getByText('Delete the key in BambooHR now')).toBeVisible()
  expect(copied).toEqual([all.one, all.two])

  // Nobody is asked about these categories again.
  await page.getByRole('button', { name: 'Import again' }).click()
  await expect(page.getByLabel('API key')).toHaveValue('')
  await connect(page, all)
  await expect(heading(page, 'What will be copied')).toBeVisible()
  await expect(page.getByLabel('Does it hold medical files?')).toHaveCount(0)
})

test('a category that is left out, and a key that is refused', async ({ page }) => {
  test.setTimeout(60_000)
  const all = await company(page)
  const copied = await serve(page, all, { [all.one]: [refused(422, 'key')] })
  await open(page, path)
  await connect(page, all)
  await page.getByRole('group', { name: `Health ${all.tag}` }).getByLabel('Goes to').selectOption('Don’t import')
  await page.getByRole('group', { name: `Contracts ${all.tag}` }).getByLabel('Does it hold medical files?').selectOption('No')
  await next(page)
  await expect(page.getByText('1 file will be copied, with 3 megabytes.')).toBeVisible()
  await page.getByRole('button', { name: 'Copy', exact: true }).click()
  await expect(heading(page, 'Connect')).toBeFocused()
  await expect(page.getByText('BambooHR doesn’t accept this key.')).toBeVisible()
  // With another key it goes on, and nothing is read or asked again.
  await page.getByLabel('API key').fill(secret)
  await next(page)
  await expect(page.getByText('1 file was copied.')).toBeVisible()
  expect(copied).toEqual([all.one])
})

const choose = async (page: Page, name: string, medical: string, to?: string) => {
  const category = page.getByRole('group', { name })
  await category.getByLabel('Does it hold medical files?').selectOption(medical)
  if (to) await category.getByLabel('Goes to').selectOption(to)
}

test('something is hidden, somebody else answers, and there is nothing left', async ({ page }) => {
  test.setTimeout(90_000)
  const all = await company(page)
  delete all.lists[all.jonas]
  Object.assign(all.lists[all.mei]![1]!.files[0]!, { created: '' })
  await serve(page, all)
  await open(page, path)
  await connect(page, all)
  await choose(page, `Contracts ${all.tag}`, 'No')
  await choose(page, `Health ${all.tag}`, 'Yes')
  await next(page)
  const copy = page.getByRole('button', { name: 'Copy', exact: true })
  await expect(page.getByText('BambooHR shows no files for 1 person.')).toBeVisible()
  await expect(page.getByText('1 file has no day that we can read.')).toBeVisible()
  await copy.click()
  await expect(page.getByText('Tick this to go on.')).toBeVisible()
  await checkPage(page)
  await page.getByLabel('Import although something is missing').check()

  // Meanwhile somebody else says that the second one isn't medical.
  const health = all.lists[all.mei]![1]!
  const other = await page.request.post('/api/serenehr/1/imports/bamboohr/files/categories', { data: { site: all.site, categories: { [health.id]: { to: 'new', name: health.name, medical: false } } } })
  expect(other.ok(), await other.text()).toBe(true)
  await copy.click()
  await expect(page.getByText('Somebody else has said where one of these categories goes, and not the same.')).toBeVisible()
  // The first one still has no answer, and comes up again.
  await expect(page.getByRole('group', { name: `Contracts ${all.tag}` })).toBeVisible()
  await next(page)
  const where = page.getByRole('list', { name: 'Where it goes' })
  await expect(where).toContainText(`\u2068${health.name}\u2069: \u2068${health.name}\u2069`)
  await expect(where).not.toContainText('Medical')
  await checkPage(page)

  // Our server stores nothing here, so a second run is made up.
  await page.route(/\/files\/overview$/, async (route) => {
    const reply = await route.fetch()
    const body = (await reply.json()) as { known: string[] }
    await route.fulfill({ response: reply, json: { ...body, here: 3, known: [all.one, all.two, (all.lists[all.mei]![0]!.files[1] as { id: string }).id] } })
  })
  await open(page, path)
  await connect(page, all)
  await choose(page, `Contracts ${all.tag}`, 'No')
  await next(page)
  await expect(page.getByText('There is nothing to copy.')).toBeVisible()
  await expect(copy).toHaveCount(0)
  await checkPage(page)
  await page.getByRole('link', { name: 'Other parts of the import' }).click()
  await expect(heading(page, 'People and their history')).toBeVisible()
})

test('another account after a refused key, and slow answers', async ({ page }) => {
  test.setTimeout(60_000)
  const all = await company(page)
  await serve(page, all, { [all.one]: [refused(422, 'key')] })
  const held: (() => void)[] = []
  const hold = () => new Promise<void>((go) => held.push(go))
  const release = async () => {
    await expect.poll(() => held.length).toBe(1)
    held.pop()!()
  }
  await page.route(/\/bamboohr\/parts/, async (route) => {
    await hold()
    await route.fulfill({ json: { people: [all.mei], from: 2026, today: '2026-06-15', last: { people: null, timeOff: null, files: null }, can: { timeOff: true, newTypes: true, holidays: true, files: true } } })
  })
  await page.route(/\/files\/categories$/, async (route) => {
    await hold()
    await route.continue()
  })
  await open(page, path)
  await connect(page, all)
  await expect(page.getByLabel('Name of the account')).not.toBeEditable()
  await expect(page.getByLabel('API key')).not.toBeEditable()
  await release()
  await choose(page, `Contracts ${all.tag}`, 'No')
  await choose(page, `Health ${all.tag}`, 'No')
  await next(page)
  await page.getByRole('button', { name: 'Copy', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Back' })).toBeDisabled()
  await release()
  await expect(page.getByText('BambooHR doesn’t accept this key.')).toBeVisible()
  // The other account has categories with the same ids, and nobody has answered for them.
  await connect(page, { ...all, site: `other-${all.tag}` })
  await release()
  await expect(page.getByRole('group', { name: `Contracts ${all.tag}` }).getByLabel('Does it hold medical files?')).toHaveValue('')
  await expect(page.getByRole('group', { name: `Health ${all.tag}` }).getByLabel('Does it hold medical files?')).toHaveValue('')
})

test('nobody but an administrator', async ({ page }) => {
  const { email } = await hire(page, 'Rosa', `Files${letters()}`)
  const users = (await (await page.request.get('/api/v1/meta/users')).json()) as Record<string, { id: number; email: string }>
  const user = String(Object.values(users).find((u) => u.email.toLowerCase() === email)!.id)
  const made = await page.request.post('/api/serenehr/1/roles', { data: { name: `Files ${letters()}`, permissions: ['employees.add', 'files.manage'], members: [user], access: [] } })
  expect(made.ok(), await made.text()).toBe(true)
  await signInAs(page, email)
  await open(page, '/people/import/bamboohr')
  await expect(page.getByText('Only administrators can import files.')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Import files' })).toHaveCount(0)
  await checkPage(page)
  await open(page, path)
  await expect(page.getByText('Only administrators can import files.')).toBeVisible()
  await expect(page.locator('main input')).toHaveCount(0)
})

for (const [locale, theme] of [['de', 'dark'], ['he', 'light']] as const) {
  test(`files from BambooHR in ${locale}, ${theme}`, async ({ page }) => {
    test.setTimeout(60_000)
    const all = await company(page)
    const long = `<b>x</b> ${'Donaudampfschiff'.repeat(5)}`
    // Whoever is read first names it.
    for (const of of [all.mei, all.jonas]) all.lists[of]![0]!.name = `${long} ${all.tag}`
    Object.assign(all.lists[all.mei]![0]!.files[1]!, { name: `${long}.mov` })
    await serve(page, all, { [all.one]: [refused(422, 'missing')] })
    await open(page, path, locale, theme)
    await page.locator('main input').first().fill(all.site)
    await page.locator('main input').last().fill(secret)
    await page.locator('main button[type=submit]').click()
    await expect(page.getByText('<b>x</b>').first()).toBeVisible()
    for (const select of await page.locator('main fieldset select:first-of-type').all()) if (!(await select.inputValue())) await select.selectOption('no')
    await checkPage(page)
    await page.locator('main button[type=submit]').click()
    await expect(page.getByText(`${long}.mov`)).toBeVisible()
    // The name comes before the reason, in the direction of the page.
    const [name, reason] = await page.locator('main li', { hasText: 'nothing.txt' }).evaluate((line) => {
      const text = document.createTreeWalker(line, NodeFilter.SHOW_TEXT).nextNode()!
      const at = (from: number, to: number) => {
        const range = document.createRange()
        range.setStart(text, from)
        range.setEnd(text, to)
        return range.getBoundingClientRect().x
      }
      const dot = text.textContent!.indexOf('·')
      return [at(0, dot), at(dot + 2, text.textContent!.length)] as const
    })
    expect(name < reason).toBe(locale !== 'he')
    await checkPage(page)
    await page.locator('main button[type=submit]').click()
    await expect(page.getByText('contract.pdf')).toBeVisible()
    await checkPage(page)
  })
}
