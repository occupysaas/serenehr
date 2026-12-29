# N1: Notifications and email

Issue: [#27](https://github.com/occupysaas/serenehr/issues/27)

- **Area:** Notifications
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [R2](r2-review-cycles.md), [H3](h3-pipeline.md), [O1](o1-checklists.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Requests, approvals, reminders and deadlines in the app and by email.
- Emails say that something is waiting and never contain pay, medical or review text.

## Out of scope

- Chat programs.

## Code areas

- `internal/notifications`

## Decisions needed

- How often to remind.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-n1-notifications-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-n1-notifications.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `n1-notifications`. The pull request says `Closes #27`.
