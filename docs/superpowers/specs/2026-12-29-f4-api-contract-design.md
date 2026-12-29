# F4: API contract and mock server

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

One file, `api/openapi.json`, says what the server answers. Go and TypeScript types and a mock
server come from it, so an item's interface can be built before or beside its server part.

## Approaches

- **Write it by hand,** as Sophidora had to. Slower and less exact, and here the source is
  MIT-licensed.
- **Copy the whole description.** 397 operations and 1.7 MB, most of which we'll never have.
- **Extract the operations that we need and merge our own (chosen).** As in Gidora.

## How it fits together

- `extract.mjs` downloads the description at a recorded commit, checks its SHA-256, and takes
  the operations in `operations.json`: JSON only, without descriptions and examples.
- `merge.mjs` joins them with `own.json`. An operation that isn't built has `x-planned` with
  its item. A test fails if a route and the contract disagree.
- **Our own operations are under `/api/serenehr/1`.** Reviews, roles, approvals and the rest are
  added by their items, because their open decisions shape them.
- **The mock server** knows sign-in and some employees of a bicycle shop. It makes up every
  other answer from its schema. It refuses requests that the contract doesn't allow. It
  doesn't know who may see what.

The [decisions](../../compat/decisions.md) 4 to 7 say which operations are in, and how
addresses, sign-in and errors work.

## Checks

- Every operation is called in the mock, and its answer is compared with the contract.
- The generated files are generated again, and must not differ.
- The server's routes are compared with the operations that aren't planned.
