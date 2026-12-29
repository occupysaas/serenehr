# T4: Accrual and carry-over

Issue: [#19](https://github.com/occupysaas/serenehr/issues/19)

- **Area:** Time off
- **Size:** Large
- **Needs:** [T1](t1-time-off-balances.md)
- **For 0.1.0:** yes
- **Unblocks:** [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Accrue by period, hours or years of service, with limits, waiting time and carry-over.
- Run again for the same day without adding twice.
- A worked example beside every policy.

## Out of scope

- Checking a policy against state law.

## Code areas

- `internal/timeoff`

## Decisions needed

- How a changed policy treats what was already earned.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-t4-accrual-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-t4-accrual.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `t4-accrual`. The pull request says `Closes #19`.
