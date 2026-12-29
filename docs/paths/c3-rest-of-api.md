# C3: The rest of the compatible API

Issue: [#43](https://github.com/occupysaas/serenehr/issues/43)

- **Area:** Compatible API
- **Size:** Large
- **Needs:** [E3](e3-custom-fields.md), [T3](t3-time-off-requests.md), [R1](r1-goals.md), [C2](c2-webhooks.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- The next operations, in the order that customers' programs need them.

## Out of scope

- Pay benchmarks and payroll.

## Code areas

- `internal/compat`
- `api/`

## Decisions needed

- The order, from the interviews (F2).

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-c3-rest-of-api-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-c3-rest-of-api.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `c3-rest-of-api`. The pull request says `Closes #43`.
