# I2: Import from a BambooHR account

Issue: [#38](https://github.com/occupysaas/serenehr/issues/38)

- **Area:** Moving from BambooHR
- **Size:** Large
- **Needs:** [I1](i1-import-files.md)
- **For 0.1.0:** yes
- **Unblocks:** [I3](i3-import-time-off-files.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Read with an API key that the customer makes, report first, then copy people, history and custom fields.
- Respect limits and continue after a stop.
- Never store the key after the import.

## Out of scope

- Hiring data.

## Code areas

- `internal/bamboohr`

## Decisions needed

- Which access the key needs, and how the report shows what it couldn't read.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i2-import-bamboohr-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i2-import-bamboohr.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i2-import-bamboohr`. The pull request says `Closes #38`.
