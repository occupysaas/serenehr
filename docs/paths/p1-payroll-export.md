# P1: Export for payroll

Issue: [#44](https://github.com/occupysaas/serenehr/issues/44)

- **Area:** Payroll
- **Size:** Medium
- **Needs:** [T3](t3-time-off-requests.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Changes in pay, hours off, joiners and leavers for a period, as files for a payroll provider.

## Out of scope

- Calculating pay or tax.

## Code areas

- `internal/payroll`

## Decisions needed

- The first provider, from the interviews.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-p1-payroll-export-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-p1-payroll-export.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `p1-payroll-export`. The pull request says `Closes #44`.
