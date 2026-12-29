# O1: Joining and leaving checklists

Issue: [#35](https://github.com/occupysaas/serenehr/issues/35)

- **Area:** Onboarding
- **Size:** Medium
- **Needs:** [N1](n1-notifications.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Task lists with owners and dates counted from the first or last day.

## Out of scope

- Buying equipment.

## Code areas

- `internal/checklists`
- `web/src/onboarding`

## Decisions needed

- The first templates.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-o1-checklists-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-o1-checklists.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `o1-checklists`. The pull request says `Closes #35`.
