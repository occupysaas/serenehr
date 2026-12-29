# H1: Job openings and careers page

Issue: [#28](https://github.com/occupysaas/serenehr/issues/28)

- **Area:** Hiring
- **Size:** Large
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** no
- **Unblocks:** [H2](h2-apply.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Openings with a hiring team, and a public page that works without scripts.
- Start from TurboJobApply's job data model.
- Close old openings automatically, and show when each was last active.

## Out of scope

- Paid job adverts.

## Code areas

- `internal/jobs`
- `web/src/careers`

## Decisions needed

- When an opening counts as old.
- Moving the TurboJobApply code: who wrote it, and its licence.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h1-jobs-careers-page-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h1-jobs-careers-page.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h1-jobs-careers-page`. The pull request says `Closes #28`.
