import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Schemas } from '../../api/client'
import { read, type Plan, type Progress, type Reply } from './reading'

const field = (name: string, listed = true): Schemas['BambooHRField'] => ({ key: name, name, label: name, type: 'text', listed, options: null, never: name === 'ssn' })
const plan = (more: Partial<Plan> = {}): Plan => ({
  site: 'acme', fields: [field('firstName'), field('customPet', false), field('ssn')],
  tables: [{ name: 'jobInfo', label: 'Job', dated: true, never: false, columns: [field('date'), field('jobTitle')] }, { name: 'employeePassports', label: 'P', dated: false, never: true, columns: [] }],
  known: { jobInfo: ['date', 'jobTitle', 'division'] }, ...more,
})
const person = (id: string) => ({ id, values: { firstName: `P${id}` }, held: [] })

/** A server with two pages of people. `spoil` has other answers for the next requests of a route. */
function server(spoil: Record<string, (Reply | undefined)[]> = {}, total = 3) {
  const asked: [string, Record<string, unknown>][] = []
  const ask = async (route: string, body: object): Promise<Reply> => {
    const b = body as Record<string, unknown>
    asked.push([route, b])
    const other = spoil[route]?.shift()
    if (other) return other
    if (route === 'people') return { data: b.cursor ? { people: [person('2'), person('3')], next: null, total } : { people: [person('1'), person('2')], next: 'c1', total } }
    if (route === 'table') return { data: { rows: [{ id: '9', person: '1', values: { jobTitle: 'Cook' } }], more: ['division', 'unknown'], hidden: false } }
    return { data: b.person === '2' ? { values: {}, hidden: true } : { values: { customPet: `Pet ${b.person}` }, hidden: false } }
  }
  return { ask, asked, routes: () => asked.map(([route]) => route).join(' ') }
}
const all = 'people people table person person person'
/** Runs until it ends, with a clock that doesn't wait. */
async function run(ask: Parameters<typeof read>[0], p: Plan, stop = new AbortController()) {
  const told: Progress[] = []
  const began = Date.now()
  const end = read(ask, p, (x) => told.push(x), stop.signal).then((snapshot) => ({ snapshot, reason: '' }), (e: { reason: string }) => ({ snapshot: undefined, reason: e.reason }))
  await vi.runAllTimersAsync()
  return { ...(await end), told, waits: told.flatMap((x) => x.waiting ?? []), seconds: (Date.now() - began) / 1000 }
}
beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

