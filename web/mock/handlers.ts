// What the mock server knows by itself. Types come from the contract. Every other
// operation gets an answer made from its schema, in sample.ts.
import type { OperationId, Reply, RequestBody } from './contract.ts'
import { ada, type Person, type State } from './data.ts'
import { ApiError, notFound } from './errors.ts'

export interface Context<Id extends OperationId> {
  state: State
  params: Record<string, string>
  query: URLSearchParams
  body: RequestBody<Id>
}
type Handlers = { [Id in OperationId]?: (c: Context<Id>) => Reply<Id> | Response }
const gone = (to: string) => new Response(null, { status: 303, headers: { Location: to } })
const find = (state: State, id: string | undefined): Person => {
  // Id 0 is whoever asks.
  const found = state.people.find((p) => (id === '0' ? p.workEmail === state.user?.email : p.id === id))
  if (!found) throw notFound()
  return found
}
const texts = (body: object) => Object.fromEntries(Object.entries(body).map(([name, value]) => [name, value === null ? null : String(value)]))

export const handlers: Handlers = {
  health: () => ({ status: 'ok' }),
  getSession: ({ state }) => ({ user: state.user }),
  signIn: ({ state, body }) => {
    if (body.email !== ada.email || body.password === 'wrong') throw new ApiError(401, 'The email address or password is wrong.')
    return { user: (state.user = ada) }
  },
  signOut: ({ state }) => {
    state.user = null
    return { url: '' }
  },
  listTokens: ({ state }) => ({ tokens: state.tokens }),
  createToken: ({ state, body }) => {
    const token = { id: String(state.nextId++), name: body.name, created: new Date().toISOString(), lastUsed: null }
    state.tokens.push(token)
    return { ...token, token: `serenehr_${token.id}` }
  },
  deleteToken: ({ state, params }) => {
    if (!state.tokens.some((t) => t.id === params.id)) throw notFound()
    state.tokens = state.tokens.filter((t) => t.id !== params.id)
    return undefined
  },
  getSignIn: () => ({ singleSignOn: false, name: '' }),
  startSingleSignOn: () => gone('/sign-in'),
  finishSingleSignOn: () => gone('/'),
  signedOut: () => gone('/sign-in'),

  'get-employee': ({ state, params, query }) => {
    const person = find(state, params.id)
    const wanted = (query.get('fields') ?? '').split(',').filter(Boolean)
    return { ...Object.fromEntries(wanted.filter((name) => name in person).map((name) => [name, person[name]])), id: person.id }
  },
  'create-employee': ({ state, body }) => {
    const person = { ...texts(body), id: String(state.nextId++), status: 'Active' } as Person
    state.people.push(person)
    return { id: person.id }
  },
  'update-employee': ({ state, params, body }) => {
    const person = Object.assign(find(state, params.id), texts(body))
    return { id: person.id }
  },
  'get-employees-directory': ({ state }) => ({
    fields: ['displayName', 'jobTitle', 'department', 'workEmail'].map((id) => ({ id, type: 'text', name: id })),
    employees: state.people.map(({ id, displayName, jobTitle, department, workEmail }) => ({ id, displayName: displayName ?? null, jobTitle: jobTitle ?? null, department: department ?? null, workEmail: workEmail ?? null })),
  }),
}
