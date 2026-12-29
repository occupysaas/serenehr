# T5: Who is away

Issue: [#20](https://github.com/occupysaas/serenehr/issues/20)

- **Area:** Time off
- **Size:** Medium
- **Needs:** [T3](t3-time-off-requests.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- A calendar for a team, and a private calendar feed.
- Others see that someone is away, never why.

## Out of scope

- Writing into other calendars.

## Code areas

- `web/src/timeoff`

## Decisions needed

- Who sees which teams.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-t5-whos-out-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-t5-whos-out.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `t5-whos-out`. The pull request says `Closes #20`.
