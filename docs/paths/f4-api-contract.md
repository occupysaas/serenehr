# F4: API contract and mock server

Issue: [#4](https://github.com/occupysaas/serenehr/issues/4)

- **Area:** Foundation
- **Size:** Large
- **Needs:** [F3](f3-skeleton-from-gidora.md)
- **For 0.1.0:** yes
- **Unblocks:** [E1](e1-employees.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Take the operations that 0.1.0 needs from `specs/public.yaml` in BambooHR's MIT-licensed Python library, with a script as in Gidora.
- Record the library commit, the source of each operation, and the MIT notice.
- Our own operations under a path of our own, for what that API lacks, such as review cycles.
- Generated Go and TypeScript types, and a mock server with made-up people.

## Out of scope

- Working endpoints.
- Copying text from the documentation site.

## Code areas

- `api/`
- `internal/api`
- `web/src/api`
- `web/mock`
- NOTICE

## Decisions needed

- Which of the 397 operations are in 0.1.0.
- How the company name in the address maps to one server.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-f4-api-contract-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-f4-api-contract.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `f4-api-contract`. The pull request says `Closes #4`.
