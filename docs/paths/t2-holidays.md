# T2: Holidays and working days

Issue: [#17](https://github.com/occupysaas/serenehr/issues/17)

- **Area:** Time off
- **Size:** Small
- **Needs:** [E2](e2-employment-history.md)
- **For 0.1.0:** yes
- **Unblocks:** [T3](t3-time-off-requests.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Holiday lists by location, and the working days of a person.

## Out of scope

- Shift schedules.

## Code areas

- `internal/calendars`

## Decisions needed

- How part-time weeks are described.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-t2-holidays-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-t2-holidays.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `t2-holidays`. The pull request says `Closes #17`.
