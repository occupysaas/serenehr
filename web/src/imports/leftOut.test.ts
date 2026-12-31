import { describe, expect, it } from 'vitest'
import type { Schemas } from '../api/client'
import { leftOutFile } from './leftOut'

const person = (cells: string[] | undefined, ...codes: string[]): Schemas['ImportPerson'] => ({
  line: 2, name: 'Mei', what: cells ? 'leftOut' : 'added', changes: [], cells, problems: codes.map((code) => ({ field: 'city', code, value: 'x' })),
})
const text = async (people: Schemas['ImportPerson'][], header = ['Name', 'City', 'Reason']) => {
  const bytes = new Uint8Array(await leftOutFile(header, people, (p) => `wrong: ${p.code}`).arrayBuffer())
  // The mark tells Excel that it is UTF-8. Decoding takes it off.
  expect([...bytes.slice(0, 3)]).toEqual([0xef, 0xbb, 0xbf])
  return new TextDecoder().decode(bytes)
}

describe('leftOutFile', () => {
  it('has only the people who were left out, with every reason', async () => {
    expect(await text([person(undefined), person(['Müller', 'Köln'], 'a', 'b')])).toBe('Name,City,Reason\r\nMüller,Köln,wrong: a wrong: b\r\n')
  })
  it('quotes what separates cells', async () => {
    expect(await text([person(['Levi, "Noa"', 'a\nb;c'], 'a')])).toBe('Name,City,Reason\r\n"Levi, ""Noa""","a\nb;c",wrong: a\r\n')
  })
  it('keeps a spreadsheet from running a cell', async () => {
    expect(await text([person(['=1+1', '+1 555 0100'], 'a'), person(['x;=1', "'t Hart"], 'a')], ['=Name', 'City', 'Reason'])).toBe(
      "'=Name,City,Reason\r\n'=1+1,'+1 555 0100,wrong: a\r\n\"x;'=1\",'t Hart,wrong: a\r\n",
    )
  })
})
