# H7: Open way to apply for programs

Issue: [#34](https://github.com/occupysaas/serenehr/issues/34)

- **Area:** Hiring
- **Size:** Medium
- **Needs:** [H2](h2-apply.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- A documented API for sending an application, with registration, limits and an employer's choice of which programs may use it.

## Out of scope

- Finding jobs across companies.

## Code areas

- `internal/applications`
- `api/`

## Decisions needed

- How an applicant proves that they agreed.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h7-open-apply-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h7-open-apply.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h7-open-apply`. The pull request says `Closes #34`.
