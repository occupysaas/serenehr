import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { experienceKey, places } from './jobs'

const read = (path: string) => JSON.parse(readFileSync(path, 'utf8'))

test('the preview has the words of the public page', () => {
  const page = read('../internal/jobs/texts.json') as Record<string, Record<string, string>>
  expect(Object.keys(page)).toHaveLength(5)
  for (const [locale, words] of Object.entries(page)) {
    const ours = read(`src/locales/${locale}.json`) as Record<string, string>
    for (const place of places) expect(ours[`jobPlace.${place}`], locale).toBe(words[place])
    for (const [level, key] of Object.entries(experienceKey)) expect(ours[`jobExperience.${key}`], locale).toBe(words[level])
  }
})
