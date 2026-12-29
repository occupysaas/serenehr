import type { Schemas } from '../api/client'

export type Person = Schemas['DirectoryPerson']
/** People with who reports to them. Someone whose manager isn't in the list is at the top. */
export interface Chart { top: Person[]; reports: Map<string, Person[]>; manager: Map<string, string> }

export function chartOf(people: readonly Person[]): Chart {
  const known = new Set(people.map((p) => p.id))
  const reports = new Map<string, Person[]>()
  const manager = new Map<string, string>()
  for (const p of people) {
    if (!p.managerId || !known.has(p.managerId) || p.managerId === p.id) continue
    manager.set(p.id, p.managerId)
    reports.set(p.managerId, [...(reports.get(p.managerId) ?? []), p])
  }
  const top = people.filter((p) => !manager.has(p.id))
  // People who report to each other in a circle would be nowhere. The first is at the top.
  const seen = new Set<string>()
  const visit = (start: Person) => {
    const next = [start]
    for (let p = next.pop(); p; p = next.pop()) {
      if (seen.has(p.id)) continue
      seen.add(p.id)
      next.push(...(reports.get(p.id) ?? []))
    }
  }
  top.forEach(visit)
  for (const p of people) {
    if (seen.has(p.id)) continue
    const above = manager.get(p.id)!
    reports.set(above, reports.get(above)!.filter((r) => r.id !== p.id))
    manager.delete(p.id)
    top.push(p)
    visit(p)
  }
  return { top, reports, manager }
}

/** Everyone above a person, the nearest first. */
export function above(chart: Chart, id: string) {
  const all: string[] = []
  for (let next = chart.manager.get(id); next; next = chart.manager.get(next)) all.push(next)
  return all
}
