# E3: Custom fields and tables

Issue: [#7](https://github.com/occupysaas/serenehr/issues/7)

- **Area:** People
- **Size:** Large
- **Needs:** [E2](e2-employment-history.md)
- **For 0.1.0:** yes
- **Unblocks:** [I1](i1-import-files.md), [C3](c3-rest-of-api.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Administrators add fields, choices and tables without code.
- They work in the API, reports, access rules and import.

## Out of scope

- Formulas.

## Code areas

- `internal/fields`
- `web/src/admin`

## Decisions needed

- Whether SalesCompel's custom objects or Gidora's custom fields fit better.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e3-custom-fields-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e3-custom-fields.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e3-custom-fields`. The pull request says `Closes #7`.
