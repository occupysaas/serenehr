// Writes openapi.json, the whole contract: own.json, which is written by hand, and
// bamboohr.json from extract.mjs. An operation that isn't built yet has `x-planned` with
// its roadmap item. Whoever builds it moves it to `built` in operations.json, or takes
// `x-planned` out of own.json, and adds the route.
import { readFileSync, writeFileSync } from 'node:fs'

const read = (name) => JSON.parse(readFileSync(new URL(name, import.meta.url), 'utf8'))
const [own, theirs, { planned, built }] = ['own.json', 'bamboohr.json', 'operations.json'].map(read)
const item = new Map(Object.entries(planned).flatMap(([name, ids]) => ids.map((id) => [id, name])))
const listed = new Set([...item.keys(), ...Object.values(built).flat()])
let count = 0
for (const [path, methods] of Object.entries(theirs.paths)) {
  if (own.paths[path]) throw new Error(`${path} is also in own.json`)
  own.paths[path] = {}
  for (const [method, op] of Object.entries(methods)) {
    if (!listed.has(op.operationId)) throw new Error(`${op.operationId} isn't in operations.json: run extract.mjs`)
    own.paths[path][method] = item.has(op.operationId) ? { ...op, 'x-planned': item.get(op.operationId) } : op
    count++
  }
}
if (count !== listed.size) throw new Error('operations.json has more operations: run extract.mjs')
for (const [name, schema] of Object.entries(theirs.schemas)) {
  if (own.components.schemas[name]) throw new Error(`the schema ${name} is also in own.json`)
  own.components.schemas[name] = schema
}
writeFileSync(new URL('openapi.json', import.meta.url), JSON.stringify(own, null, 2) + '\n')
console.log(`${Object.keys(own.paths).length} paths, ${count} operations of BambooHR's API`)
