import { expect, test } from 'vitest'
import languages from './locales/languages.json'
import { pluralRule } from './plurals.mjs'

// A text can have fewer forms than its language. Hebrew has a third one, for two.
test('every number finds one of the forms that a text has', () => {
  for (const { code } of languages) {
    for (const n of [0, 1, 2, 3, 11, 100, 1_000_000]) for (const forms of [1, 2, 3]) expect(pluralRule(code)(n, forms), `${code} ${n} of ${forms}`).toBeLessThan(forms)
  }
  expect([1, 2, 3].map((n) => pluralRule('he')(n, 2))).toEqual([0, 1, 1])
})
