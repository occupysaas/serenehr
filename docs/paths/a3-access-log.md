# A3: Log of changes and sensitive views

Issue: [#14](https://github.com/occupysaas/serenehr/issues/14)

- **Area:** Access and privacy
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [A4](a4-retention.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Who changed what, and who opened pay, identity and medical fields.
- Nobody can edit the log, administrators included.

## Out of scope

- Alerts.

## Code areas

- `internal/audit`

## Decisions needed

- Which fields count as sensitive.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a3-access-log-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a3-access-log.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a3-access-log`. The pull request says `Closes #14`.
