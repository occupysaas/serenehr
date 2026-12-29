# R1: Goals

Issue: [#21](https://github.com/occupysaas/serenehr/issues/21)

- **Area:** Reviews
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [C3](c3-rest-of-api.md), [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Goals with progress, milestones, comments and sharing, on the compatible API.

## Out of scope

- Company-wide goal trees.

## Code areas

- `internal/goals`
- `web/src/goals`

## Decisions needed

- Who may set a goal for whom.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r1-goals-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r1-goals.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r1-goals`. The pull request says `Closes #21`.
