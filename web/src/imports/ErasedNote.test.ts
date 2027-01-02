import { createApp, h } from 'vue'
import { expect, it } from 'vitest'
import { i18n } from '../i18n'
import ErasedNote from './ErasedNote.vue'

function shown(erased?: { people: number; parts: number }) {
  const root = document.createElement('div')
  const app = createApp(() => h(ErasedNote, { erased }))
  app.use(i18n).mount(root)
  const lines = [...root.querySelectorAll('li')].map((li) => li.textContent)
  app.unmount()
  return lines
}

it('says how many people an import leaves out', () => {
  expect(shown()).toEqual([])
  expect(shown({ people: 0, parts: 0 })).toEqual([])
  expect(shown({ people: 1, parts: 2 })).toEqual(['1 person was deleted here and doesn’t come back.', 'Some records of 2 people were deleted here and don’t come back.'])
})
