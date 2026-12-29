import { api } from '../api/client'
import type { Search } from '../ui/search'

/** Finds employees by name, for SearchInput. The value is the id. */
export const findPeople: Search = async (text, signal) => {
  const { data } = await api.GET('/api/v1/employees', {
    params: { query: { fields: ['displayName'], sort: 'displayName', page: { limit: 20 }, filter: { status: 'active', ...(text && { displayName: text }) } } },
    signal,
  })
  if (!data) throw new Error()
  return { options: data.data.map((p) => ({ value: p.employeeId, label: p.displayName ?? '', name: p.displayName ?? '' })), more: !!data.meta.page.nextCursor }
}
