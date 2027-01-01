import type { Schemas } from '../../api/client'
import { mostBytes, needsKey, patiently, size, Stopped, type Progress, type Reply } from '../patient'

export type { Progress }
export type Snapshot = Schemas['AwayImportSnapshot']
type Person = Snapshot['people'][number]
type Request = Snapshot['requests'][number]
type Route = 'time-off/person' | 'time-off/requests' | 'holidays'
export type Ask = (route: Route, body: object) => Promise<Reply>

/** What to read, and what is there already. */
export interface AwayPlan {
  site: string
  /** The day of the balances. */
  day: string
  timeOff: boolean
  holidays: boolean
  notes: boolean
  types: Snapshot['types']
  policies: Snapshot['policies']
  /** BambooHR's ids of those who are here. */
  people: string[]
  /** The years of the requests. */
  from: number
  to: number
  done?: Done
}
interface Done { people: Person[]; requests: Map<string, Request>; years: number; holidays: Snapshot['holidays']; pages: number; of: number; bytes: number }

/** Reads time off and holidays, one request at a time. What is done stays in the plan, so that calling it again goes on. */
export async function readAway(ask: Ask, plan: AwayPlan, on: (p: Progress) => void, signal: AbortSignal): Promise<Snapshot> {
  const done: Done = (plan.done ??= { people: [], requests: new Map(), years: 0, holidays: [], pages: 0, of: 1, bytes: size([plan.types, plan.policies]) })
  const people = plan.timeOff ? plan.people : []
  const years = plan.timeOff ? plan.to - plan.from + 1 : 0
  const progress = (): Progress => ({ done: done.people.length + done.years + done.pages, of: people.length + years + (plan.holidays ? done.of : 0) })
  const count = (data: unknown) => {
    done.bytes += size(data)
    if (done.bytes > mostBytes) throw new Stopped('tooLarge')
  }
  async function get<T>(route: Route, body: object) {
    try {
      return await patiently<T>(() => ask(route, body), (waiting) => on(waiting ? { ...progress(), waiting } : progress()), signal)
    } catch (e) {
      if (needsKey(e)) plan.done = undefined
      throw e
    }
  }

  on(progress())
  while (done.people.length < people.length) {
    const id = people[done.people.length]!
    const { balances, policies, hidden } = await get<Omit<Person, 'id'>>('time-off/person', { person: id, day: plan.day })
    const one = { id, balances, policies, hidden }
    count(one)
    done.people.push(one)
    on(progress())
  }
  while (done.years < years) {
    const { requests } = await get<{ requests: Request[] }>('time-off/requests', { year: plan.from + done.years, notes: plan.notes })
    // One that is in two years comes twice.
    const more = requests.filter((q) => !done.requests.has(q.id))
    count(more)
    for (const q of more) done.requests.set(q.id, q)
    done.years++
    on(progress())
  }
  while (plan.holidays && done.pages < done.of) {
    const { holidays, pages } = await get<{ holidays: Snapshot['holidays']; pages: number }>('holidays', { page: done.pages + 1 })
    const more = holidays.filter((h) => !done.holidays.some((o) => o.id === h.id))
    count(more)
    done.holidays.push(...more)
    done.pages++
    done.of = Math.max(pages, done.pages)
    on(progress())
  }
  return {
    site: plan.site, day: plan.day, notes: plan.timeOff && plan.notes, read: { timeOff: plan.timeOff, holidays: plan.holidays },
    types: plan.timeOff ? plan.types : [], policies: plan.timeOff ? plan.policies : [], people: done.people, requests: [...done.requests.values()], holidays: done.holidays,
  }
}
