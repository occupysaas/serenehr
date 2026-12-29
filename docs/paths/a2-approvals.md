# A2: Approvals

Issue: [#13](https://github.com/occupysaas/serenehr/issues/13)

- **Area:** Access and privacy
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [E6](e6-change-requests.md), [T3](t3-time-off-requests.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Approve by manager, manager's manager, person or role, with a stand-in while someone is away.
- Nobody approves their own request.

## Out of scope

- Conditions beyond any or all.

## Code areas

- `internal/approvals`

## Decisions needed

- Whether SalesCompel's approval definitions fit.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a2-approvals-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a2-approvals.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a2-approvals`. The pull request says `Closes #13`.
