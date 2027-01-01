import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Reply } from '../patient'
import { readAway, type AwayPlan, type Progress } from './reading'

const plan = (more: Partial<AwayPlan> = {}): AwayPlan => ({
  site: 'acme', day: '2026-06-15', timeOff: true, holidays: true, notes: false, people: ['11', '12'], from: 2025, to: 2027,
  types: [{ id: '78', name: 'Vacation', units: 'days' }], policies: [], ...more,
})
const request = (id: string) => ({ id, person: '11', type: '78', typeName: 'Vacation', units: 'days', state: 'approved', start: '2025-12-31', end: '2026-01-01', created: '', amount: '2', days: [], note: '', answer: '' })
const day = (id: string) => ({ id, name: `Day ${id}`, start: '2026-01-01', end: null, public: true, countries: [], audience: { mode: 'ALL_EMPLOYEES', lists: [], specific: [], additional: [], exempt: [] }, pay: null })

/** Two people, a request in two years, and two pages of holidays. `spoil` has other answers for the next requests of a route. */
function server(spoil: Record<string, (Reply | undefined)[]> = {}) {
  const asked: [string, Record<string, unknown>][] = []
  const ask = async (route: string, body: object): Promise<Reply> => {
    const b = body as Record<string, unknown>
    asked.push([route, b])
    const other = spoil[route]?.shift()
    if (other) return other
    if (route === 'time-off/person') return { data: { balances: [], policies: [], hidden: b.person === '12' } }
    if (route === 'time-off/requests') return { data: { requests: b.year === 2027 ? [] : [request('901'), request(String(b.year))] } }
    return { data: { holidays: [day(String(b.page))], pages: 2 } }
  }
  return { ask, asked, routes: () => asked.map(([route, b]) => `${route.split('/').at(-1)} ${b.person ?? b.year ?? b.page}`).join(', ') }
}
const all = 'person 11, person 12, requests 2025, requests 2026, requests 2027, holidays 1, holidays 2'
async function run(ask: Parameters<typeof readAway>[0], p: AwayPlan, stop = new AbortController()) {
  const told: Progress[] = []
  const end = readAway(ask, p, (x) => told.push(x), stop.signal).then((snapshot) => ({ snapshot, reason: '' }), (e: { reason: string }) => ({ snapshot: undefined, reason: e.reason }))
  await vi.runAllTimersAsync()
  return { ...(await end), told, waits: told.flatMap((x) => x.waiting ?? []) }
}
beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

describe('readAway', () => {
  it('reads people, years and holidays, and a request of two years once', async () => {
    const s = server()
    const { snapshot, told } = await run(s.ask, plan())
    expect(s.routes()).toBe(all)
    expect(s.asked[0]![1]).toEqual({ person: '11', day: '2026-06-15' })
    expect(s.asked[2]![1]).toEqual({ year: 2025, notes: false })
    expect(snapshot!.people).toEqual([{ id: '11', balances: [], policies: [], hidden: false }, { id: '12', balances: [], policies: [], hidden: true }])
    expect(snapshot!.requests.map((q) => q.id)).toEqual(['901', '2025', '2026'])
    expect(snapshot!.holidays.map((h) => h.id)).toEqual(['1', '2'])
    expect(snapshot).toMatchObject({ site: 'acme', day: '2026-06-15', notes: false, read: { timeOff: true, holidays: true } })
    expect(told.at(-1)).toEqual({ done: 7, of: 7 })
    expect(told.every((x) => x.done <= x.of)).toBe(true)
  })
  it('reads only what is wanted', async () => {
    const s = server()
    const only = await run(s.ask, plan({ timeOff: false }))
    expect(s.routes()).toBe('holidays 1, holidays 2')
    expect(only.snapshot).toMatchObject({ types: [], policies: [], people: [], requests: [], read: { timeOff: false, holidays: true } })
    const other = server()
    await run(other.ask, plan({ holidays: false, notes: true }))
    expect(other.routes()).toBe(all.split(', holidays')[0])
    expect(other.asked[2]![1].notes).toBe(true)
  })
  it('waits, stops, and goes on from there', async () => {
    const down: Reply = { reason: 'down' }
    const s = server({ 'time-off/person': [{ reason: 'busy', wait: 7 }], 'time-off/requests': [undefined, down, down, down] })
    const p = plan()
    const { reason, waits } = await run(s.ask, p)
    expect([reason, waits]).toEqual(['down', [7, 5, 10]])
    s.asked.length = 0
    const { snapshot } = await run(s.ask, p)
    expect(s.routes()).toBe('requests 2026, requests 2027, holidays 1, holidays 2')
    expect(snapshot!.requests).toHaveLength(3)
  })
  it.each(['key', 'forbidden'])('starts again after %s', async (reason) => {
    const s = server({ holidays: [{ reason }] })
    const p = plan()
    expect((await run(s.ask, p)).reason).toBe(reason)
    s.asked.length = 0
    await run(s.ask, p)
    expect(s.routes()).toBe(all)
  })
  it('stops with too much', async () => {
    const big = { ...request('1'), note: 'ä'.repeat(17 * 1024 * 1024) }
    expect((await run(server({ 'time-off/requests': [{ data: { requests: [big] } }] }).ask, plan())).reason).toBe('tooLarge')
  })
  it('stops when it is told to', async () => {
    const stop = new AbortController()
    setTimeout(() => stop.abort(), 1000)
    expect((await run(server({ holidays: [{ reason: 'busy', wait: 500 }] }).ask, plan(), stop)).reason).toBe('stopped')
  })
})
