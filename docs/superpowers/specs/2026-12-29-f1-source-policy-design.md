# F1: Source policy and project rules

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Decisions

- **BambooHR's documentation is a permitted source for reading,** beside its MIT-licensed
  libraries. Nothing from it is copied. [CLEAN_ROOM.md](../../../CLEAN_ROOM.md) already says so.
- **Only the maintainer observes an account,** also as CLEAN_ROOM.md says. No item so far needs it.
- **Tests run locally until the first dozen or so items have merged,** as the maintainer asked.
  The CI workflow starts by hand until then.
- **Issues follow SignXLine and voting follows SalesCompel.** Every item is a `path` issue with a
  `track:` label. The 14 items after 0.1.0 also have `roadmap-vote`, and a 👍 is a vote.
  Items for 0.1.0 have no vote, because their order comes from what they need.

## Copied

AGENTS.md, CONTRIBUTING.md, SECURITY.md, NOTICE, LICENSE and the pull request template are
adapted from Sophidora at `16e87c1`. The feature request form is adapted from SalesCompel at `122bceb2`.
