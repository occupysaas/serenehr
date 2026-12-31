import { expect, it } from 'vitest'
import { columnTick, fieldTick, firstTicks, looksSecret, planFor, type Report } from './account'

const field = (key: string, name: string, out = '') => ({ key, name, label: name, people: 0, missing: 0, out })
const report = {
  fields: [field('1', 'firstName'), field('2', 'customPet'), field('3', 'ssn', 'never')],
  tables: [{ name: 'compensation', label: 'Pay', rows: 0, out: '', more: [], columns: [field('10', 'date'), field('11', 'rate'), field('12', 'salaryAmount', 'place')] }],
  suggested: { fields: { 1: 'firstName', 2: 'new', 3: '' }, tables: { compensation: { to: 'compensation', label: '', kind: '', columns: { 10: 'date', 11: 'rate', 12: '' } } } },
} as unknown as Report

it('ticks what is ours, but not the day of a row, which nobody sees', () => {
  expect([...firstTicks(report)]).toEqual([fieldTick('1'), columnTick('compensation', '11')])
})
it('doesn’t read a table without a tick', () => {
  const known = (key: string, name: string) => ({ key, name, label: name, type: 'text', listed: true, options: null, never: false })
  const layout = { fields: [], tables: [{ name: 'compensation', label: 'Pay', dated: true, never: false, columns: [known('10', 'date'), known('11', 'rate'), known('12', 'salaryAmount')] }] }
  const ticked = firstTicks(report)
  expect(planFor('acme', layout, ticked).tables[0]!.columns.map((c) => c.name)).toEqual(['date', 'rate'])
  ticked.delete(columnTick('compensation', '11'))
  expect(planFor('acme', layout, ticked).tables).toEqual([])
})
it('knows names that look like the number of a document', () => {
  for (const name of ['Passport number', 'Driver’s license', 'Social Security', 'My SIN', 'Personalausweis', 'IBAN']) expect(looksSecret(name), name).toBe(true)
  for (const name of ['Pet', 'Shirt size', 'Single', 'Business unit']) expect(looksSecret(name), name).toBe(false)
})
