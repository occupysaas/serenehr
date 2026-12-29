import Ajv from 'ajv/dist/2020.js'
import addFormats from 'ajv-formats'
import contract from '../../api/openapi.json' with { type: 'json' }
import { operationList, type Operation, type OperationId, type Parameter } from './contract.ts'
import { seed } from './data.ts'
import { ApiError } from './errors.ts'
import { handlers, type Context } from './handlers.ts'
import { sample, type Schema } from './sample.ts'

export const ajv = new Ajv({ strict: false, allErrors: true, coerceTypes: false })
addFormats(ajv)
ajv.addSchema(contract, 'contract')
export const pointer = (...parts: string[]) => 'contract#' + parts.map((p) => '/' + encodeURIComponent(p.replaceAll('~', '~0').replaceAll('/', '~1'))).join('')

type Content = Record<string, { schema?: Schema }>
type Described = { requestBody?: { required?: boolean; content?: Content }; responses: Record<string, { content?: Content }> }
export const described = (o: Operation) => (contract.paths as unknown as Record<string, Record<string, Described>>)[o.path]![o.method.toLowerCase()]!

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const failure = (status: number, message: string, fields?: Record<string, string>) => json(status, { error: { message, ...(fields && { fields }) } })
const open = new Set<OperationId>(['health', 'getSession', 'signIn', 'signOut', 'getSignIn', 'startSingleSignOn', 'finishSingleSignOn', 'signedOut'])

/** What the contract says about a request, checked before any handler runs. */
function check(operation: Operation, query: URLSearchParams, params: Record<string, string>, body: unknown) {
  const fields: Record<string, string> = {}
  operation.parameters.forEach((p: Parameter & { style?: string }, index) => {
    if (p.style === 'deepObject') return // page[limit]=5: only the server checks these
    const sent = p.in === 'path' ? params[p.name] : query.get(p.name)
    if (sent === null || sent === undefined) {
      if (p.required) fields[p.name] = 'It is missing.'
      return
    }
    const { type } = p.schema as { type?: string }
    const value = type === 'array' ? query.getAll(p.name).flatMap((v) => v.split(',')) : type === 'integer' ? (/^-?\d+$/.test(sent) ? Number(sent) : sent) : type === 'boolean' ? ({ true: true, false: false } as Record<string, boolean>)[sent] : sent
    if (!ajv.validate({ $ref: pointer('paths', operation.path, operation.method.toLowerCase(), 'parameters', String(index), 'schema') }, value)) fields[p.name] = `It ${ajv.errors![0]!.message}.`
  })
  if (body !== undefined && !ajv.validate({ $ref: pointer('paths', operation.path, operation.method.toLowerCase(), 'requestBody', 'content', 'application/json', 'schema') }, body)) {
    for (const e of ajv.errors!) fields[e.instancePath.split('/')[1] || String(e.params.missingProperty ?? 'body')] = `It ${e.message}.`
  }
  if (Object.keys(fields).length > 0) throw new ApiError(400, 'Some fields need another value.', fields)
}

/** A mock of the whole API contract, with its own copy of the made-up data. */
export function createMockServer() {
  const state = seed()
  return async function handle(request: Request): Promise<Response> {
    const url = new URL(request.url)
    const matching = operationList.filter((o) => o.pattern.test(url.pathname))
    const operation = matching.find((o) => o.method === request.method)
    if (!operation) return matching.length > 0 ? failure(405, 'This method is not allowed here.') : failure(404, 'There is nothing at this address.')
    if (!state.user && !open.has(operation.id)) return failure(401, 'Sign in, or send an API token that works.')
    const found = operation.pattern.exec(url.pathname)!.slice(1).map(decodeURIComponent)
    const params = Object.fromEntries(operation.names.map((name, i) => [name, found[i]!]))
    try {
      const { requestBody, responses } = described(operation)
      let body: unknown
      if (requestBody?.content?.['application/json']) {
        const text = await request.text()
        try {
          body = text ? JSON.parse(text) : undefined
        } catch {
          return failure(400, 'The request body is not valid JSON for this operation.')
        }
        if (requestBody.required && body === undefined) return failure(400, 'The request body is not valid JSON for this operation.')
      }
      check(operation, url.searchParams, params, body)
      const handler = handlers[operation.id] as ((c: Context<OperationId>) => unknown) | undefined
      if (handler) {
        const reply = handler({ state, params, query: url.searchParams, body } as Context<OperationId>)
        if (reply instanceof Response) return reply
        return operation.status === 204 ? new Response(null, { status: 204 }) : json(operation.status, reply)
      }
      const content = responses[operation.status]?.content
      if (!content) return new Response(null, { status: operation.status })
      if (content['application/json']) return json(operation.status, sample(content['application/json'].schema ?? { type: 'object' }))
      const type = Object.keys(content)[0]!
      return new Response('made up', { status: operation.status, headers: { 'Content-Type': type.includes('*') ? 'application/octet-stream' : type } })
    } catch (error) {
      if (error instanceof ApiError) return failure(error.status, error.message, error.fields)
      throw error
    }
  }
}
