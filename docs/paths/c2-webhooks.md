# C2: Webhooks

Issue: [#42](https://github.com/occupysaas/serenehr/issues/42)

- **Area:** Compatible API
- **Size:** Medium
- **Needs:** [E2](e2-employment-history.md), [A1](a1-roles-access.md)
- **For 0.1.0:** no
- **Unblocks:** [C3](c3-rest-of-api.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Tell other programs about changes, starting from Gidora's webhooks.
- Send only fields that the webhook's owner may see.

## Out of scope

- Building automations.

## Code areas

- `internal/webhooks`

## Decisions needed

- Which payload forms to support.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-c2-webhooks-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-c2-webhooks.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `c2-webhooks`. The pull request says `Closes #42`.
