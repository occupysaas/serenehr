# I1: Import people from files

Issue: [#37](https://github.com/occupysaas/serenehr/issues/37)

- **Area:** Moving from BambooHR
- **Size:** Large
- **Needs:** [E3](e3-custom-fields.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [I2](i2-import-bamboohr.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Import exported files: match columns, preview, report and run.
- Run again without making duplicates.

## Out of scope

- Reading another server.

## Code areas

- `internal/imports`
- `web/src/imports`

## Decisions needed

- How managers are matched when they come later in the file.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i1-import-files-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i1-import-files.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i1-import-files`. The pull request says `Closes #37`.
