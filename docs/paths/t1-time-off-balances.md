# T1: Policies and balances

Issue: [#16](https://github.com/occupysaas/serenehr/issues/16)

- **Area:** Time off
- **Size:** Large
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [T3](t3-time-off-requests.md), [T4](t4-accrual.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Categories, policies and who has which.
- Balances as a list of dated entries, so that every number can be explained.

## Out of scope

- Automatic accrual (T4).

## Code areas

- `internal/timeoff`

## Decisions needed

- Hours or days, and rounding.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-t1-time-off-balances-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-t1-time-off-balances.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `t1-time-off-balances`. The pull request says `Closes #16`.
