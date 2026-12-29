# C1: Checks with BambooHR's own libraries

Issue: [#41](https://github.com/occupysaas/serenehr/issues/41)

- **Area:** Compatible API
- **Size:** Medium
- **Needs:** [E1](e1-employees.md)
- **For 0.1.0:** yes
- **Unblocks:** [L3](l3-first-release.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Run the official Python and PHP libraries, unmodified, against this server in CI.

## Out of scope

- Paid connectors.

## Code areas

- `compat/clients`

## Decisions needed

- How the libraries are pointed at another server.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-c1-client-checks-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-c1-client-checks.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `c1-client-checks`. The pull request says `Closes #41`.
