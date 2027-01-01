import { describe, expect, it } from 'vitest'
import { apart, unable } from './files'

describe('files', () => {
  it('keeps names of either direction apart from the text around them', () => {
    expect(apart('נועה', 'a.pdf')).toBe('\u2068נועה\u2069: \u2068a.pdf\u2069')
  })
  it('says what can’t be copied', () => {
    const of = (size: number) => unable({ id: '1', person: '1', category: '1', name: '', originalName: '', size, created: '', shared: false })
    expect([0, 1, 25 * 1024 * 1024, 25 * 1024 * 1024 + 1].map(of)).toEqual(['empty', '', '', 'tooLarge'])
  })
})
