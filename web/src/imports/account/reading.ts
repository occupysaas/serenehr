import type { Schemas } from '../../api/client'
import { mostBytes, needsKey, patiently, size, Stopped, type Progress, type Reply } from '../patient'

export type Snapshot = Schemas['AccountSnapshot']
type Person = Schemas['BambooHRPerson']

export { Stopped, type Progress, type Reply }
export type Ask = (route: 'people' | 'table' | 'person', body: object) => Promise<Reply>

/** What to read, and what is there already. */
export interface Plan {
  site: string
  fields: Snapshot['fields']
  tables: Snapshot['tables']
  /** All columns of the tables by their names, also those that aren't wanted. */
  known: Record<string, string[]>
  done?: Done
}
interface Done {
  people: Map<string, Person>
  total: number
  cursors: string[]
  /** Whether everyone is in the list. */
  listed: boolean
  rows: Snapshot['rows']
  more: Snapshot['more']
  /** How many requests about persons are done. */
  asked: number
  bytes: number
}
const mostPeople = 2000
/** How many fields go into one request. */
const some = 400
/** Reads an account, one request at a time. What is done stays in the plan, so that calling it again goes on. */
export async function read(ask: Ask, plan: Plan, on: (p: Progress) => void, signal: AbortSignal): Promise<Snapshot> {
  const fresh = (): Done => ({ people: new Map(), total: 0, cursors: [], listed: false, rows: {}, more: {}, asked: 0, bytes: size([plan.fields, plan.tables]) })
  let done = (plan.done ??= fresh())
  const wanted = plan.fields.filter((f) => !f.never)
  const listed = wanted.filter((f) => f.listed).map((f) => f.name)
  const others = wanted.filter((f) => !f.listed).map((f) => f.name)
  const parts = Array.from({ length: Math.ceil(others.length / some) }, (_, i) => others.slice(i * some, (i + 1) * some))
  const tables = plan.tables.filter((t) => !t.never)

  const progress = (): Progress => {
    const pages = done.cursors.length + (done.listed ? 1 : 0)
    // A page has 250 people at most, so this can be too low until the list is complete.
    const allPages = done.listed ? pages : Math.max(pages + 1, Math.ceil(done.total / 250))
    const people = done.listed ? done.people.size : Math.max(done.total, done.people.size)
    return { done: pages + Object.keys(done.rows).length + done.asked, of: allPages + tables.length + people * parts.length }
  }
  const count = (data: unknown) => {
    done.bytes += size(data)
    if (done.bytes > mostBytes) throw new Stopped('tooLarge')
  }
  async function get<T>(route: Parameters<Ask>[0], body: object) {
    try {
      return await patiently<T>(() => ask(route, body), (waiting) => on(waiting ? { ...progress(), waiting } : progress()), signal)
    } catch (e) {
      if (needsKey(e)) plan.done = undefined
      throw e
    }
  }

  count([])
  on(progress())
  for (let again = 0; !done.listed;) {
    const cursor = done.cursors.at(-1)
    let page: { people: Person[]; next: string | null; total: number }
    try {
      page = await get('people', { fields: listed, tables: tables.map((t) => t.name), ...(cursor && { cursor }) })
    } catch (e) {
      if (!(e instanceof Stopped) || e.reason !== 'cursor' || ++again === 3) throw e
      done = plan.done = fresh()
      continue
    }
    done.total = page.total
    const more = page.people.filter((p) => !done.people.has(p.id))
    for (const p of more) done.people.set(p.id, p)
    if (page.total > mostPeople || done.people.size > mostPeople) throw new Stopped('tooMany')
    count(more)
    // A list that goes round would never end.
    if (page.next && !done.cursors.includes(page.next)) done.cursors.push(page.next)
    else done.listed = true
    on(progress())
  }
  for (const t of tables) {
    if (done.rows[t.name]) continue
    const answer = await get<{ rows: Snapshot['rows'][string]; more: string[] }>('table', { table: t.name, columns: t.columns.filter((c) => !c.never).map((c) => c.name) })
    count(answer.rows)
    done.more[t.name] = answer.more.filter((name) => !plan.known[t.name]?.includes(name))
    count(done.more[t.name])
    done.rows[t.name] = answer.rows
    on(progress())
  }
  const people = [...done.people.values()]
  while (done.asked < people.length * parts.length) {
    const p = people[Math.floor(done.asked / parts.length)]!
    const answer = await get<{ values: Person['values'] }>('person', { person: p.id, fields: parts[done.asked % parts.length] })
    count(answer.values)
    // What isn't in the answer stays missing, which isn't the same as empty.
    Object.assign(p.values, answer.values)
    done.asked++
    on(progress())
  }
  return { site: plan.site, total: done.total, fields: plan.fields, tables: plan.tables, people, rows: done.rows, more: done.more }
}
