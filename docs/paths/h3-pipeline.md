# H3: Hiring pipeline

Issue: [#30](https://github.com/occupysaas/serenehr/issues/30)

- **Area:** Hiring
- **Size:** Large
- **Needs:** [H2](h2-apply.md), [N1](n1-notifications.md)
- **For 0.1.0:** no
- **Unblocks:** [H4](h4-interviews-scorecards.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Stages, notes, email to applicants, and search, on the compatible API.
- Only the hiring team sees an applicant.
- Notes, stages and emails about applicants go with the application when it is deleted: add their tables to `internal/retention`.

## Out of scope

- Finding candidates elsewhere.

## Code areas

- `internal/applications`
- `web/src/hiring`

## Decisions needed

- The default stages.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h3-pipeline-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h3-pipeline.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h3-pipeline`. The pull request says `Closes #30`.
