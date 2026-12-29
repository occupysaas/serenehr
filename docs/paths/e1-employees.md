# E1: Employees and their fields

Issue: [#5](https://github.com/occupysaas/serenehr/issues/5)

- **Area:** People
- **Size:** Large
- **Needs:** [F4](f4-api-contract.md)
- **For 0.1.0:** yes
- **Unblocks:** [E2](e2-employment-history.md), [C1](c1-client-checks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Create, read, edit and deactivate employees, with the standard fields.
- Reads return only the fields that were asked for and that the reader may see.
- A profile page.

## Out of scope

- History by date (E2).
- Custom fields (E3).

## Code areas

- `internal/employees`
- `web/src/people`

## Decisions needed

- The standard fields.
- Whether an employee and a login are one record or two.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e1-employees-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e1-employees.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e1-employees`. The pull request says `Closes #5`.
