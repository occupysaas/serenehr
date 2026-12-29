// @vitest-environment node
import { beforeEach, describe, expect, it } from 'vitest'
import { operationList, type OperationId } from './contract.ts'
import { ada } from './data.ts'
import { sample, type Schema } from './sample.ts'
import { ajv, createMockServer, described, pointer } from './server.ts'

let handle: ReturnType<typeof createMockServer>
beforeEach(() => {
  handle = createMockServer()
})
async function call(method: string, path: string, body?: unknown) {
  const response = await handle(new Request(`http://localhost${path}`, { method, ...(body !== undefined && { body: JSON.stringify(body) }) }))
  const text = await response.text()
  const type = response.headers.get('Content-Type')
  return { status: response.status, type, body: text && type === 'application/json' ? JSON.parse(text) : text }
}

const own = '/api/serenehr/1'
const v1 = '/api/v1'
/** Requests that the contract alone can't make up. */
const examples: Partial<Record<OperationId, { body?: unknown; before?: [string, string, unknown] }>> = {
  signIn: { body: { email: ada.email, password: 'correct horse' } },
  listTokens: { before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  deleteToken: { before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  'create-employee': { body: { firstName: 'Ines', lastName: 'Costa' } },
}
const redirects = new Set<OperationId>(['startSingleSignOn', 'finishSingleSignOn', 'signedOut'])

describe('every operation answers as the contract says', () => {
  it.each(operationList.filter((o) => !redirects.has(o.id)))('$id', async (operation) => {
    const { id, method, path, parameters, status } = operation
    const example = examples[id]
    if (example?.before) await call(...example.before)
    const value = (p: (typeof parameters)[number]) => String(sample(p.schema as Schema))
    const address = path.replace(/\{(\w+)\}/g, (_, name) => (id === 'deleteToken' ? '1000' : value(parameters.find((p) => p.name === name)!)))
    const query = new URLSearchParams(parameters.filter((p) => p.in === 'query' && p.required).map((p) => [p.name, value(p)]))
    const wanted = described(operation).requestBody?.content?.['application/json']?.schema
    const reply = await call(method, `${address}?${query}`, example?.body ?? (wanted && sample(wanted)))
    expect([reply.status, reply.body]).toEqual([status, expect.anything()])
    if (reply.type !== 'application/json') return
    if (!described(operation).responses[status]?.content?.['application/json']?.schema) return
    const validate = ajv.compile({ $ref: pointer('paths', path, method.toLowerCase(), 'responses', String(status), 'content', 'application/json', 'schema') })
    validate(reply.body)
    expect(validate.errors ?? []).toEqual([])
  })
})

it('gives only the fields that were asked for, and knows who asks', async () => {
  expect((await call('GET', `${v1}/employees/2`)).body).toEqual({ id: '2' })
  expect((await call('GET', `${v1}/employees/0?fields=firstName,nothing`)).body).toEqual({ id: '1', firstName: 'Ada' })
  // The directory isn't taken for an employee called "directory".
  expect((await call('GET', `${v1}/employees/directory`)).body.employees).toHaveLength(5)
})

it('keeps what was written', async () => {
  const { status, body } = await call('POST', `${v1}/employees`, { firstName: 'Ines', lastName: 'Costa' })
  expect(status).toBe(201)
  await call('POST', `${v1}/employees/${body.id}`, { lastName: 'Silva' })
  expect((await call('GET', `${v1}/employees/${body.id}?fields=firstName,lastName`)).body).toEqual({ id: body.id, firstName: 'Ines', lastName: 'Silva' })
})

it('refuses what the contract does not allow', async () => {
  for (const [method, path, body, status] of [
    ['GET', `${v1}/employees/999`, undefined, 404],
    ['GET', `${v1}/nothing`, undefined, 404],
    ['PATCH', `${v1}/employees`, undefined, 405],
    ['POST', `${v1}/employees`, undefined, 400],
    ['POST', `${v1}/employees`, { firstName: 'Ines' }, 400],
    ['GET', `${v1}/employees/changed`, undefined, 400],
    ['GET', `${v1}/employees/changed?since=yesterday`, undefined, 400],
  ] as const) {
    const reply = await call(method, path, body)
    expect([method, path, reply.status]).toEqual([method, path, status])
    expect(reply.body.error.message).toBeTruthy()
  }
})

it('needs someone who is signed in', async () => {
  await call('DELETE', `${own}/session`)
  expect((await call('GET', `${v1}/employees/1`)).status).toBe(401)
  expect((await call('GET', `${own}/session`)).body).toEqual({ user: null })
})
