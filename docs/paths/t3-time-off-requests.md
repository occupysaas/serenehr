# T3: Requests and approval

Issue: [#18](https://github.com/occupysaas/serenehr/issues/18)

- **Area:** Time off
- **Size:** Large
- **Needs:** [T1](t1-time-off-balances.md), [T2](t2-holidays.md), [A2](a2-approvals.md)
- **For 0.1.0:** yes
- **Unblocks:** [T5](t5-whos-out.md), [I3](i3-import-time-off-files.md), [C3](c3-rest-of-api.md), [P1](p1-payroll-export.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Ask, approve, refuse and cancel, with the balance that would remain.
- Requests that cross holidays, year ends and policy changes.

## Out of scope

- Medical leave cases.

## Code areas

- `internal/timeoff`
- `web/src/timeoff`

## Decisions needed

- Whether a balance may go below zero.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-t3-time-off-requests-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-t3-time-off-requests.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `t3-time-off-requests`. The pull request says `Closes #18`.
