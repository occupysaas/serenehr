import type { Schemas } from '../../api/client'

export type Report = Schemas['AwayImportReport']
export type Choices = Schemas['AwayImportChoices']
export type Result = Schemas['AwayImportResult']
export type Policy = Report['policies'][number]
type Ours = Report['ours']

/** What to read. */
export interface Wanted { timeOff: boolean; holidays: boolean; notes: boolean }

/** Our policies that one of BambooHR's can become. Either both have a limit or neither. */
export const fitting = (p: Policy, kind: string | undefined, ours: Ours) => ours.policies.filter((o) => o.type === kind && (o.kind === 'discretionary') === (p.kind === 'discretionary'))

/** What a policy can become that isn't here yet, or nothing. */
export const fresh = (p: Policy, ours: Ours) => (!ours.canAdd ? '' : p.kind === 'accruing' ? 'keep' : 'new')

/** Whether time is earned with what was chosen. */
export const earns = (to: string | undefined, ours: Ours) => ours.policies.some((o) => o.id === to && o.kind === 'accruing')

/** Another category has other policies, so an answer that isn't possible anymore goes back to the proposal. */
export function settle(choices: Choices, report: Report): Choices {
  const policies = { ...choices.policies }
  for (const p of report.policies) {
    const now = policies[p.id] ?? { to: '', earning: '' }
    const kind = choices.types[p.type]
    const possible = [...fitting(p, kind, report.ours).map((o) => o.id), fresh(p, report.ours)]
    if (!now.to || !possible.includes(now.to)) policies[p.id] = { ...now, to: kind && p.kind !== 'accruing' ? fresh(p, report.ours) : '' }
  }
  return { ...choices, policies }
}

/** The day after one. */
export function after(day: string) {
  const at = new Date(`${day}T00:00:00Z`)
  at.setUTCDate(at.getUTCDate() + 1)
  return at.toISOString().slice(0, 10)
}

type Person = Result['people'][number]
export const changes = (p: Person) => p.requests.some((q) => q.what !== 'leftOut') || p.categories.some((c) => c.given || c.added !== '')
export const problems = (p: Person) => p.requests.some((q) => q.problem) || p.categories.some((c) => c.problem)
