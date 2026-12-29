# E2: Job, pay and status history

Issue: [#6](https://github.com/occupysaas/serenehr/issues/6)

- **Area:** People
- **Size:** Large
- **Needs:** [E1](e1-employees.md)
- **For 0.1.0:** yes
- **Unblocks:** [E3](e3-custom-fields.md), [E4](e4-directory-org-chart.md), [E7](e7-reports.md), [A1](a1-roles-access.md), [T2](t2-holidays.md), [C2](c2-webhooks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Rows with a start date for job, manager, department, location, pay and employment status.
- What was true on any day, including changes dated in the future.
- Correct an old row without losing what it said.

## Out of scope

- Pay runs.

## Code areas

- `internal/history`
- `web/src/people`

## Decisions needed

- When a future change takes effect across time zones.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e2-employment-history-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e2-employment-history.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e2-employment-history`. The pull request says `Closes #6`.