describe('read', () => {
  it('reads everything, and a person who is there twice once', async () => {
    const s = server()
    const { snapshot, told } = await run(s.ask, plan())
    expect(s.routes()).toBe(all)
    expect(s.asked[0]![1]).toEqual({ fields: ['firstName'], tables: ['jobInfo'] })
    expect(s.asked[1]![1].cursor).toBe('c1')
    expect(s.asked[2]![1]).toEqual({ table: 'jobInfo', columns: ['date', 'jobTitle'] })
    expect(s.asked[3]![1]).toEqual({ person: '1', fields: ['customPet'] })
    expect(snapshot!.people.map((p) => p.values)).toEqual([{ firstName: 'P1', customPet: 'Pet 1' }, { firstName: 'P2' }, { firstName: 'P3', customPet: 'Pet 3' }])
    expect(snapshot!.total).toBe(3)
    // A column that somebody didn't want isn't a surprise.
    expect(snapshot!.more).toEqual({ jobInfo: ['unknown'] })
    expect(snapshot!.rows.jobInfo).toHaveLength(1)
    expect(told.at(-1)).toEqual({ done: 6, of: 6 })
    expect(told.every((x) => x.done <= x.of)).toBe(true)
  })
  it('waits as long as BambooHR says, or longer each time', async () => {
    const busy: Reply = { reason: 'busy' }
    const { snapshot, waits, seconds } = await run(server({ table: [{ reason: 'busy', wait: 7 }, busy, busy, busy, busy, busy, busy] }).ask, plan())
    expect(waits).toEqual([7, 5, 10, 20, 40, 60, 60])
    expect(seconds).toBe(202)
    expect(snapshot).toBeDefined()
  })
  it('stops after no answer three times, and goes on from there', async () => {
    const down: Reply = { reason: 'down' }
    const s = server({ person: [undefined, down, down, down] })
    const p = plan()
    expect((await run(s.ask, p)).reason).toBe('down')
    expect(s.routes()).toBe('people people table person person person person')
    s.asked.length = 0
    const { snapshot } = await run(s.ask, p)
    expect(s.asked.map(([, b]) => b.person)).toEqual(['2', '3'])
    expect(snapshot!.people[0]!.values.customPet).toBe('Pet 1')
  })
  it.each(['key', 'forbidden'])('starts again after %s', async (reason) => {
    const s = server({ table: [{ reason }] })
    const p = plan()
    expect((await run(s.ask, p)).reason).toBe(reason)
    s.asked.length = 0
    await run(s.ask, p)
    expect(s.routes()).toBe(all)
  })
  it('reads the list again if BambooHR forgot where it was', async () => {
    const s = server({ people: [undefined, { reason: 'cursor' }] })
    expect((await run(s.ask, plan())).snapshot!.people).toHaveLength(3)
    expect(s.routes()).toBe(`people people ${all}`)
    expect((await run(server({ people: Array.from({ length: 9 }, () => ({ reason: 'cursor' })) }).ask, plan())).reason).toBe('cursor')
  })
  it('ends if the list goes round', async () => {
    const page: Reply = { data: { people: [person('1')], next: 'c1', total: 9 } }
    const s = server({ people: [page, page, page, page] })
    expect((await run(s.ask, plan())).snapshot!.people).toHaveLength(1)
    expect(s.routes()).toBe('people people table person')
  })
  it('stops with too many people or too much', async () => {
    const s = server({}, 2001)
    expect((await run(s.ask, plan())).reason).toBe('tooMany')
    expect(s.routes()).toBe('people')
    const text = 'ä'.repeat(17 * 1024 * 1024)
    expect((await run(server({ table: [{ data: { rows: [{ id: '1', person: '1', values: { jobTitle: text } }], more: [], hidden: false } }] }).ask, plan())).reason).toBe('tooLarge')
  })
  it('counts people after each page, and everything that is sent', async () => {
    const many = (from: number, n: number) => Array.from({ length: n }, (_, i) => person(String(from + i)))
    const pages: Reply[] = [{ data: { people: many(1, 1500), next: 'c1', total: 2000 } }, { data: { people: many(1501, 501), next: null, total: 2000 } }]
    const s = server({ people: pages })
    expect((await run(s.ask, plan())).reason).toBe('tooMany')
    expect(s.routes()).toBe('people people')
    const long = field('firstName')
    long.options = [{ id: '1', name: 'x'.repeat(33 * 1024 * 1024), archived: false }]
    expect((await run(server().ask, plan({ fields: [long] }))).reason).toBe('tooLarge')
    // Somebody who comes twice is only sent once.
    const big = { ...person('1'), values: { firstName: 'x'.repeat(20 * 1024 * 1024) } }
    const twice: Reply[] = [{ data: { people: [big], next: 'c1', total: 2 } }, { data: { people: [big, person('2')], next: null, total: 2 } }]
    expect((await run(server({ people: twice }).ask, plan({ tables: [] }))).snapshot!.people).toHaveLength(2)
  })
  it('stops when it is told to, also while it waits', async () => {
    const stop = new AbortController()
    const s = server({ table: [{ reason: 'busy', wait: 500 }] })
    setTimeout(() => stop.abort(), 1000)
    const { reason, seconds } = await run(s.ask, plan(), stop)
    expect([reason, seconds]).toEqual(['stopped', 1])
    expect(s.routes()).toBe('people people table')
  })
  it('asks for nothing about a person if the list has it all', async () => {
    const s = server()
    await run(s.ask, plan({ fields: [field('firstName')], tables: [] }))
    expect(s.routes()).toBe('people people')
  })
})
