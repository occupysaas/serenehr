# E5: Employee files

Issue: [#9](https://github.com/occupysaas/serenehr/issues/9)

- **Area:** People
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [A4](a4-retention.md), [O2](o2-signatures.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Files in categories, each with its own access.
- A separate place for medical files that ordinary HR access doesn't open.

## Out of scope

- Signing (O2).

## Code areas

- `internal/files`
- `web/src/files`

## Decisions needed

- The first categories.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e5-employee-files-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e5-employee-files.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e5-employee-files`. The pull request says `Closes #9`.
