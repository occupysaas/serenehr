# I3: Import time off and files

Issue: [#39](https://github.com/occupysaas/serenehr/issues/39)

- **Area:** Moving from BambooHR
- **Size:** Medium
- **Needs:** [I2](i2-import-bamboohr.md), [T3](t3-time-off-requests.md)
- **For 0.1.0:** yes
- **Unblocks:** [I4](i4-real-import-check.md), [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Balances, past requests, holidays and files with their categories.

## Out of scope

- Recalculating old accruals.

## Code areas

- `internal/bamboohr`

## Decisions needed

- How the opening balance is explained.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i3-import-time-off-files-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i3-import-time-off-files.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i3-import-time-off-files`. The pull request says `Closes #39`.
