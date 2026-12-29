# F3: Server and app skeleton

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Start SereneHR, sign in and see an empty app, on a foundation that later items build on.

## Approaches

- **Copy Gidora and trim it.** Repeats what Servidora and Sophidora already did.
- **Copy Sophidora as it is now and delete the wiki.** Its later security fixes come along, but
  so do 40 tables and the editor.
- **Copy Sophidora's skeleton, then its later fixes to shared code (chosen).** One fresh
  migration. The later form components, paging and request reading come along,
  because every item here needs them.

[NOTICE](../../../NOTICE) records the commits.

## Which packages come across

| Now | Waits for |
|---|---|
| `internal/store`, `internal/auth`, `internal/mail`, `internal/server`, `internal/httpapi` | |
| `web/`: theme, dialogs, tabs, forms, pickers, pagers, sign-in, five languages | |
| CI jobs, started by hand for now | |
| | Files: E5 |
| | Groups and roles: A1 |
| | Notifications: N1 |
| | Releases: L1 |

## Checks

The copied tests: sessions, tokens, requests from other sites, limits on wrong passwords and
forged provider answers; browser tests on a desktop and a phone in English, German and Hebrew;
and the image, built, started with `compose.yaml`, signed in to and restarted.
