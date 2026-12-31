# H1 Job Openings and Careers Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A company manages job openings with their hiring teams, and anyone reads the open ones on a public page without scripts.

**Architecture:** A new package `internal/jobs`. One SQL expression works out an opening's status from what is stored and the company's day, and every list, page and API answer uses it, so an old opening is on hold everywhere at once. One function decides what a viewer may do. The public page is Go's `html/template`, outside the web app.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. One new package: `golang.org/x/net/html` (BSD-3-Clause), to read HTML that programs send.

**Spec:** [2026-12-31-h1-jobs-careers-page-design.md](../specs/2026-12-31-h1-jobs-careers-page-design.md)

## Global Constraints

- Statuses are `Draft`, `Open`, `On Hold`, `Filled`, `Canceled`; `Deleted` is a mark of its own, so that bringing one back keeps its status.
- An open opening counts as `On Hold` when `today - active_on > 60`. The warning is for the last 14 days: `today - active_on` from 47 to 60.
- `active_on` becomes today when an opening is opened, on "Still hiring", and on a change while it is really open. Changing an old one doesn't publish it again.
- The public page answers 404 with the same body for every opening that isn't public, and for all of `/careers` while it is off.
- Titles have at most 200 characters, pay, department and code 200, a description 65,536. A team has at most 50 people.
- Interface texts, and those of the public page, in en, de, fr, pt-BR and he.
- The new migration is `0017`, or the next free number if #70 or #71 merges first. The same goes for decisions, from 98 on.
- **Locally run only the tests that a step names. The whole suite runs in GitHub Actions at the end.**
- Commits are signed off. No test measures time: tests move `company.Now`.

## What someone may do with an opening

| | `jobs.manage` | Hiring lead | Team | Others |
|---|---|---|---|---|
| See it, "Still hiring" | yes | yes | yes | no |
| Change text, place, pay, code | yes | yes | no | no |
| On hold, filled | yes | yes | no | no |
| Open, cancel, back to draft | yes | no | no | no |
| Create, delete, bring back, choose lead and team, settings | yes | no | no | no |

- Administrators may do everything. Someone who left or hasn't started has nothing through a team.
- "Still hiring" works on an opening that is open or went on hold by date. One that someone put on hold needs opening, which is 409 here.
- An opening that the viewer may not see is 404. One that they see but may not change is 403.

## Review Focus

1. The lead edits an opening that went on hold by date: it stays off the public page (Task 1).
2. A program sends a description with `<script>`, `<img onerror>` or `javascript:` links: the page shows only text (Tasks 2 and 3).
3. Someone tries numbers under `/careers/`: draft, old, deleted and missing ones are the same, byte for byte (Task 3).
4. The lead leaves the company: they lose the opening, it stays public, and managers see that a lead is missing (Task 1).
5. The day changes in the company's time zone, not in UTC: an opening is public until midnight there (Task 1).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0017_jobs.sql` | Tables, log triggers, first permission |
| `internal/access/access.go` | `ManageJobs = "jobs.manage"` |
| `internal/jobs/jobs.go` | Service, routes, status, reading openings |
| `internal/jobs/may.go` | `may` |
| `internal/jobs/change.go` | Create, change, status, team, "Still hiring", delete, bring back |
| `internal/jobs/compatible.go` | BambooHR's four operations |
| `internal/jobs/text.go` | HTML to text, text to paragraphs and lists |
| `internal/jobs/careers.go`, `careers.html`, `careers.css`, `texts.json` | The public page |
| `internal/server/jobs_test.go` | Tests through HTTP |
| `web/src/hiring/*.vue`, `web/e2e/hiring.spec.ts` | Page and dialogs |

---

### Task 1: Openings that can be managed

