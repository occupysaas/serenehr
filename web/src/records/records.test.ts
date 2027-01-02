import { expect, test } from 'vitest'
import { i18n } from '../i18n'
import { keepingText, kindName, mayChoose, months, needsReason, sameName, sourceLink, standingText, type Person, type Standing } from './records'

const t = i18n.global.t
const standing = (more: Partial<Standing> = {}): Standing => ({ kind: 'pay', count: 1, rows: 1, kept: false, made: '', required: '2020-01-01', due: '2022-01-01', isDue: false, over: false, ...more })
const person = (more: Partial<Person> = {}): Person => ({ id: '1', name: 'Dana Example', left: '2015-01-01', redacted: false, held: false, confirmed: true, settings: { early: false, action: 'delete' }, kinds: [], moved: [], seen: 'x', passOn: [], requests: [], ...more })

test('periods are in years where they can be, in every language', async () => {
  const all: Record<string, string[]> = {
    en: ['No time', '1 month', '18 months', '1 year', '3 years'],
    de: ['Keine Zeit', '1 Monat', '18 Monate', '1 Jahr', '3 Jahre'],
    fr: ['Aucune durée', '1 mois', '18 mois', '1 an', '3 ans'],
    'pt-BR': ['Nenhum tempo', '1 mês', '18 meses', '1 ano', '3 anos'],
    he: ['ללא זמן', '1 חודש', '18 חודשים', '1 שנה', '3 שנים'],
  }
  for (const [code, texts] of Object.entries(all)) {
    i18n.global.setLocaleMessage(code, (await import(`../locales/${code}.json`)).default)
    i18n.global.locale.value = code as 'en'
    expect([0, 1, 18, 12, 36].map((n) => months(t, n)), code).toEqual(texts)
  }
  i18n.global.locale.value = 'en'
})

test('the typed name can have other spaces around it and other capital letters', () => {
  expect(sameName(' dana example ', 'Dana Example')).toBe(true)
  expect(sameName('ÉMILE', 'Émile')).toBe(true)
  expect(sameName('Dana', 'Dana Example')).toBe(false)
  expect(sameName('', '')).toBe(false)
})

test('a source is a link to the rule', () => {
  expect(sourceLink('29 CFR 1910.1020(d)(1)(i)')).toBe('https://www.ecfr.gov/current/title-29/section-1910.1020')
  expect(sourceLink('26 CFR 31.6001-1(e)')).toBe('https://www.ecfr.gov/current/title-26/section-31.6001-1')
  expect(sourceLink('8 CFR 274a.2(b)(2)(i)')).toBe('https://www.ecfr.gov/current/title-8/section-274a.2')
})

test('kinds of files have the name of their category', () => {
  expect(kindName(t, 'pay', {})).toBe('Pay history')
  expect(kindName(t, 'file:3', { 'file:3': 'Tax' })).toBe('Files: Tax')
  expect(kindName(t, 'file:4', {})).toBe('Files: #4')
})

test('what can be chosen', () => {
  expect(mayChoose(standing({ isDue: true, over: true }), person())).toBe(true)
  expect(mayChoose(standing(), person())).toBe(false)
  expect(mayChoose(standing({ isDue: true, count: 0 }), person())).toBe(false)
  expect(mayChoose(standing({ isDue: true }), person({ held: true }))).toBe(false)
  expect(mayChoose(standing({ isDue: true }), person({ redacted: true }))).toBe(false)
  expect(mayChoose(standing({ isDue: true }), person({ confirmed: false }))).toBe(false)
  const early = person({ settings: { early: true, action: 'delete' } })
  expect(mayChoose(standing(), early)).toBe(true)
  expect(needsReason(standing(), false)).toBe(true)
  expect(needsReason(standing({ isDue: true }), false)).toBe(false)
  // With a request what no law asks for can go, and of somebody who works here only what is voluntary.
  expect(mayChoose(standing({ over: true }), person(), true)).toBe(true)
  expect(mayChoose(standing({ over: false }), person(), true)).toBe(false)
  expect(needsReason(standing({ over: true }), true)).toBe(false)
  expect(mayChoose(standing({ kind: 'voluntary' }), person({ left: '' }), true)).toBe(true)
  expect(mayChoose(standing({ kind: 'voluntary' }), person({ left: '' }))).toBe(false)
  expect(mayChoose(standing({ kind: 'job' }), person({ left: '', settings: { early: true, action: 'delete' } }), true)).toBe(false)
})

test('why something stays', () => {
  expect(standingText(t, standing({ isDue: true, over: true }), person())).toBe('Due since Jan 1, 2022')
  expect(standingText(t, standing({ over: true }), person())).toBe('No law asks for it anymore. Your rules keep it until Jan 1, 2022.')
  expect(standingText(t, standing(), person())).toBe('Required until Jan 1, 2020, and due on Jan 1, 2022')
  expect(standingText(t, standing({ required: '', due: '' }), person({ left: '' }))).toBe('Needed while they work here')
  expect(standingText(t, standing({ kind: 'voluntary' }), person({ left: '' }))).toBe('Can go if they ask for it')
  expect(standingText(t, standing({ count: 0, kept: true }), person())).toBe('Only facts without a name are left, and they stay')
})

test.each([
  ['stays', 'This has to be kept for now. An administrator can say more.'],
  ['held', 'Something went wrong. Check your connection, then try again.'],
  ['required', 'This person left, and this has to be kept for some time. An administrator sees until when under Records.'],
  ['rules', 'This person left. An administrator has to confirm the rules under Records before anything of theirs can be deleted.'],
  ['redacted', 'The name was taken out of these records. They can’t change anymore.'],
  ['another', 'Something went wrong. Check your connection, then try again.'],
])('an ordinary page explains %s', (reason, text) => {
  expect(keepingText(t, { error: { error: { message: 'x', fields: { reason } } } })).toBe(text)
})
test('an ordinary page explains a failure without a reason', () => {
  expect(keepingText(t, undefined)).toBe('Something went wrong. Check your connection, then try again.')
})
