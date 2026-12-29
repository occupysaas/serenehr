# I4: Try a real move, and a guide

Issue: [#40](https://github.com/occupysaas/serenehr/issues/40)

- **Area:** Moving from BambooHR
- **Size:** Medium
- **Needs:** [I3](i3-import-time-off-files.md)
- **For 0.1.0:** yes
- **Notes:** maintainer-only
- **Unblocks:** [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Move one company, with its permission, and write the guide.

## Out of scope

- Putting any real data in the repository.

## Code areas

- `docs/moving-from-bamboohr.md`

## Decisions needed

- What BambooHR's API leaves out, such as finished reviews.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i4-real-import-check-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i4-real-import-check.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i4-real-import-check`. The pull request says `Closes #40`.
