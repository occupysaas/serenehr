import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Progress, Reply } from '../patient'
import { copyAll, readLists, type Item, type ListPlan } from './copying'

const item = (id: string): Item => ({ id, person: '11', category: '31', name: `${id}.pdf`, originalName: 'x', size: 3, created: '', shared: false })
const list = (person: string) => ({ categories: [{ id: '31', name: 'Contracts', files: [{ id: `${person}0`, name: 'a.pdf', originalName: 'a', size: 3, created: '', shared: false }] }], hidden: false })

/** Copies each file once. `spoil` has other answers for the next requests of a file or person. */
function server(spoil: Record<string, Reply[]> = {}) {
  const asked: string[] = []
  const ask = async (route: string, body: object): Promise<Reply> => {
    const b = body as { person: string; file?: Item }
    const what = b.file?.id ?? b.person
    asked.push(what)
    return spoil[what]?.shift() ?? { data: route === 'list' ? list(b.person) : { copied: true } }
  }
  return { ask, asked }
}
async function settled<T>(start: (on: (p: Progress) => void, signal: AbortSignal) => Promise<T>, stop = new AbortController()) {
  const told: Progress[] = []
  const end = start((p) => told.push(p), stop.signal).then((value) => ({ value, reason: '' }), (e: { reason: string }) => ({ value: undefined, reason: e.reason }))
  await vi.runAllTimersAsync()
  return { ...(await end), told, waits: told.flatMap((p) => p.waiting ?? []) }
}
beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())
const down: Reply = { reason: 'down' }

describe('copyAll', () => {
  it('goes on after one that fails', async () => {
    const s = server({ 2: [{ reason: 'missing' }], 3: [down, down, down], 4: [{ data: { copied: false } }] })
    const { value, told, waits } = await settled((on, signal) => copyAll(s.ask, ['1', '2', '3', '4', '5'].map(item), on, signal))
    expect(value).toEqual({ copied: 2, failed: [{ id: '2', reason: 'missing' }, { id: '3', reason: 'down' }] })
    expect(s.asked.join()).toBe('1,2,3,3,3,4,5')
    expect(waits).toEqual([5, 10])
    expect(told.at(-1)).toEqual({ done: 5, of: 5 })
  })
  it('counts one whose answer was lost', async () => {
    const was: Reply = { data: { copied: false } }
    const s = server({ 1: [down, was], 2: [was], 3: [{ reason: 'busy', wait: 1 }, was] })
    const files = ['1', '2', '3'].map(item)
    expect((await settled((on, signal) => copyAll(s.ask, files, on, signal))).value).toEqual({ copied: 1, failed: [] })
    expect(files.map((f) => f.state)).toEqual(['copied', 'known', 'known'])
  })
  it('counts one that was stopped after it was stored', async () => {
    const stop = new AbortController()
    let first = true
    const ask = async (): Promise<Reply> => {
      if (!first) return { data: { copied: false } }
      first = false
      stop.abort()
      return { reason: 'down' }
    }
    const files = [item('1')]
    expect((await settled((on, signal) => copyAll(ask, files, on, signal), stop)).reason).toBe('stopped')
    expect((await settled((on, signal) => copyAll(ask, files, on, signal))).value!.copied).toBe(1)
  })
  it('waits as long as it is told', async () => {
    const s = server({ 1: [{ reason: 'busy', wait: 7 }] })
    const { value, waits } = await settled((on, signal) => copyAll(s.ask, [item('1')], on, signal))
    expect([value, waits]).toEqual([{ copied: 1, failed: [] }, [7]])
  })
  it('stops, and goes on with the rest', async () => {
    const s = server({ 2: [{ reason: 'busy', wait: 500 }] })
    const files = ['1', '2', '3'].map(item)
    const stop = new AbortController()
    setTimeout(() => stop.abort(), 1000)
    expect((await settled((on, signal) => copyAll(s.ask, files, on, signal), stop)).reason).toBe('stopped')
    s.asked.length = 0
    const { value, told } = await settled((on, signal) => copyAll(s.ask, files, on, signal))
    expect(s.asked.join()).toBe('2,3')
    expect(value).toEqual({ copied: 3, failed: [] })
    expect(told[0]).toEqual({ done: 1, of: 3 })
  })
  it('stops for a refused key, and keeps what is done', async () => {
    const s = server({ 2: [{ reason: 'key' }] })
    const files = ['1', '2'].map(item)
    expect((await settled((on, signal) => copyAll(s.ask, files, on, signal))).reason).toBe('key')
    s.asked.length = 0
    expect((await settled((on, signal) => copyAll(s.ask, files, on, signal))).value!.copied).toBe(2)
    expect(s.asked.join()).toBe('2')
  })
  it('tries those again that failed', async () => {
    const s = server({ 1: [{ reason: 'otherSize' }] })
    const files = ['1', '2'].map(item)
    await settled((on, signal) => copyAll(s.ask, files, on, signal))
    s.asked.length = 0
    expect((await settled((on, signal) => copyAll(s.ask, files, on, signal))).value).toEqual({ copied: 2, failed: [] })
    expect(s.asked.join()).toBe('1')
  })
})

describe('readLists', () => {
  it('reads each person once, also after a break', async () => {
    const s = server({ 12: [down, down, down], 13: [{ data: { categories: [], hidden: true } }] })
    const plan: ListPlan = { people: ['11', '12', '13'] }
    expect((await settled((on, signal) => readLists(s.ask, plan, on, signal))).reason).toBe('down')
    s.asked.length = 0
    const { value } = await settled((on, signal) => readLists(s.ask, plan, on, signal))
    expect(s.asked.join()).toBe('12,13')
    expect(value!.files.map((f) => `${f.person} ${f.id} ${f.category}`)).toEqual(['11 110 31', '12 120 31'])
    expect(value!.categories).toEqual([{ id: '31', name: 'Contracts' }])
    expect(value!.hidden).toBe(1)
  })
})
