import type { Schemas } from '../../api/client'
import { patiently, Stopped, type Progress, type Reply } from '../patient'

type Listed = Schemas['BambooHRFile']
/** A file of the account, with BambooHR's ids. `state` is what became of it. `unsure` says that an
 * answer didn't come, so that it can be here already. */
export interface Item extends Listed { person: string; category: string; state?: 'copied' | 'known'; unsure?: boolean }
export type Ask = (route: 'list' | 'copy', body: object) => Promise<Reply>

export interface ListPlan {
  /** BambooHR's ids of those who are here. */
  people: string[]
  done?: Lists & { read: number }
}
export interface Lists {
  files: Item[]
  categories: { id: string; name: string }[]
  /** How many people have no category that the key can see. */
  hidden: number
}

const waiting = (on: (p: Progress) => void, now: () => Progress) => (seconds?: number) => on(seconds ? { ...now(), waiting: seconds } : now())

/** Reads which files there are, a person at a time. Calling it again goes on. */
export async function readLists(ask: Ask, plan: ListPlan, on: (p: Progress) => void, signal: AbortSignal): Promise<Lists> {
  const done = (plan.done ??= { files: [], categories: [], hidden: 0, read: 0 })
  const now = (): Progress => ({ done: done.read, of: plan.people.length })
  on(now())
  while (done.read < plan.people.length) {
    const person = plan.people[done.read]!
    const { categories, hidden } = await patiently<{ categories: Schemas['BambooHRFileCategory'][]; hidden: boolean }>(() => ask('list', { person }), waiting(on, now), signal)
    if (hidden) done.hidden++
    for (const { id, name, files } of categories) {
      if (files.length && !done.categories.some((c) => c.id === id)) done.categories.push({ id, name })
      done.files.push(...files.map((f) => ({ ...f, person, category: id })))
    }
    done.read++
    on(now())
  }
  return done
}

/** Copies one file after the other. One that fails doesn't stop the others, but a refused key does.
 * What is copied is noted in the list, so that calling it again with the same list goes on. */
export async function copyAll(ask: Ask, files: Item[], on: (p: Progress) => void, signal: AbortSignal) {
  const failed: { id: string; reason: string }[] = []
  const count = (state: Item['state']) => files.filter((f) => f.state === state).length
  let done = files.length - count(undefined)
  const now = (): Progress => ({ done, of: files.length })
  on(now())
  for (const f of files) {
    if (f.state) continue
    const { person, state: _, unsure: __, ...file } = f
    const copy = async () => {
      const before = f.unsure
      f.unsure = true
      const reply = await ask('copy', { person, file })
      if (reply.reason && reply.reason !== 'down') f.unsure = before
      return before && reply.data ? { data: { copied: true } } : reply
    }
    try {
      const { copied } = await patiently<{ copied: boolean }>(copy, waiting(on, now), signal)
      f.state = copied ? 'copied' : 'known'
    } catch (e) {
      if (!(e instanceof Stopped) || e.reason === 'key' || e.reason === 'stopped') throw e
      failed.push({ id: f.id, reason: e.reason })
    }
    done++
    on(now())
  }
  return { copied: count('copied'), failed }
}
