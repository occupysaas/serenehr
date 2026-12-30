# E6 People Update Their Own Details Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** People change some of their own details at once and ask for others, which HR approves.

**Architecture:** "Ask to change" is a third level in roles, between seeing and changing, only for one's own record. A new package `internal/requests` saves both kinds in one transaction and keeps what was asked for beside an approval of the kind `details`. Its state and answers stay in the tables of A2.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new packages.

**Spec:** [2026-12-30-e6-change-requests-design.md](../specs/2026-12-30-e6-change-requests-design.md)

## Global Constraints

- `ask` is only valid with the scope `self`, a named field (not `*`), and a field that is written and has no history (`Field.Askable`).
- `POST /api/v1/employees/{id}` answers 403 for a field that the caller may only ask for, and saves nothing.
- Each person has at most one request that waits. It is answered as a whole.
- Asking again while one waits makes one new request with the fields of both, and the old one is cancelled. The profile has a form for each group, and whoever marries changes three of them. An approver who looks at the old one gets 409.
- At first the role HR approves. An approver learns only the fields asked for.
- The log has the names of fields and never their values. Values asked for are only in `change_requests`.
- Every change locks the employee first and the approval after that.
- Each operation is tested with someone who isn't allowed. No test measures time.
- Interface texts in en, de, fr, pt-BR and he. The new migration is `0013`.
- **Locally run only the tests that a step names, one command at a time. The whole suite runs in GitHub Actions at the end.**
- Commits are signed off.

## Review Focus

1. HR approves while the person adds something to the request: either the old one is approved and the new one asks only for the rest, or HR gets 409. Never is something approved that HR didn't see (Task 2).
2. The company took a field away from "Employees" before the update: it stays away (Task 1).
3. An approver without access to the person: no name of another field, no value, and nothing after they decided (Task 2).
4. Someone asks for the value that already counts, or goes back to it while a request waits: that field leaves the request, and an empty request ends (Task 2).
5. A value that someone else took in the meantime, such as a work email address: approving says so and the request still waits (Task 2).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0013_change_requests.sql` | The level, the first fields, the rule, `change_requests` with its log trigger |
| `internal/access/access.go`, `roles.go`, `internal/fields/fields.go` | `Ask`, `Askable` |
| `internal/employees/employees.go` | `Set`, a profile that says what can be asked for |
| `internal/requests/requests.go`, `decisions.go` | Saving, asking, reading, deciding |
| `internal/approvals/approvals.go`, `settings.go` | The kind `details`, one count of all that waits |
| `internal/server/details_test.go` | Tests with a server |
| `web/src/people/*`, `web/src/approvals/*`, `web/src/admin/RoleDialog.vue` | The interface |
| `web/e2e/details.spec.ts` | Browser tests |

## Tasks

### Task 1: The level "ask"

**Produces:** `access.Ask` between `View` and `Edit`; `func (f *Field) Askable() bool`; `ProfileField.asks`; `RoleField.askable`.

- [x] **Step 1: Failing tests** in `details_test.go`:
  - `TestAskLevel`: with the first roles, Mei's own profile has `mobilePhone` editable, `lastName` with `asks` and not editable, `workEmail` with neither. Omar sees no `asks` in Mei's profile. `POST /api/v1/employees/{mei}` as Mei with `mobilePhone` is 200, with `lastName` 403, and with both 403 and nothing saved.
  - `PUT roles/{id}` answers 400 for `ask` with `reports`, with `*`, with `jobTitle`, with `timeOff`. It takes `self` `city`.
  - Two roles with `ask` and `edit` for the same field give `edit`.
- [x] **Step 2: Run** `go test -run TestAskLevel ./internal/server`. Expected: FAIL.
- [x] **Step 3: Implement.** The migration changes the check of `role_access.level`, adds `CHECK (level <> 'ask' OR scope = 'self')`, and updates only rows of the role `employees` with scope `self` and level `view`: `edit` for preferredName, pronouns, gender, mobilePhone, homePhone, homeEmail, linkedinUrl; `ask` for firstName, middleName, lastName, address1, address2, city, state, zipcode, country, birthDate, marital. `Field()` lowers `Ask` to `View` where the field isn't askable.
- [x] **Step 4: Run** it with `Role|Employee|Profile|Contract|LogHasEveryTable`. Expected: PASS after tests that relied on the old first roles say the new ones. Commit.

### Task 2: Asking and deciding

**Produces:** under `/api/serenehr/1`:

| Operation | Does |
|---|---|
| `POST /employees/{id}/details` `{fields, note}` | Changes and asks. Answers `{changed: [], asked: []}`. |
| `GET /employees/{id}/details` | `{request}`: the one that waits, or for the person the last one if it was refused in the last 30 days |
| `GET /change-requests/waiting?page=` | `{requests, count, hasMore}` with the value now and the one asked for |
| `PUT /change-requests/{id}` `{status, note}` | `approved`, `refused` or `cancelled` |
| `GET /approvals/waiting/count` | All that waits, instead of `/time-off/waiting/count` |

- [x] **Step 1: Failing tests:** `TestAskForDetails` (both kinds in one save; a wrong value saves nothing; a field one may only see is 403; someone else's record is 403; joining; back to the present value), `TestDecideOnDetails` (HR approves, refuses only with a note; the manager gets 403 and an empty list; nobody approves their own; taken back; the value changed meanwhile; an email address that is taken gives 400 and it still waits; the person left; two at the same time give one 200 and one 409), `TestDetailsAreHidden` (what the approver, manager, and someone with only `city` see; the log has names and no values; sensitive fields that an approver sees are in the log).
- [x] **Step 2: Run** them. Expected: FAIL with 404.
- [x] **Step 3: Implement.** `employees.Set(ctx, tx, id, columns, values)` is shared with `update`. Answers are the notes in `approval_decisions`.
- [x] **Step 4: Run** with `Approval|Request|Contract|Log`. Expected: PASS. Commit.

### Task 3: The interface

- [x] **Step 1: Failing browser tests** in `details.spec.ts`: a person changes a phone number and a last name in their profile, sees which waits, adds an address, and takes it back; HR sees the old and new value, refuses with a note that the person reads, and approves another one; a role gets "Can ask to change" and only on the tab for oneself; the rule warns about managers. `checkPage` in light, dark and Hebrew, on desktop and phone.
- [x] **Step 2: Run** the spec alone. Expected: FAIL.
- [x] **Step 3: Implement.** `FieldsDialog` marks fields that need approval and has a note once one of them changed. `ProfileDialog` shows what waits, and `FieldGroup` the value asked for. `DecideDialog` takes what to send. `WaitingDetails.vue` stands on the approvals page only if something waits.
- [x] **Step 4: Run** `details|requests|approvals|roles|people` in the browser, `typecheck`, `check:locales`, `vitest`. Expected: PASS. Look at screenshots. Commit.

### Task 4: The end

- [x] Decisions 61 on, known gaps, the spec's status "built".
- [ ] One fresh reviewer for the whole branch. Fix what is serious, each with a test that failed first.
- [ ] Pull request with `Closes #10`, wait for CI, merge when `gate` is green.
