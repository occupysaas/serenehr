# O2: Signatures with SignXLine

Issue: [#36](https://github.com/occupysaas/serenehr/issues/36)

- **Area:** Onboarding
- **Size:** Large
- **Needs:** [E5](e5-employee-files.md)
- **For 0.1.0:** no
- **Unblocks:** [H5](h5-offer-to-hire.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Send a document to SignXLine and keep the signed copy in employee files.
- SignXLine is written in Rust and runs beside this product. Talk to its API, and don't copy its code.

## Out of scope

- Our own signature engine.

## Code areas

- `internal/signatures`

## Decisions needed

- What works when SignXLine isn't installed.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-o2-signatures-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-o2-signatures.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `o2-signatures`. The pull request says `Closes #36`.
