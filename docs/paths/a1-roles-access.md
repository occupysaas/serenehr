# A1: Roles and access by field

Issue: [#12](https://github.com/occupysaas/serenehr/issues/12)

- **Area:** Access and privacy
- **Size:** Large
- **Needs:** [E2](e2-employment-history.md)
- **For 0.1.0:** yes
- **Unblocks:** [E4](e4-directory-org-chart.md), [E5](e5-employee-files.md), [E7](e7-reports.md), [A2](a2-approvals.md), [A3](a3-access-log.md), [T1](t1-time-off-balances.md), [R1](r1-goals.md), [R2](r2-review-cycles.md), [N1](n1-notifications.md), [H1](h1-jobs-careers-page.md), [I1](i1-import-files.md), [C2](c2-webhooks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Roles for administrators, HR, managers and employees, and custom ones.
- Access by field and by table, for yourself, your reports, all below you, a department or everyone.
- One rule that the API, lists, search, reports, email and exports all use.
- Tests with someone who isn't allowed, for every read path.

## Out of scope

- Approvals (A2).

## Code areas

- `internal/access`
- `web/src/admin`

## Decisions needed

- What a manager sees by default. Pay should not be included.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a1-roles-access-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a1-roles-access.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a1-roles-access`. The pull request says `Closes #12`.
