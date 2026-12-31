import type { Schemas } from '../api/client'

type Status = Schemas['JobStatus']
/** Message keys. The API's own names have spaces. */
export const statusKey: Record<Status, string> = { Draft: 'draft', Open: 'open', 'On Hold': 'onHold', Filled: 'filled', Canceled: 'canceled', Deleted: 'deleted' }
export const statuses = Object.keys(statusKey) as Status[]
export const places: Schemas['JobPlace'][] = ['onSite', 'hybrid', 'remote']
export const experienceKey: Record<string, string> = {
  'Entry-level': 'entry', 'Mid-level': 'mid', Experienced: 'experienced', 'Manager/Supervisor': 'manager',
  'Senior Manager/Supervisor': 'seniorManager', Executive: 'executive', 'Senior Executive': 'seniorExecutive',
}
