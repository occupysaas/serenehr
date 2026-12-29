# A4: Keeping and deleting records

Issue: [#15](https://github.com/occupysaas/serenehr/issues/15)

- **Area:** Access and privacy
- **Size:** Large
- **Needs:** [A3](a3-access-log.md), [E5](e5-employee-files.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Rules for how long each kind of record is kept, with US defaults that an administrator confirms.
- A hold that stops deletion during a legal claim.
- Export and delete one person's data, backups explained.

## Out of scope

- Legal advice.

## Code areas

- `internal/retention`
- `docs/`

## Decisions needed

- The defaults, checked against government sources.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a4-retention-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a4-retention.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a4-retention`. The pull request says `Closes #15`.