**Interfaces:**
- Produces: `access.ManageJobs`; `type Rights struct{ See, Confirm, Edit, Pause, Manage bool }`; `func may(v *access.Viewer, o *opening) Rights`; `const statusNow` (SQL, with the company's day as a parameter); `(&jobs.Service{DB, Company, Origin}).Routes(mux, as)`, where `Origin func(*http.Request) string` is the one that `accounts` has.
- Tables: `job_openings(id, title, status, department_id → list_options, location_id → list_options, place 0|1|2, employment_type, experience, compensation, description, internal_code, questions jsonb, lead_id → employees ON DELETE SET NULL, posted_at, active_on, deleted_at, created_by, created_at, changed_at)`, `job_teams(opening_id, employee_id)`, and in `company_settings`: `careers boolean`, `name text`, `careers_email text`. `careers` needs a name (CHECK).
- `jobs.manage` goes to every role that has `lists.manage`, as in `0007`.
- In `api/own.json`, under `/api/serenehr/1`: `GET /jobs?status&page` → `{jobs: JobLine[], hasMore, counts, canCreate}`; `POST /jobs`; `GET|PATCH|DELETE /jobs/{id}`; `POST /jobs/{id}/still-hiring`; `POST /jobs/{id}/restore`; `GET|PUT /careers-settings`. `JobLine` has the status now, `activeOn`, `onHoldOn` in the last 14 days, `expired`, and `leadMissing`.

- [ ] **Step 1: Failing tests** `TestJobsManaged` (Ada and HR create, change, open, delete and bring back; bad input is 400: no title, on-site without a place, remote with one, a lead who left, 51 people), `TestJobsTeam` (each cell of the table for lead and team; an employee, and the team of another opening, get 404 and an empty list with counts of 0; a lead who opens gets 403; a lead who left loses it and `leadMissing` is true), `TestJobsGetOld` (day 46 no warning, 47 warning, 60 open, 61 on hold; "Still hiring" brings it back; the lead's change on day 61 doesn't; one put on hold by hand gives 409; midnight in `America/Los_Angeles`).
- [ ] **Step 2:** `gt.sh 'TestJobs'`. Expected: FAIL with 404 for the addresses.
- [ ] **Step 3:** Migration, permission, `may.go`, `jobs.go`, `change.go`. A change locks the opening's row.
- [ ] **Step 4:** `gt.sh 'TestJobs' 'TestRoles|TestLog'`. Expected: PASS.
- [ ] **Step 5:** Commit `H1: Job openings with a hiring team`.

### Task 2: BambooHR's operations

**Interfaces:**
- Consumes: `statusNow`, the check and insert of Task 1.
- Produces: `func plain(html string) string`: paragraphs become blank lines, `<li>` becomes a line with `- `, scripts and styles disappear with their content, a text without tags stays as it is.
- Status ids: Draft 1, Open 2, On Hold 3, Filled 4, Canceled 5, Deleted 6.

- [ ] **Step 1: Failing tests** `TestPlain` (in `internal/jobs`: nested lists, entities, `a < b` without tags, unclosed tags, `<script>`), `TestJobsCompatible` (create from a form, also without `Content-Type` as the PHP library sends it; `locationType` left out is 1 without and 0 with a place; missing or unknown values are 422; the summary has every field of the description, counts 0, `postingUrl` only when public; `statusGroups` with one, several, `ALL`, `DRAFT_AND_OPEN` and a wrong one, which is 400; `status_ids` narrows it further; `sortBy` with both orders; an old one is `On Hold`), and 403 on all four for an employee and for a hiring lead.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** `text.go`, `compatible.go`. The form is read as in `internal/directory/photos.go`; move that into `internal/httpapi` as `Form` instead of a third copy, and use it in `directory` and `files`. Move the four operations to `built` in `api/operations.json` and run `npm run generate` in `api/`.
- [ ] **Step 4:** `gt.sh 'TestJobs' 'TestFiles|TestDirectory|TestPhoto'` and `go test ./internal/jobs ./internal/files ./internal/httpapi`. Expected: PASS.
- [ ] **Step 5:** Commit `H1: BambooHR's operations for openings`.

### Task 3: The public page

**Interfaces:**
- Consumes: `statusNow`, `plain`.
- Produces: `GET /careers`, `GET /careers/{id}`, `GET /careers/style.css`. `func blocks(text string) []block`, where a block is a paragraph or a list.
- Language: `?lang=`, else `Accept-Language`, else English. `<html lang dir>` is set, and the opening's own text has `dir="auto"`.

- [ ] **Step 1: Failing tests** `TestCareers` (off: 404; on: title, place, kind, pay, "last active", address for applications; without an account and without setting a cookie; no `<script` and no address of another site; 101 openings are on two pages), `TestCareersHides` (draft, on hold, filled, canceled, deleted, day 61, unknown and `abc` have the same status, body and headers; internal code and team never appear), `TestCareersText` (tags in title, pay and description show as text; Hebrew; German for `Accept-Language: de`), `TestTexts` (all five languages have the same keys).
- [ ] **Step 2:** Run them. Expected: FAIL: the web app answers instead.
- [ ] **Step 3:** `careers.go` with template, stylesheet and texts, all embedded. `Cache-Control: no-cache`, so that a closed opening is gone at once.
- [ ] **Step 4:** `gt.sh 'TestCareers' 'TestJobs'` and `go test ./internal/jobs`. Expected: PASS.
- [ ] **Step 5:** Commit `H1: Careers page`.

### Task 4: The log

- [ ] **Step 1: Failing test** `TestJobsLog`: creating, changing, publishing, a new team member, deleting and the settings are there, with the opening's title and the names of the parts; pay and description never; "Still hiring" is there as a change of last activity; going on hold by date and reading are not.
- [ ] **Step 2:** `gt.sh 'TestJobsLog'`. Expected: FAIL.
- [ ] **Step 3:** `subjects` and `other` in `internal/audit/audit.go`, and their names in the five locales. Openings use `log_change('', 'title', '')`; entries about the team name the colleague.
- [ ] **Step 4:** `gt.sh 'TestJobs' 'TestLog'`. Expected: PASS.
- [ ] **Step 5:** Commit `H1: Openings in the log`.

### Task 5: In the browser

**Interfaces:**
- `canSeeJobs` in the answer about the signed-in person, true with `jobs.manage` or on a team, and `jobs?: boolean` in `RouteMeta`.
- `HiringPage.vue` (list, filter by status, warning, "Still hiring"), `JobDialog.vue` (form with preview), `CareersDialog.vue` (settings), route `/hiring`.

- [ ] **Step 1: Failing browser tests** `hiring.spec.ts`: turn on the careers page; create an opening with a lead found by name, look at the preview, publish it, and answer the question about missing pay; open the public page signed out in a context with `javaScriptEnabled: false`; put it on hold, and it is gone; a lead has no button to publish; an employee has no "Hiring" in the menu; German and Hebrew, dark, phone, aligned inputs.
- [ ] **Step 2:** `web.sh hiring`. Expected: FAIL, no page "Hiring".
- [ ] **Step 3:** The components and texts. The preview uses the server's text blocks (`POST /api/serenehr/1/jobs/preview`), so that it can't differ from the page.
- [ ] **Step 4:** `web.sh hiring`, `npm run check` and the locale tests in `web/`. Expected: PASS.
- [ ] **Step 5:** Commit `H1: Hiring in the browser`.

### Task 6: BambooHR's libraries, upgrade and documents

- [ ] **Step 1:** `compat/clients/python/check.py` and `php/check.php`: leads, locations, create an opening, find it in the list, and 403 for the colleague's key. They run in GitHub Actions.
- [ ] **Step 2:** `scripts/smoke-upgrade.sh`: an opening for versions that have them, the list and `/careers` in the comparison, and the new permission `jobs.manage` expected only for those who get it.
- [ ] **Step 3:** Decisions from 98 on (60 days, status ids, HTML becomes text, null addresses, the same 404), `docs/known-gaps.md` (no applying until H2, no addresses, no data for search engines), the notice for `golang.org/x/net`, `CHANGELOG.md`, and `web/src/careers` in the brief becomes `web/src/hiring`.
- [ ] **Step 4:** Commit, one fresh review of the branch, fix what matters test-first, open the pull request with `Closes #28`, merge when `gate` is green.
