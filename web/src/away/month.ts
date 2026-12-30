import type { Schemas } from '../api/client'

export type Person = Schemas['AwayPerson']
export type Holiday = Schemas['Away']['holidays'][number]
export type Day = { date: string; weekend: boolean; today: boolean; holiday?: string }

/** The days of a month such as 2026-07, with what is special about them. */
export function daysOf(month: string, holidays: Holiday[], today: string): Day[] {
  const days: Day[] = []
  for (const at = new Date(`${month}-01T00:00:00Z`); at.toISOString().startsWith(month); at.setUTCDate(at.getUTCDate() + 1)) {
    const date = at.toISOString().slice(0, 10)
    const holiday = holidays.filter((h) => h.start <= date && date <= h.end).map((h) => h.name).join(', ')
    days.push({ date, weekend: [0, 6].includes(at.getUTCDay()), today: date === today, holiday: holiday || undefined })
  }
  return days
}

/** The month before or after. */
export function next(month: string, by: 1 | -1) {
  const at = new Date(`${month}-01T00:00:00Z`)
  at.setUTCMonth(at.getUTCMonth() + by)
  return at.toISOString().slice(0, 7)
}

/** What a person has on a day: all of it, a part, or nothing. */
export function on(person: Person, date: string): 'away' | 'part' | undefined {
  const one = person.absences.find((a) => a.start <= date && date <= a.end)
  return one && (one.parts.includes(date) ? 'part' : 'away')
}
