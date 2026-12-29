// The made-up data that the mock server starts with: the people of a bicycle shop.
import type { components } from '../src/api/schema'

type Schemas = components['schemas']
export type Person = { id: string } & Record<string, string | null>

export const ada: Schemas['User'] = { id: '0197f0a0000070008000000000000001', email: 'ada@example.com', name: 'Ada Bello', administrator: true }

const person = (id: number, firstName: string, lastName: string, jobTitle: string, department: string, supervisorId: string | null, hireDate: string): Person => ({
  id: String(id), employeeNumber: String(id), firstName, lastName, displayName: `${firstName} ${lastName}`, jobTitle, department, supervisorId, hireDate,
  workEmail: `${firstName.toLowerCase()}@example.com`, status: 'Active', location: 'Portland',
})
const people = () => [
  person(1, 'Ada', 'Bello', 'Owner', 'Office', null, '2016-03-01'),
  person(2, 'Mei', 'Tanaka', 'Workshop lead', 'Workshop', '1', '2018-06-11'),
  person(3, 'Jonas', 'Weber', 'Mechanic', 'Workshop', '2', '2021-02-15'),
  person(4, 'Noa', 'Levi', 'Mechanic', 'Workshop', '2', '2024-09-03'),
  person(5, 'Rosa', 'Almeida', 'Sales associate', 'Shop', '1', '2022-04-19'),
]
export const seed = () => ({ user: ada as Schemas['User'] | null, tokens: [] as Schemas['Token'][], people: people(), nextId: 1000 })
export type State = ReturnType<typeof seed>
