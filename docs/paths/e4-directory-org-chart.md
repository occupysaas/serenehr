# E4: Directory, org chart and photos

Issue: [#8](https://github.com/occupysaas/serenehr/issues/8)

- **Area:** People
- **Size:** Medium
- **Needs:** [E2](e2-employment-history.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Search people, see who reports to whom, and show photos.
- An org chart that works by keyboard and on a phone.

## Out of scope

- Planning a reorganization.

## Code areas

- `web/src/directory`

## Decisions needed

- What everyone may see about everyone.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e4-directory-org-chart-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e4-directory-org-chart.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e4-directory-org-chart`. The pull request says `Closes #8`.
