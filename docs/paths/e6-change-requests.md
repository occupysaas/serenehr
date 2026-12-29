# E6: People update their own details

Issue: [#10](https://github.com/occupysaas/serenehr/issues/10)

- **Area:** People
- **Size:** Medium
- **Needs:** [A2](a2-approvals.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-privacy-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- People edit some fields directly and ask for others, with approval.

## Out of scope

- Pay changes.

## Code areas

- `internal/requests`
- `web/src/people`

## Decisions needed

- Which fields need approval at first.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e6-change-requests-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e6-change-requests.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e6-change-requests`. The pull request says `Closes #10`.
