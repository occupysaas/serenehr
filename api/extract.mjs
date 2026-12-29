// Writes bamboohr.json: the operations that operations.json lists, taken from BambooHR's
// API description in its MIT-licensed Python library (see NOTICE). Only needed after adding
// an operation or moving to a newer commit. It downloads the file at the recorded commit.
// Descriptions and examples are left out: the contract only needs the shapes.
import { createHash } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { STATUS_CODES } from 'node:http'
import { parse } from 'yaml'

const here = (name) => new URL(name, import.meta.url)
const { commit, sha256, planned, built } = JSON.parse(readFileSync(here('operations.json'), 'utf8'))
const address = `https://raw.githubusercontent.com/BambooHR/bhr-api-python/${commit}/specs/public.yaml`
const reply = await fetch(address)
if (!reply.ok) throw new Error(`${address}: ${reply.status}`)
const text = await reply.text()
const sum = createHash('sha256').update(text).digest('hex')
if (sum !== sha256) throw new Error(`the file has changed: its SHA-256 is ${sum}`)
const doc = parse(text, { maxAliasCount: -1 })

// Keys of these objects are names, so a property called "title" stays.
const nameMaps = new Set(['properties', 'content', 'headers'])
const prose = new Set(['description', 'summary', 'example', 'examples', 'title', 'externalDocs', 'xml', 'tags', 'security', 'deprecated'])
const isNull = (s) => s?.type === 'null'
function strip(node, names = false) {
  if (Array.isArray(node)) return node.map((n) => strip(n))
  if (node === null || typeof node !== 'object') return node
  const out = {}
  for (const [key, value] of Object.entries(node)) {
    if (!names && (prose.has(key) || key.startsWith('x-'))) continue
    out[key] = strip(value, !names && nameMaps.has(key))
  }
  // "One of text and null" is shorter as a type, and makes better Go and TypeScript.
  for (const word of names ? [] : ['oneOf', 'anyOf']) {
    const rest = out[word]?.filter((s) => !isNull(s))
    if (out[word]?.length === 2 && rest.length === 1 && typeof rest[0].type === 'string') {
      const { [word]: _, ...others } = out
      const { type, enum: values, ...more } = rest[0]
      return { ...others, ...more, type: [type, 'null'], ...(values && { enum: [...values, null] }) }
    }
  }
  return out
}
const resolve = (ref) => ref.slice(2).split('/').reduce((node, key) => node[key], doc)
const inline = (node) => (node?.$ref ? resolve(node.$ref) : node)
// We only read and write JSON. Other types stay where an operation has no JSON: files.
function onlyJSON(content) {
  if (!content) return undefined
  const json = content['application/json']
  if (json) return { 'application/json': strip(json) }
  const files = Object.entries(content).filter(([type]) => !type.endsWith('/xml'))
  return files.length ? Object.fromEntries(files.map(([type, value]) => [type, strip(value)])) : undefined
}

const byId = new Map()
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) if (op.operationId) byId.set(op.operationId, { path, method, op, shared: methods.parameters })
}
const paths = {}
const wanted = [planned, built].flatMap((part) => Object.values(part).flat())
if (new Set(wanted).size !== wanted.length) throw new Error('an operation is listed twice')
for (const id of wanted.sort()) {
  const found = byId.get(id)
  if (!found) throw new Error(`no operation ${id}`)
  const { op } = found
  const parameters = [...(found.shared ?? []), ...(op.parameters ?? [])].map(inline).filter((p) => p.in !== 'header').map((p) => strip(p))
  const body = inline(op.requestBody)
  const responses = {}
  for (const [status, value] of Object.entries(op.responses)) {
    const content = status.startsWith('2') ? onlyJSON(inline(value).content) : { 'application/json': { schema: { $ref: '#/components/schemas/Error' } } }
    responses[status] = { description: STATUS_CODES[status], ...(content && { content }) }
  }
  ;(paths[found.path] ??= {})[found.method] = {
    operationId: id,
    summary: op.summary,
    'x-source': `BambooHR/bhr-api-python ${commit.slice(0, 7)} specs/public.yaml`,
    ...(parameters.length && { parameters }),
    ...(body && { requestBody: { required: !!body.required, content: onlyJSON(body.content) } }),
    responses,
  }
}
// Only the schemas that these operations reach.
const schemas = {}
function keep(node) {
  if (Array.isArray(node)) node.forEach(keep)
  else if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node)) {
      if (key !== '$ref' || typeof value !== 'string') keep(value)
      else if (value !== '#/components/schemas/Error') {
        const name = value.split('/').at(-1)
        if (!schemas[name]) keep((schemas[name] = strip(resolve(value))))
      }
    }
  }
}
keep(paths)
if ('Error' in schemas) throw new Error('their schema Error has the name of ours')
const sorted = (o) => Object.fromEntries(Object.entries(o).sort(([a], [b]) => (a < b ? -1 : 1)))
writeFileSync(here('bamboohr.json'), JSON.stringify({ paths: sorted(paths), schemas: sorted(schemas) }, null, 1) + '\n')
console.log(`${wanted.length} operations, ${Object.keys(schemas).length} schemas`)
