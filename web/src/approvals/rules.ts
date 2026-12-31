import type { Schemas } from '../api/client'
import type { Choice } from '../ui/search'

type Approver = Schemas['Approver']
type T = (key: string, named?: Record<string, unknown>) => string

const value = (a: Approver) => `${a.kind}:${a.id}`
/** The approver that a choice stands for. */
export function approver(chosen: string): Approver {
  const [kind, id] = chosen.split(':')
  return { kind: kind as Approver['kind'], id: id! }
}
export const values = (approvers: Approver[]) => approvers.map(value)

/** Everyone who can approve, for a SearchInput. */
export const choices = (t: T, data: Schemas['ApprovalRules']): Choice[] => [
  { value: 'manager:', label: t('approvals.manager') },
  { value: 'managersManager:', label: t('approvals.managersManager') },
  ...data.roles.map((r) => ({ value: `role:${r.id}`, label: t('approvals.role', { name: r.name }) })),
  ...data.people.map((p) => ({ value: `person:${p.id}`, label: p.name })),
]
/** An account that can't sign in anymore isn't among the choices. */
export const approverName = (t: T, options: Choice[], a: Approver) => options.find((o) => o.value === value(a))?.label ?? t('approvals.gone')
