# A4 Keeping and Deleting Records Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A small company keeps what the law asks for, deletes the rest with one confirmed step, and can answer somebody who asks for their data or for its deletion.

**Architecture:** `internal/retention` has one registry: every kind of record, its tables, and how to date, count, copy, delete and redact it. What is due is worked out from it whenever somebody asks. The database itself keeps earlier versions during a hold, and refuses to delete held files, young log entries and anything about somebody who was redacted. Ordinary ways to delete ask one function first.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2027-01-01-a4-retention-design.md](../specs/2027-01-01-a4-retention-design.md)

## Global Constraints

- **Administrators only,** checked on `v.User.Administrator` in each handler. Everybody else gets 403, whatever their roles, and no count or message.
- **Nothing is deleted without confirmed rules, or during a hold.** Holds win over the rules, requests and both settings.
- **Nothing is ever deleted by itself.** Messages only say that something is due.
- Days are the company's (`Viewer.Today`). Periods are whole months. An end that doesn't exist, such as February 29 plus 3 years, is the next day that does (Go's `AddDate`), never an earlier one.
- Every deletion, hold, end of a hold and change of the rules takes `pg_advisory_xact_lock(hashtext('serenehr.retention'))` first, then `serenehr.import` (409 `busy` if an import runs), then the employees `FOR UPDATE` by id. An ordinary deletion takes the first one shared. No handler holds two connections.
- A deletion is one transaction that works everything out again after the locks, and compares it with what the page showed (`seen`). Any difference is 409 `changed`, and nothing is deleted.
- `[Redacted]` is the same text in every language.
- No name in the list of deletions, in the one log entry of a deletion, in a message, an email, an error or the server's own log. The reason of a hold is only for administrators.
- No text says that SereneHR makes a company compliant. The log's protection is never switched off.
- 409 has `fields.reason`: `changed`, `rules`, `required`, `held`, `passOn`, `lastAdministrator`, `yourself`, `busy`, `redacted`.
- `SERENEHR_RETENTION_EARLY`: empty or `allow`. `SERENEHR_RETENTION_ACTION`: empty, `delete` or `redact`. Anything else stops the server.
- Every path is tested with someone who isn't allowed. Made-up people only.
- Interface texts in en, de, fr, pt-BR and he. The migration is `0025`, or the next free number when it merges. Decisions start at 151.
- No required test measures time. **Locally run only the tests that a step names.** `server X` means `go test ./internal/server -run 'X'` with `SERENEHR_TEST_DATABASE_URL`, and `browser X` means `npm run test:e2e -- X` in `web/`. `server` always includes `TestContract` if a route changed. The whole suite runs in GitHub Actions. Commits are signed off.

## Calls that the spec left open

These are for the maintainer to check with the plan.

1. **Without confirmed rules, records of somebody who left can't be deleted on the ordinary pages either.** The answer says to confirm the rules, which takes one click for the US. Corrections stay possible. This changes what happens after an upgrade, so the release notes say it.
2. **The day somebody left** is the termination date that the profile shows: the latest status row that counts today. A second ending row moves it later, never earlier.
3. **Emptying a required field** of somebody who left, such as the address, counts as deleting it.
4. **An import never deletes a required row** of somebody who left. It keeps the row and lists it.
5. **Rows that an import brings** count from their own date, because the day of the import says nothing about them. Files without a date count from the import, as in the spec.
6. **Several people at once:** the dialog lists the names and asks for the number of people instead of one name. At most 50.
7. **The profile** is due with the last other kind, and never before the period for job history.
8. **Work email, work phone, gender and work week** belong to the first kind (job history). Stand-ins belong to the account.
9. **Nobody can delete themselves,** administrators included. Another administrator does it.
10. **Deleting a whole person changes the headcount of earlier days.** With `redact` it stays. The guide says so.

## Review Focus

1. Somebody is hired again, or a hold starts, in the second in which an administrator confirms: nothing is deleted, and the page shows why (Task 3).
2. A manager who was deleted had a second name in old entries, or the same name as a colleague: nobody else's history shows the deleted name, and a colleague's own record isn't touched (Task 4).
3. The same BambooHR account is imported again a year later: nobody who was deleted and no deleted kind is back, also not through a file or a time off request (Task 7).
4. A company upgrades with ten years of former employees: nothing is due, and after confirming, the first list with hundreds of people opens and can be worked through (Tasks 1 and 9).
5. A deletion fails halfway, such as on a table that a later version added: everything is still there, and the test over all tables names the forgotten table before a release does (Tasks 1 and 3).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0025_retention.sql` | Rules, holds, kept versions, requests, deletions, and what the database refuses |
| `internal/retention/registry.go` | Kinds, their tables and columns, exceptions with reasons |
| `internal/retention/{rules,due}.go` | Periods, US defaults, and what is due when |
| `internal/retention/{holds,guard}.go` | Holds, kept versions, and the question before an ordinary deletion |
| `internal/retention/{erase,redact,traces}.go` | Deleting, scrubbing, and where others mention the person |
| `internal/retention/{requests,tell}.go` | Requests, their dates, messages |
| `internal/retention/{copy.go,copy.html}` | The ZIP file |
| `internal/imports/erased.go` | What an import leaves out |
| `internal/server/retention_*_test.go`, `internal/retention/*_test.go` | Tests |
| `web/src/records/` | `RecordsPage`, `RulesPage`, `PersonPage`, `HoldsPage`, `DeletedPage`, `DeleteDialog`, `RequestDialog`, `HoldDialog`, `records.ts` |
| `docs/retention.md` | The guide |

---

### Task 1: The rules, and what is due

**Files:** Create the migration, `registry.go`, `rules.go`, `due.go`, `due_test.go`, `registry_test.go`, `internal/server/retention_rules_test.go`. Modify `cmd/serenehr/main.go` and its test, `internal/server/server.go`, `internal/history/{put,values,custom}.go`, `internal/imports/rows.go`, `internal/files/files.go`, `api/own.json` and the generated files.

**Interfaces:**
- Kinds: `job` (address, birth date, gender, work contact, `job_rows`, `week_rows`, requests for changes), `pay`, `timeOff`, `reviews` (with goals), `custom`, `voluntary` (photo, pronouns, marital status, mobile and home phone, home email, LinkedIn), `account` (with stand-ins), `file:<category id>`, `profile` (name, number, hire dates, `status_rows`), and `log`. Rows of `history_changes` belong to the kind of their `table_name`, and approvals to that of their request.
- `type Kind struct { Key string; Parts []Part }` and `type Part struct { Table, Employee, Made string; Columns []string; Derived bool }`. `var Kinds []Kind`. `var Exceptions map[string]string`, by `table` or `table.column`, with the reason.
- `retention_settings` (one row: `confirmed_at`, `confirmed_by uuid`, `preset 'us'|'other'`, `version`, `told date`). `retention_periods (kind text, category_id bigint CASCADE, required integer, kept integer, CHECK (kept >= required))`, one row for each kind except `profile`, and for each file category. Both numbers are months. A trigger gives a new category the periods of the built-in `general` or `medical` one. A category that becomes medical gets the longer of both.
- `employee_files.earlier bigint[] NOT NULL DEFAULT '{}'`: categories that the file was in, added by a trigger when it moves. The period is the longest of all of them.
- `made_at timestamptz DEFAULT now()` on `job_rows`, `pay_rows`, `status_rows`, `week_rows`, `custom_table_rows`. It is null for what is there already and for what an import brings, and then `starts` counts.
- `func Until(left, made string, months int) string`: the later of both days, plus the months.
- `func Load(ctx, db, today string, employees []int64) (map[int64]*Person, error)`, all former employees if the list is nil. `Person { ID; Left string; Redacted bool; Held bool; Kinds []Standing }`, `Standing { Kind string; Count int; Required, Due string }`. Only kinds with records. Nobody who works here, was hired again, or leaves in the future has a `Left`. Two queries for each part, not one for each person.
- `var US = []Period{…}` with the spec's table and each source's address. `Settings { Early bool; Action string }` from `FromEnv(func(string) string) (Settings, error)`. Errors: `SERENEHR_RETENTION_EARLY must be empty or allow`, `SERENEHR_RETENTION_ACTION must be delete or redact`.
- `GET /api/serenehr/1/records` → `{confirmed, settings: {early, action}, due: [{id, name, left, kinds, everything}], dueCount, held, requests, logDue}`, 50 people to a page. `GET /records/people/{id}` → each kind with count, required until, due, `held`, `seen`.
- `GET /records/rules`, `POST /records/rules/check` `{periods}` → `{more: people who are due because of it}`, `PUT /records/rules` `{version, preset, periods}`. `other` needs every period. 409 `changed` with an old version. `POST /records/files/{id}/category` confirms the category of a moved file. Each change is one log entry with subject `retention_rules`.

- [ ] **Step 1: Failing tests.** `due_test.go`: `TestUntil` (2024-02-29 + 36 months = 2027-03-01; 2026-11-30 + 3 months = 2027-03-02; 2020-01-31 + 360 months; made before and after leaving; 0 months). `registry_test.go`: `TestEveryTable` (each table of the migrated database is in `Kinds` or `Exceptions`, and so is each column that refers to `employees` or `users`, each `jsonb` column and each column called `link`, `*_id` or `*_by`; a made-up table `forgotten (employee_id bigint)` makes the same check fail and is named). `retention_rules_test.go`: `TestRecordsRules` (nothing due before; US; other with one empty period is 400; kept below required is 400; an old version; `more` is right; the log), `TestRecordsDue` (each kind alone; due tomorrow, today and long ago; hired again; leaves next month; no status row; two ending rows; works here; the profile last; a pay row corrected after leaving; imported rows; a category with an own period; a file moved from medical to general, and after the shorter one was confirmed; a category that becomes medical), `TestRecordsNotAllowed` (each route with an employee, manager, HR with every permission, somebody who left, no session). `main_test.go`: `TestRetentionSettings` (each value, and a wrong one stops the start).
- [ ] **Step 2:** `go test ./internal/retention` and `server 'TestRecords'`. Expected: FAIL, the package and routes don't exist.
- [ ] **Step 3:** The migration and the code.
- [ ] **Step 4:** The same, `go test ./cmd/serenehr -run Retention`, `go test ./internal/store`, `server 'TestHistory|TestFile|TestImport|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Rules for keeping records, and what is due`.

### Task 2: Holds

**Files:** Create `holds.go`, `internal/server/retention_holds_test.go`. Modify the migration, `internal/httpapi/httpapi.go`, `web/src/log`, the API description.

**Interfaces:**
- `holds (id, name, reason, everybody boolean, created_by uuid, created_at, ended_by uuid, ended_at)`, `hold_people (hold_id, employee_id)`, both CASCADE: an open hold already keeps a person from being deleted, and an ended one goes with them. SQL function `on_hold(employee bigint) RETURNS boolean`.
- `kept_versions (id, employee_id, kind, source text, source_id text, was jsonb, removed boolean, user_id uuid, at)`. A trigger `keep_version(kind, employee column)` on every table of the registry that isn't `Derived` writes the old row on `UPDATE` and `DELETE` if the person is on hold. It skips accrued, expired and reset time off, answers and papers that aren't final, and updates that change nothing. A final review that is taken back is kept with its answers as they were. The old value of a custom field and the old photo are kept too.
- Files: a trigger raises SQLSTATE `SR409` with the reason in `DETAIL` (`held`). `httpapi.WriteError` turns `SR409` into 409 with `fields.reason`, and the message `This record can't be deleted now. Ask an administrator.`
- `GET /records/holds`, `POST /records/holds` `{name, reason, everybody, people}`, `PATCH /records/holds/{id}` `{name?, reason?, add?}`, `POST /records/holds/{id}/end`. People are only added: whoever shouldn't be covered needs the hold to end. Ending deletes the kept versions of everybody whom no other open hold covers. `GET /records/people/{id}/versions` lists them, 50 to a page, and `?format=json` downloads all.
- The log: subject `holds`, the name as label, never the reason.

- [ ] **Step 1: Failing tests:** `TestHold` (one, several, everybody, somebody hired later under "everybody"; two holds over one person, one ends; end twice), `TestHoldKeeps` (a table of every ordinary way to change or delete: profile field, custom field, each history table, custom row, goal, milestone, comment, share, time off request and balance, request for changes, photo, final review taken back, an import, and the same through BambooHR's API: allowed, and the old version is there; a draft and accrued hours leave none), `TestHoldFiles` (both routes: 409, the file is there, no reason in the answer; moving to another category works), `TestHoldNotAllowed`.
- [ ] **Step 2:** `server 'TestHold'`. Expected: FAIL with 404.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `TestEveryTable`, `server 'TestLog|TestGoal|TestReview|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Holds keep what was there`.

### Task 3: Delete

**Files:** Create `erase.go`, `internal/server/retention_erase_test.go`. Modify the migration, `internal/audit/audit.go`, the API description.

**Interfaces:**
- `erased (id, employee_id bigint, kinds text[], whole boolean, action 'delete'|'redact', at, by uuid, reason text, allowed_at, allowed_by)` and `erased_sources (erased_id, site, source)`, BambooHR's number of the person. No foreign keys to people or accounts.
- `POST /records/delete` `{people: [{id, kinds, seen}], typed, passTo, reason, request}` → `{deleted}`. `typed` is the name of one person, compared without case and outer spaces, or the number of people. All in one transaction.
- `func erase(ctx, tx, v, p *Person, kinds []string) error` deletes the parts of each kind in the order of the registry. `profile` needs all other kinds to be gone or chosen too, and deletes the account.
- **Who may be deleted:** kinds that are due, or whose required time is over if `request` is an open one for deletion. With `Early`, others too, and then `reason` is needed. Nobody who works here, except `voluntary` with a request.
- **Passing on:** `GET /records/people/{id}` has `passOn: [{what: "rule"|"waiting", kind, count}]` for approval rules and pending approvals that name this account. Deleting `account` with such entries needs `passTo`, the number of an active account, else 409 `passOn`. In a rule a second entry of the same approver is dropped. In a pending request it stays, so that the numbers of the slots don't move. Finished approvals get an empty id. Shared lists go to the acting administrator, others are deleted.
- **Also deleted:** unfinished papers that the person was writing, messages about them in any inbox (`notifications.about_id`, CASCADE, filled from the delivery, the approval or the link), pending deliveries, goal shares with them, and rows of `imported_ids`.
- **The log:** the deletion sets `serenehr.erasing` for its transaction, and a `BEFORE INSERT` trigger on `log` drops what the other triggers write. Then one entry: action `remove`, subject `records`, the person's number, the kinds as `fields`. `audit` answers `[Redacted]` for the number of an employee or the id of an account that doesn't exist.
- `GET /records/deleted`, also `?format=csv`: number, BambooHR's numbers, kinds, day, reason. `POST /records/deleted/{id}/allow` lets an import bring them again.

- [ ] **Step 1: Failing tests.** `TestErase` (each kind alone, everything else as before; everything; several people; a wrong name; a wrong number; a kind that isn't due; required, with and without `Early`; without a reason; works here; redacted). `TestEraseLeavesNothing`: fill every table for a person whose number is 730912845 and whose account number is 840912377, with one unusual word in every text. Delete them, and search `to_jsonb` of every row of every table for the numbers, the account id with and without dashes, the name, the email and the word. Allowed are only `log`, `erased`, and what the spec says stays with others. `TestEraseMoment` (held, hired again, the rules changed, a new record, each between opening and confirming: 409 and nothing is gone; the same while the deletion waits for the lock; two administrators at once: one deletion). `TestEraseFails` (a table with a reference that isn't known: everything is still there). `TestErasePassOn` (a rule, a rule that already has the new one, pending with two steps and one answer, finished; the request can be decided afterwards). `TestEraseAccount` (the last administrator, yourself, shared and own lists, sessions and keys end at once, an email that was about to be sent). `TestEraseLog`.
- [ ] **Step 2:** `server 'TestErase'`. Expected: FAIL with 404.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `server 'TestRecords|TestHold|TestLog|TestApproval|TestContract'`, `go test ./internal/notifications`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Delete what is due`.

### Task 4: [Redacted] where others mention them

**Files:** Create `traces.go`, `internal/server/retention_traces_test.go`. Modify the migration, `internal/fields/{fields,values}.go`, `internal/history/{put,values,custom,history}.go`, `internal/customfields/tables.go`, and the readers in `approvals`, `requests`, `timeoff`, `goals`, `files`, `reviews`, `jobs`, `reports`, `directory`.

**Interfaces:**
- `fields.Redacted = "[Redacted]"`.
- `job_rows.manager_gone boolean`, set together with `manager_id = NULL`. The field `supervisor` reads `[Redacted]` then, `supervisorEid` nothing. The org chart puts these people at the top level.
- Values of type `employee` in `custom_field_values` and in `custom_table_rows.values`, also of archived fields: the number becomes the text `[Redacted]`. Readers pass it on, and saving the rest of a row keeps it.
- `history_changes.people jsonb`, from now on the numbers behind the names in `before`, by column. `func scrub(ctx, tx, employee int64, names []string) error` replaces the name by the number where there is one. In older entries every value of a person column that equals one of the names, whoever it was. The names are the displayed one and first plus last name. It does the same in `kept_versions`.
- Where an account or writer is null that was always set, the answer has `[Redacted]`: who decided, who asked, who wrote a comment or a review, who uploaded a file, who changed a row, who ran an import. Columns that can be null for another reason, such as hours that were accrued, get no name as before. `traces.go` has the list, and its test compares it with the columns of the registry that refer to people.

- [ ] **Step 1: Failing tests:** `TestTraces` (somebody who is a manager now and earlier, in a custom field and table, also archived ones, decided requests, stood in, led a job opening, wrote reviews, notes and comments, shared goals, uploaded files and was chosen as a writer in a running round is deleted; then every `GET` route of the API description for the people they were connected with, as an administrator, HR and the people themselves: no 500, no name, and `[Redacted]` in the listed places), `TestTracesNames` (two people with the same name: older entries say `[Redacted]` for both, newer ones only for the deleted one; the other person's record is untouched; a name as part of a longer one isn't touched), `TestTracesSave` (a row and a profile with `[Redacted]` in a required field can be saved), `TestTracesReports` (every report, as a page and a file).
- [ ] **Step 2:** `server 'TestTraces'`. Expected: FAIL: the manager is empty.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `server 'TestErase|TestHistory|TestCustom|TestGoal|TestReview|TestApproval|TestJob|TestReport|TestDirectory|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Others keep their records without the name`.

### Task 5: Scrub instead of delete

**Files:** Create `redact.go`, `internal/server/retention_redact_test.go`. Modify the migration, `internal/fields`, `internal/employees`, `internal/directory`.

**Interfaces:**
- With `Action == "redact"`, `job`, `pay` and `timeOff` keep their rows. `job` loses the address, birth date, gender, work contact and requests for changes, `pay` and `timeOff` their comments, notes and answers. `history_changes` of the three go. All other kinds are deleted.
- `Standing.Count` then counts what redacting would still remove, so a kind isn't due again afterwards. `Standing.Kept` is true if facts stay. The date of the profile still looks at all rows.
- `profile`: `first_name = '[Redacted]'`, `last_name = ''` (the check allows that only with `redacted_at`), the other names and `employee_number` null, comments of `status_rows` null, `employees.redacted_at = now()`. Displayed names are trimmed.
- Somebody with `redacted_at` is `Inactive`, never due, in no search for a manager or approver, and matched by no import. A trigger refuses every later change to them and every new row about them with `SR409` `redacted`.

- [ ] **Step 1: Failing tests:** `TestRedact` (each kind alone; the profile last; after that nothing is due; switched back to `delete`, a partly redacted person is due again and a fully redacted one isn't), `TestRedactLeavesNothing` (as `TestEraseLeavesNothing`, the number of the record may stay), `TestRedactReports` (headcount, joiners, leavers, pay and time off for earlier days are the same before and after), `TestRedactFinal` (every way to change them, in the pages and the API, is 409; hiring again makes a new record).
- [ ] **Step 2:** `server 'TestRedact'`. Expected: FAIL: the rows are deleted.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `server 'TestErase|TestTraces|TestRecords|TestDirectory|TestReport|TestEmployees'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Scrub the name and keep the facts`.

### Task 6: The ordinary pages and the log

**Files:** Create `guard.go`, `internal/server/retention_guard_test.go`. Modify `files.go`, `goals/{change,comments}.go`, `history/{history,custom,put}.go`, `timeoff/assign.go`, `directory/photos.go`, `employees/employees.go`, `imports/rows.go`, the migration, `audit`.

**Interfaces:**
- `func Allow(ctx, tx pgx.Tx, today string, employee int64, kind, made string) error`: nil for somebody who works here. For somebody who left: 409 `rules` without confirmed rules, 409 `required` until the required time is over, also with `Early`, because that needs the page and a reason. Takes the shared lock.
- Called before deleting a file, goal, milestone, comment, row of a history or custom table, time off assignment or photo, and before emptying a field of the profile or a custom field. A row that an import would delete is kept and reported as a problem of that row.
- The log: `log_is_final` keeps refusing `UPDATE` and `TRUNCATE`. `DELETE` is checked row by row: only with confirmed rules, `at` older than the kept months of `log`, and no open hold on one of its people or accounts, or on everybody.
- `POST /records/log/delete` `{seen, typed}`, `typed` is the number of entries. In batches of 10,000, each its own transaction and each checked again. Reasons in `erased` of days that are gone become empty. One entry says how many were deleted.

- [ ] **Step 1: Failing tests:** `TestGuard` (a table of every ordinary way from `TestHoldKeeps` that deletes, for somebody who works here, left yesterday, whose required time ended yesterday, and with unconfirmed rules; the same through BambooHR's API), `TestGuardImport`, `TestLogDelete` (a day too young; on the day; on hold by person, by account and by everybody; unconfirmed; `UPDATE`, `DELETE` and `TRUNCATE` straight in the database; a hold that starts between two batches; the reasons).
- [ ] **Step 2:** `server 'TestGuard|TestLogDelete'`. Expected: FAIL: 200 instead of 409.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `server 'TestLog|TestFile|TestGoal|TestHistory|TestCustom|TestTimeOff|TestImport|TestContract'`. Expected: PASS. Tests that delete something of somebody who left confirm the rules first.
- [ ] **Step 5:** Commit `A4: Nobody gets around the rules`.

### Task 7: They don't come back

**Files:** Create `internal/imports/erased.go`, `internal/server/retention_import_test.go`. Modify `internal/imports/{account,run,rows,away_run,files}.go`, the import pages, the API description.

**Interfaces:**
- `func loadErased(ctx, db querier, site string) (*erasedSources, error)` with `whole(source string) bool` and `kinds(source string) map[string]bool`, without entries that have `allowed_at`. Read before people are matched, and again in the transaction that saves.
- Somebody deleted as a whole is left out before matching, so that a file with the same email can't hide it. For a deleted kind, the fields, rows, requests, balances and files of that kind are left out. The reports say `erased: {people, parts}` with numbers and no names, and who was manager stays empty for a person who is left out.
- When an account gets another name, `erased_sources.site` changes with it.

- [ ] **Step 1: Failing tests:** `TestImportErased` (people, files and time off of the made-up account; delete one person, the voluntary details of a second, `pay`, `timeOff` and a file category of a third, redact a fourth; import all again twice: nothing is back and the preview has the numbers; somebody deleted between preview and import; a new file and a new request for a deleted kind; a deleted manager of others; the account has another name; allowed again: they are back).
- [ ] **Step 2:** `server 'TestImportErased'`. Expected: FAIL: the person is there again.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `server 'TestImport|TestBambooHR|TestAwayImport|TestFilesImport|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: An import doesn't bring back who was deleted`.

### Task 8: Requests, messages and the copy

**Files:** Create `requests.go`, `tell.go`, `copy.go`, `copy.html`, `copy_test.go`, `internal/server/retention_{requests,copy}_test.go`. Modify `internal/notifications/notifications.go`, `cmd/serenehr/main.go`, the migration, the API description.

**Interfaces:**
- `record_requests (id, employee_id CASCADE, copy, deletion, asked_on date, extended_to date, extension text, closed_at, created_by, told_week, told_day)`. Answer by `asked_on` plus one month, extended to at most three months after `asked_on`. `POST /records/requests`, `POST /records/requests/{id}/extend` `{until, reason}` once, `POST /records/requests/{id}/close`.
- Deletion by request for somebody who works here: `voluntary` only. Those fields also leave `change_requests.fields`. A pending request that has one of them is cancelled, and its person gets the usual message.
- Kinds of messages `recordsDue` and `recordsRequestDue`, to each active administrator, with a link to `/records` and no name. `func (s *Service) Tell(ctx) error` from 9 in the morning: once in a calendar month if something is due, 7 days before the answer is due, and on the day. After a server was down, only the newest. `Still` asks again before sending. `notifications.Service.Before` and `Still` become lists by kind, so that reviews and records don't know each other.
- `GET /records/people/{id}/copy?language=de` → `application/zip`, streamed: `records.html`, `records.json`, `files/<category>/<name>`. `GET /records/people/{id}/copy/left-out` → what isn't in it, by reason. Texts from `mail.Translate`. Columns come from the registry: a column that is neither copied nor listed as left out fails a test. Never `password_hash`, sessions, keys, feeds, `oidc_links` or browsers. File names go through `files.CleanFileName`, and a second one of the same name gets a number. The transfer uses one of the places of `files`. The log: `export`, subject `records`.

- [ ] **Step 1: Failing tests:** `TestRecordsRequests` (January 31 → February 28; extended twice; past three months; closed; gone with the profile; a deletion with kinds that are required and ones that aren't), `TestRecordsRequestsHere` (voluntary details, an earlier request for changes, a pending one; on hold: 409), `TestRecordsTell` (the 1st, the 3rd after a server was down, nothing due, twice in a month, done before the email was sent, no administrator's address; 7 days before, on the day, moved, closed; five languages), `TestRecordsCopy` (everything, almost nothing, files of 25 MiB, names in Hebrew, `../../x` and two files with one name; the JSON has each kind; what is left out is listed and not in any file; the other person's name of a goal isn't there; not allowed; the log), `copy_test.go` `TestEveryColumn`.
- [ ] **Step 2:** `server 'TestRecords(Requests|Tell|Copy)'`, `go test ./internal/retention`. Expected: FAIL with 404.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `go test ./internal/notifications ./internal/reviews ./internal/mail`, `server 'TestReview|TestRequest|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Requests for a copy or for deletion`.

### Task 9: The pages for rules and deleting

**Files:** Create `web/src/records/{RecordsPage,RulesPage,PersonPage,DeleteDialog}.vue`, `records.ts`, `records.test.ts`, `web/e2e/records.spec.ts`. Modify `router.ts`, `web/src/log`, the locales, the pages that show 409.

**Interfaces:**
- `/records` in the navigation with `administrators: true`, `/records/rules`, `/records/people/:id`. The first visit shows only the choice between "US rules" and "Other rules", with the sources and what the spec says about each.
- `DeleteDialog`: what goes, what stays and why, free text by others, passing on, the reason if it is early, the name to type. The button stays off until it matches. After 409 `changed` it shows the new state and asks again.
- Ordinary pages show the 409 of `held`, `required`, `rules` and `redacted` as a sentence, by `reason`.

- [ ] **Step 1: Failing tests:** `records.test.ts` (months as "3 years" or "18 months", plurals in five languages, the typed name with spaces and case, the texts by reason). `records.spec.ts`: confirm the US rules; "Other rules" with an empty period; a change that makes two people more due; look at somebody, delete one kind, then everything; pass on a rule; changed meanwhile; `redact` shown; no entry in the navigation for HR, and the address shows nothing; `checkPage`, German and Hebrew, light and dark, desktop and phone; 120 people that are due.
- [ ] **Step 2:** `npx vitest run src/records` and `browser records`. Expected: FAIL.
- [ ] **Step 3:** The pages.
- [ ] **Step 4:** The same, `npm run typecheck`, `npm run check:locales`, `browser 'log|files|goals'`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Pages for rules and deleting`.

### Task 10: The pages for requests, holds and deletions

**Files:** Create `{HoldsPage,DeletedPage,RequestDialog,HoldDialog}.vue`. Modify `PersonPage.vue`, `RecordsPage.vue`, `records.spec.ts`, the import pages, the locales.

- [ ] **Step 1: Failing tests** in `records.spec.ts`: note a request for a copy and deletion, download the ZIP and see what is left out, move the day, delete by request, close; the same for somebody who works here; start a hold for two people, see 409 on their file page, look at a kept version, end it; the list of deletions as a file, and "Allow again"; delete old entries of the log; the import's preview says how many are left out.
- [ ] **Step 2:** `browser records`. Expected: FAIL.
- [ ] **Step 3:** The pages.
- [ ] **Step 4:** The same, `browser 'imports|log'`, `npm run typecheck`, `npm run check:locales`. Expected: PASS.
- [ ] **Step 5:** Commit `A4: Pages for requests, holds and deletions`.

### Task 11: The guide, the upgrade and the review

**Files:** Create `docs/retention.md`. Modify `docs/backup.md`, `docs/upgrade.md`, `docs/known-gaps.md`, `docs/compat/decisions.md`, `docs/paths/{h2-apply,h3-pipeline,l2-security-privacy-review}.md`, `docs/paths/README.md`, `README.md`, `CHANGELOG.md`, `compose.yaml`, the usage text in `main.go`, `scripts/smoke-upgrade.sh`, this plan.

- [ ] **Step 1:** The guide, as the spec lists it, and what the calls above add: headcount, old names in history, labels of API keys in the log, the address of the careers page, files with a name. It ends with: **If you need something to behave in another way than described here, ask the maintainer by [opening an issue](https://github.com/occupysaas/serenehr/issues)** before changing the code or the database. Both variables in the usage text and in `compose.yaml`.
- [ ] **Step 2:** `smoke-upgrade.sh`: after the upgrade nobody has confirmed rules, nothing is due, and everybody gets the same answers as before. Then confirm, delete one person, back up, restore, and check that they aren't there.
- [ ] **Step 3:** By hand, with 2,000 made-up people of whom 500 left: time `/records`, one person, a deletion of 50, the copy, and an import's preview. Write the numbers into the pull request. More than 2 seconds for a page is a finding.
- [ ] **Step 4:** Two outside reviews of the whole branch with Codex, in separate homes: one for deletion, holds and races, one for what stays behind, imports and access. Each with the spec, this plan, the Review Focus and the rulings. Critical and important findings in one pass, each with a test that failed first.
- [ ] **Step 5:** `server 'TestRecords|TestHold|TestErase|TestTraces|TestRedact|TestGuard|TestImportErased|TestLog|TestContract'`, `go test ./internal/retention ./cmd/serenehr`, `browser records`. Expected: PASS.
- [ ] **Step 6:** Commit, push `a4-retention`, open the pull request with `Closes #15`, wait with `gh run watch`, and merge when `gate` is green.
