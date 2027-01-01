# I3 Import Time Off and Files Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** After its people, a company brings balances, requests, holidays and employee files over from BambooHR. Everyone has BambooHR's balance on the day of the move, and a second run brings only what is new.

**Architecture:** `internal/bamboohr` gets more reading routes. Time off and holidays are a snapshot in the page and one transaction that a preview takes back, as in I2. `internal/timeoff` and `internal/calendar` get functions that write within that transaction, so that the rules of balances stay in one place. Files go one by one from BambooHR through our server into the database, each in its own transaction.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2026-12-31-i3-import-time-off-files-design.md](../specs/2026-12-31-i3-import-time-off-files-design.md)

## Global Constraints

- All that the plan of I2 says about the key, the address, redirects, `Accept`, waiting and answers that are too large holds here too. The key of the files run stays in the page's memory until the last file is copied or the person leaves.
- Only these operations: `list-time-off-types`, `list-time-off-policies`, `list-employee-time-off-policies-v1_1`, `get-time-off-balance` with `precision=4`, `list-time-off-requests`, `list-company-holidays`, `list-employee-files`, `get-employee-file`. One at a time.
- At most 2,000 people and 32 MiB for a snapshot, and 25 MiB (`files.MaxFileSize`) for a file.
- Everyone takes `employees.add`. Balances and requests take `Edit` on `fields.TimeOff` for everyone, new categories and policies `timeoff.manage`, holidays `holidays.manage`, everything about files an administrator. Else 403. It is checked again for each request.
- People, departments and choices are only found through `imported_ids` of the same account. BambooHR's ids are never ours.
- A preview leaves nothing. An import that would do something else than its preview is 409 with the new one. An import on another day than that of the balances is 409 with the reason `day`.
- No email and no notification about anything imported.
- Notes of requests are only asked for if they are ticked: otherwise `excludeNote=1` is sent, and what comes anyway is dropped.
- Names of files are in no log, no error and no table but `employee_files`.
- Interface texts in en, de, fr, pt-BR and he. The migration is `0022`, or the next free number. Decisions start at 133.
- **No test and no agent uses a real account or the network.** No required test measures time.
- **Locally run only the tests that a step names.** The whole suite runs in GitHub Actions at the end. Commits are signed off.

## Review Focus

1. Somebody leaves the page open overnight and clicks "Import": it is refused and says to read again, and nothing is written (Task 4).
2. "Import" is clicked twice, or the answer is lost: no balance and no request is there twice (Task 4).
3. Someone was hired this month or starts next month, with a policy that gives a whole first period: nobody gets a period twice, and a future hire starts on their first day (Task 2).
4. The day of the move is the day on which balances are cut, or the day before: BambooHR's number stays on the day, and the next cut counts (Task 2).
5. A file is fetched while the same one is fetched in another tab, or the connection ends halfway: it is there once and whole, or not at all (Task 6).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0022_import_time_off.sql` | New kinds of entries and ids, days that a balance had already, imported files |
| `internal/bamboohr/timeoff.go`, `files.go` | Reading time off, holidays, lists of files and a file |
| `internal/timeoff/bring.go` | Policies, balances and requests from somewhere else, in somebody else's transaction |
| `internal/calendar/put.go` | A holiday as it is somewhere else |
| `internal/files/bring.go` | A file with the day it had, in somebody else's transaction |
| `internal/imports/away.go`, `away_report.go` | The snapshot of time off and its report |
| `internal/imports/away_run.go` | The import of that snapshot |
| `internal/imports/files.go` | Categories, overview and copying of files |
| `internal/server/away_import_test.go`, `files_import_test.go` | Tests through HTTP |
| `web/src/imports/away/*.vue`, `reading.ts` | The steps of the second part |
| `web/src/imports/files/*.vue`, `copying.ts` | The steps of the third part |

---

### Task 1: Reading time off and holidays

**Files:** Create `internal/bamboohr/timeoff.go`. Modify `internal/bamboohr/{client,service}.go`, `bamboohrtest/fake.go`, `internal/server/bamboohr_test.go`, `api/own.json` and the generated files.

**Interfaces:**
- `get` sends what a new `func (c *Client) open(ctx context.Context, site, key, path string, query url.Values, accept string) (*http.Response, context.CancelFunc, error)` opens. All errors for a status stay in `open`, so that Task 6 has the same.
- Paths can begin with `v1_1/`: `path` now has the version, as in `v1/meta/fields`.
- Routes, `POST` under `/api/serenehr/1/imports/bamboohr`, body `{site, key, ...}`, for whoever has `employees.add`:

| Route | More in the body | Answer |
|---|---|---|
| `/time-off` | | `{site, types: [{id, name, units}], policies: [{id, type, name, kind}]}` |
| `/time-off/person` | `person`, `day` | `{balances: [{type, units, amount, used, kind}], policies: [{policy, type}], hidden}` |
| `/time-off/requests` | `year`, `notes` | `{requests: [AwayRequest]}` |
| `/holidays` | `page` | `{holidays: [Holiday], pages}` |

- `AwayRequest{ID, Person, Type, TypeName, Units, State, Start, End, Created string; Amount string; Days []Day; Note, Answer string}` and `Day{Day, Amount string}`. Days with 0 are left out. Amounts are text with at most 4 decimals, as written. `State` is BambooHR's word; another one than the five known is `unreadable`.
- `Holiday` has the fields of `calendar.Holiday` without `deletedAt`, with ids as text.
- `kind` is `accruing`, `discretionary` or `manual`.
- `hidden` is true if BambooHR answers 403 or 404 for the balance or the policies. For the other routes that is an error.
- `year` is from 1950 to the next five. It asks for `start=<year>-01-01`, `end=<year>-12-31`.
- The fake gets `Types, Policies, Requests, Holidays []Object`, `Balances, Assigned map[string][]Object` by person, and `Hide(person, "balances")`.

- [x] **Step 1: Failing tests** `TestBambooHRTimeOff`: all four routes against the fake; numbers as `12.5`, `"12.5000"` and `-3`; `dates` as an object, and as `[]` when it is empty; a day with `0`; 403 for one person is `hidden`; 403 for requests is `forbidden`; notes aren't in the answer unless asked for, also if the fake sends them; 101 holidays on two pages; an unknown state; 401 and 403 of our own for someone without an account and without the permission.
- [x] **Step 2:** `go test ./internal/server -run TestBambooHRTimeOff`. Expected: FAIL, 404 for the routes.
- [x] **Step 3:** The client, the reading, the routes, `api/own.json`; `npm run generate` in `api`.
- [x] **Step 4:** `go test ./internal/server -run 'TestBambooHR|TestContract'`. Expected: PASS.
- [x] **Step 5:** Commit `I3: Read time off and holidays from a BambooHR account`.

### Task 2: Balances from somewhere else

**Files:** Create `internal/timeoff/bring.go`, `bring_test.go`, the migration. Modify `internal/timeoff/{balances,requests,request_lists,decisions}.go`, `api/own.json`, `web/src/timeoff/{EntriesDialog,RequestList}.vue`, locales.

**Interfaces:**

```sql
ALTER TABLE time_off_entries ALTER COLUMN amount TYPE numeric(10, 4);
-- opening is a balance from somewhere else, and returned is time that it had already taken and that came back.
-- kind gets both words, and the trigger log_change of inserts names them too.
ALTER TABLE time_off_request_days ADD COLUMN covered boolean NOT NULL DEFAULT false; -- a balance from somewhere else had it already
ALTER TABLE time_off_requests ADD COLUMN imported boolean NOT NULL DEFAULT false;
-- imported_ids.kind gets timeOffType, timeOffPolicy, request, holiday and fileCategory. A request has an employee.
-- imports.source gets timeOff and files.
CREATE TABLE imported_files (
    site    text NOT NULL,
    source  text NOT NULL,
    size    bigint NOT NULL, -- as BambooHR's list had it
    file_id bigint REFERENCES employee_files ON DELETE SET NULL,
    PRIMARY KEY (site, source)
);
```

```go
// Each needs the employee locked, and asks nobody for access.
func (s *Service) Lock(ctx context.Context, tx pgx.Tx, employee int64) error
func (s *Service) GiveFrom(ctx context.Context, tx pgx.Tx, employee, policy int64, earning string) error
func (s *Service) Match(ctx context.Context, tx pgx.Tx, employee, kind int64, theirs Amount, user string) (added Amount, err error)
type Brought struct {
	Employee, Type             int64
	State, Start, End, Created string
	Note, Answer               string
	Days                       []Cost
}
func (s *Service) Bring(ctx context.Context, tx pgx.Tx, b *Brought, covered string, user string) (id int64, err error)
func (s *Service) Rebring(ctx context.Context, tx pgx.Tx, id int64, b *Brought, covered string, user string) (changed bool, err error)
func (s *Service) AddType(ctx context.Context, tx pgx.Tx, name, units string, archived bool) (int64, error)
func (s *Service) AddPolicy(ctx context.Context, tx pgx.Tx, kind int64, name, word string) (int64, error) // manual or discretionary
```

- **`GiveFrom`** gives a policy to someone who has none in its category. `earning` is the first day that BambooHR hasn't credited; for a policy that doesn't accrue it is ignored. With `first = max(earning, hire date)`: if they are hired on `first`, `starts = first` and `paid` is empty, so a whole first period counts as for anybody new. Otherwise `starts = min(today, first - 1 day)`, not before the hire date, and `paid = first - 1 day`. So a period that began before is paid in part, and a cut on the day after the balance counts. Then it settles.
- **`Match`** settles, adds the entries until today, and writes an `opening` on today with the difference. 0 writes nothing. A `discretionary` policy is an error of the caller.
- **`Bring`** writes a request with `imported`, `created_at` from `Created` at noon in the company's time zone, and no approval. Approved: days until `covered` are `covered` and write no entry, later ones are taken. `covered` `""` is that none are. It settles afterwards.
- **`Rebring`** makes it the same as `b`, if it differs. First entries are added that bring each day of what it took back to 0, by the entries that it has. Then its days are written again, and those after `covered` are taken. A day that was taken with an entry before and is the same stays as it is.
- **`giveBack`** writes days that aren't covered as now, and the sum of the covered ones as one entry `returned` on today. Canceling, and replacing when approved, go through it already.
- **`counted`** sees the same: for a request that is skipped or waits to be replaced, covered days come back today and not on their own day.
- **"Used"** in `balances` is the sum of `used` entries plus the covered days of approved requests in that year until that day. `returned` and `opening` don't count.
- The request in our API has `imported`. The entry dialog shows `entryKind.opening` with the sentence of the spec on the first one and "Matched to BambooHR" on later ones, and `entryKind.returned`. The list shows "Imported from BambooHR".

- [ ] **Step 1: Failing tests** in `internal/timeoff/bring_test.go`, with a fixed day of the company:
  - `TestGiveFrom`: moved on Mar 1, 15 and 31 with a monthly policy of 2 days that credits early and late, with and without a whole first period: what is earned in March is 2, 2 · 17/31 or 0 by `earning`, never more; a hire on Mar 20 and one on Apr 10; a balance of 15 on Dec 31 with 5 to carry is 5 on Jan 1; on Jan 1 itself it stays 15 until the next year.
  - `TestMatch`: first 12.5, then the same again adds nothing, then 11.25 adds -1.25; below zero; -60000 to 60000; a policy with a highest balance, whose next credit counts the opening.
  - `TestBring`: days before, on and after the day; canceled here afterwards: the covered days are back today in full, though the balance was at its limit at the last cut, and later ones on their days; replaced here; "used" before and after; `Rebring` with other days, other amounts, canceled, and without a change.
  - `TestTimeOffRequests` in `internal/server` gets one imported request: the list names it as imported, and no mail and no notification is there.
- [ ] **Step 2:** `go test ./internal/timeoff -run 'TestGiveFrom|TestMatch|TestBring'`. Expected: FAIL, undefined.
- [ ] **Step 3:** The migration, `bring.go`, and the changes to what is there. `addType` and `addPolicy` use the new functions.
- [ ] **Step 4:** The same, all of `./internal/timeoff`, and `go test ./internal/server -run 'TestTimeOff|TestAccrual|TestLogHasEveryTable|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Balances and requests from somewhere else`.

### Task 3: The report on time off

**Files:** Create `internal/imports/{away,away_report}.go`, `internal/server/away_import_test.go`. Modify `internal/imports/imports.go`, `api/own.json`.

**Interfaces:**

```go
type AwaySnapshot struct {
	Site, Day string
	Notes     bool // whether they were asked for
	Types     []bamboohr.AwayType
	Policies  []bamboohr.AwayPolicy
	People    []AwayPerson // ID, Balances, Policies, Hidden
	Requests  []bamboohr.AwayRequest
	Holidays  []bamboohr.Holiday
	Read      struct{ TimeOff, Holidays bool } // what was ticked
}
type AwayChoices struct {
	Types    map[string]string // BambooHR's id to ours, "new" or ""
	Policies map[string]PolicyChoice
	Holidays bool
	Gaps     bool
	Seen     string
}
type PolicyChoice struct {
	To      string // our id, "new", "keep" (a policy by hand for one that accrues) or ""
	Earning string // the first day that time is earned here, for one of ours that accrues
}
```

- `GET /imports/bamboohr/parts` answers `{site, people: [id], last: {people, timeOff, files}, can: {timeOff, newTypes, holidays, files}, from}`. `people` are BambooHR's ids that are noted, `from` is the earliest hire year. With no person noted `people` is empty, and the page doesn't open parts 2 and 3.
- `POST /imports/bamboohr/time-off/report` takes `snapshot` and answers what the page shows: how many people, requests by state, holidays; `suggested AwayChoices`; `ours` (categories with units, and policies with kind); and the gaps: `strangers`, `hidden` people, `lacking` (a policy without a balance), `unseenRequests` (used this year, but no approved request this year), `waiting` (person, category, days), `oddRequests` (days don't add up), `noNotes`.
- Suggested: a category by its noted id, else by the same name without case and the same units, else `new` for whoever may, else `""`. A policy by its noted id, else by name and kind in that category, else `new` if it isn't accruing, else `""`, which has to be answered. `Earning` is the day after `Day`.
- A category that only requests have is in the report as deleted there.
- The snapshot is checked like in `readSnapshot`: ids are digits and there once, days are dates, amounts match `^-?\d{1,5}(\.\d{1,4})?$`, a person is there once. An account without noted people is 409 with the reason `people`.

- [ ] **Step 1: Failing tests** `TestAwayReport` (each gap above with one person, and the suggestions, also after a renaming here), `TestAwaySnapshot` (each refusal), `TestAwayParts` with someone who isn't allowed.
- [ ] **Step 2:** `go test ./internal/server -run TestAway`. Expected: FAIL, 404.
- [ ] **Step 3:** Snapshot, report, parts.
- [ ] **Step 4:** `go test ./internal/server -run 'TestAway|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Say what was found of time off`.

### Task 4: The import of time off and holidays

**Files:** Create `internal/imports/away_run.go`, `internal/calendar/put.go`. Modify `internal/imports/imports.go`, `internal/server/{server.go,away_import_test.go}`, `api/own.json`.

**Interfaces:**
- `func (s *calendar.Service) Put(ctx context.Context, tx pgx.Tx, id int64, h *Holiday) (now int64, changed bool, wrong map[string]string, err error)`. `id` 0 adds one.
- `imports.Service` gets `TimeOff *timeoff.Service` and `Calendar *calendar.Service`.
- `POST /imports/bamboohr/time-off/preview` and `POST /imports/bamboohr/time-off` take `snapshot` and `choices` and answer:

```go
type AwayResult struct {
	Made     []Made       // categories and policies
	People   []AwayChange // Source, Name, Categories []CategoryChange, Requests []RequestChange
	Holidays []HolidayChange // Name, Date, What, Problem
	Same     int
	Linked   bool
	Digest   string
}
type CategoryChange struct {
	Type, Policy          string
	Given, Kept           bool   // a policy was given, or theirs of here was kept
	Before, Added, After  string
	Next                  *struct{ Date, Amount string } // the first time that is credited
	Problem               string // noBalance, otherKind, canceledHere, noPolicy, or ""
}
```

- Order for each person, who is locked, in the order of our ids: policies, requests, `Match`. All in one transaction with the lock `serenehr.import` of I1 and its limit of 4 minutes.
- **A category of a person is left as it is,** with its requests, if the person is hidden, or has a policy there without a balance (`noBalance`), or if one of the policies has no limit and the other has (`otherKind`).
- **`canceledHere`:** if an imported request is approved there and is `canceled`, `denied` or `superceded` here, `Match` isn't called for that category, and requests that are new then get `covered` `""`.
- **Without a policy there** only requests that ended by `Day` come, covered. Later ones are listed with `noPolicy`.
- **A request** is found by its noted id, else by person, category, state, days and amounts, if exactly one on each side fits and ours isn't noted for another. Otherwise approved ones after `Day` go through `takenDay`, which leaves them out with `taken` and the day. `requested` ones are never written.
- **A holiday's** list ids are found among the noted choices of the kind `choice` whose source ends in `/<id>` and whose choice here is of a list that `Holiday.check` takes. None, or several different ones, leave the holiday out with `audience`. So does a person who isn't noted.
- The digest is over the result, the choices and the snapshot, as in I2.
- The list of imports says `timeOff`, with people who changed as `changed`.

- [ ] **Step 1: Failing tests** in `away_import_test.go`:
  - `TestAway`: an account with four people, hours and days; preview and import say the same; each balance and "used" is BambooHR's through `/api/v1/employees/{id}/time_off/calculator?precision=4`; a second run changes nothing, and the same request sent twice is 409 with a preview in which nothing changes; no mail, no notification.
  - `TestAwayAgain`: a new request, one canceled there, one with other days, another balance, an adjustment here: the end is BambooHR's balance. One canceled only here: its days stay, and it is listed.
  - `TestAwayLeftOut`: each `Problem`, a waiting request, a taken day, a deleted category, somebody who left.
  - `TestAwayDay`: the day is yesterday: 409 `day`, and nothing is written.
  - `TestAwayHolidays`: each mode, pay by status, a department and a person that aren't here, a correction, one that is here by hand.
  - `TestAwayAccess`: no `employees.add`, no time off for everyone, no `timeoff.manage`, no `holidays.manage`, each at the preview and at the import.
- [ ] **Step 2:** `go test ./internal/server -run TestAway`. Expected: FAIL, 404.
- [ ] **Step 3:** The import.
- [ ] **Step 4:** `go test ./internal/server -run 'TestAway|TestHoliday|TestTimeOff|TestAccount|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Import time off and holidays`.
- [ ] **Step 6:** An outside review (Codex, read-only) of Tasks 1 to 4, with the Review Focus. Fix what is important test-first and commit.

### Task 5: The pages for time off

**Files:** Create `web/src/imports/away/{AwayPage,WhatStep,ReportStep,ChoicesStep,PreviewStep}.vue`, `reading.ts`, `reading.test.ts`, `web/src/imports/PartsPage.vue`, `web/src/imports/patient.ts`, `web/e2e/away-import.spec.ts`. Modify `web/src/router.ts`, `web/src/imports/account/reading.ts`, locales.

**Interfaces:**
- `/people/import/bamboohr` shows the three parts with when each was last done. The pages are `/people/import/bamboohr/{people,time-off,files}`. A part that can't be opened says why in place of its button.
- `patient.ts` gets what `reading.ts` has for waiting, trying again and stopping: `export async function patiently<T>(ask: () => Promise<Reply>, on: (waiting?: number) => void, signal: AbortSignal): Promise<T>`, `Stopped`, `Reply`. `account/reading.ts` uses it, and its tests stay as they are.
- `readAway(ask, plan, on, signal)` reads types, then each noted person, then the years from `from` to two from now, then holidays. A request that came before is dropped by its id. What is done stays in the plan.
- The key is dropped when reading ends. Steps, late answers, Back, the warning before closing and ids for focus are as in `AccountPage.vue`. `ConnectStep` and `ReadStep` of I2 are used.
- The choices step names for each policy what it does. "Keep the balance only" has the warning of the spec beside it, and the report after the import has it again with the names of the policies. A link leads to `/time-off/policies` in a new tab.

- [ ] **Step 1: Failing tests** `reading.test.ts` (order, a request in two years, waiting, going on after a break, the size), `away-import.spec.ts` with made-up answers for reading and our real server for the rest: the whole way; a policy that isn't answered; the gaps' tick; midnight; the parts before anybody is there; the entry and the request on the person's page afterwards; Hebrew and dark; someone who isn't allowed.
- [ ] **Step 2:** `npx vitest run src/imports` and the browser test. Expected: FAIL, no such page.
- [ ] **Step 3:** The pages and texts.
- [ ] **Step 4:** The same, with `account.spec.ts` and `imports.spec.ts`, on desktop and phone, `npm run typecheck`, `npm run check:locales`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Import time off in the browser`.

### Task 6: Copying files

**Files:** Create `internal/bamboohr/files.go`, `internal/files/bring.go`, `internal/imports/files.go`, `internal/server/files_import_test.go`. Modify `internal/bamboohr/{client,service}.go`, `internal/files/files.go`, `internal/server/server.go`, the fake, `api/own.json`.

**Interfaces:**
- `func (c *Client) File(ctx context.Context, site, key, person, file string, most int64) ([]byte, error)`: `open` with `Accept: */*` and 4 minutes. More than `most` is `tooLarge`; fewer bytes than `Content-Length`, or an end halfway, is `down`.
- `func (s *files.Service) Transfer(w http.ResponseWriter, r *http.Request, v *access.Viewer) (release func(), err error)` is `acquireTransfer`. `func (s *files.Service) Bring(ctx context.Context, tx pgx.Tx, v *access.Viewer, f Brought) (int64, error)` with `Brought{Employee, Category int64; Name, OriginalName, Created string; Share bool; Data []byte}`. `saveUpload` uses it too. It refuses an archived category and cleans the names.
- Routes, all for an administrator, under `/api/serenehr/1/imports/bamboohr/files`:

| Route | Body | Answer |
|---|---|---|
| `POST /list` | `site, key, person` | `{categories: [{id, name, files: [{id, name, originalName, size, created, shared}]}], hidden}` |
| `POST /overview` | `site, files: [{id, size, category}]` | `{here, deleted, changed: [id], categories: {id: ours}}` |
| `POST /categories` | `site, categories: {id: {to, name, medical}}` | `{categories: {id: ours}}` |
| `POST /copy` | `site, key, person, file: {id, name, originalName, size, created, shared, category}` | `{copied: bool}` |
| `POST /done` | `site, copied, leftOut` | adds a line to the list of imports |

- `/categories` notes each in `imported_ids`. `to` is our id or `new`. `medical` must be there: `true` only goes to a medical category, and `new` makes one of that kind. A category that is noted isn't asked about again.
- `/copy`, in this order: the person and the category are noted and the category isn't archived; size over 25 MiB is `tooLarge` and 0 is `empty` without asking BambooHR; a noted file is `{copied: false}`; the slot of an upload; the bytes, whose number must be `size`, else `otherSize`; then one transaction that first puts the row into `imported_files` with `ON CONFLICT DO NOTHING`. If no row went in, nothing else does, and it is `{copied: false}`.
- When the account gets another name in I2, `imported_files` changes with `imported_ids`.
- No error has a name of a file.

- [ ] **Step 1: Failing tests** `TestFilesImport`: the whole way, with the bytes, name, day and sharing of each; the same again copies nothing; two at once leave one; deleted here, or the person deleted and imported again: it doesn't come back; renamed and moved here: it stays; another size in the list. `TestFilesRefused`: 26 MiB that says it is 1, empty, 404, 403, cut off, a redirect, a name `../../a<U+202E>.pdf`, an archived category, medical files to an ordinary category, no answer about medical. `TestFilesAccess`: HR with `*` and with `files.manage` gets 403 for each route. `TestFilesQuiet`: the key and the names are in no table but `employee_files`, no log and no error.
- [ ] **Step 2:** `go test ./internal/server -run TestFilesImport`. Expected: FAIL, 404.
- [ ] **Step 3:** Reading, storing, routes.
- [ ] **Step 4:** `go test ./internal/server -run 'TestFiles|TestEmployeeFiles|TestBambooHR|TestAccountRenamed|TestContract'`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Copy files from a BambooHR account`.

### Task 7: The pages for files

**Files:** Create `web/src/imports/files/{FilesPage,CategoriesStep,OverviewStep,CopyStep}.vue`, `copying.ts`, `copying.test.ts`, `web/e2e/files-import.spec.ts`. Modify `web/src/router.ts`, locales.

**Interfaces:**
- `copyAll(ask, files, on, signal): Promise<{copied: number; failed: {id: string; reason: string}[]}>`. One at a time. `busy` and `down` wait as in `patiently`; after three times `down` the file is in `failed` and the next one comes. `key` stops everything. Called again with the same list it goes on with those that aren't copied.
- The key is dropped when everything is copied, and when the page is left. Closing the tab while it copies asks first.
- Megabytes are shown with the numbers of the language. A list of failed files has a pager of 100.

- [ ] **Step 1: Failing tests** `copying.test.ts` (one that fails among three, waiting, stop and go on, a refused key) and `files-import.spec.ts` with a made-up list and answers of `/copy` for the progress, and our real server for categories and overview: the question about medical files, its warning, Stop and Continue, "Try again", nobody but an administrator, Hebrew and dark.
- [ ] **Step 2:** `npx vitest run src/imports/files` and the browser test. Expected: FAIL.
- [ ] **Step 3:** The pages and texts.
- [ ] **Step 4:** The same, `npm run typecheck`, `npm run check:locales`. Expected: PASS.
- [ ] **Step 5:** Commit `I3: Copy files in the browser`.

### Task 8: Documents, timing and the end

- [ ] **Step 1:** `docs/compat/decisions.md` from 133: one opening entry with the difference; covered days and when they come back; policies matched and not copied; waiting requests stay; files never come back; administrators only for files. `docs/known-gaps.md`: no schedules, no waiting requests, no notes unless ticked, who approved, a redirect of a file isn't followed and wasn't seen with a real account, T2's and I1's lines about time off and files. `CHANGELOG.md`, `README.md`.
- [ ] **Step 2:** By hand with made-up people on a temporary database: preview and import of time off for 200 and 2,000 (3 categories, 20 requests each), and 200 files of 1 MiB. Over 2 minutes for 2,000: load entries and rules for everyone at once. The numbers go into the pull request.
- [ ] **Step 3:** An outside review (Codex, read-only) of the whole branch with the Review Focus. One pass of fixes, each test-first.
- [ ] **Step 4:** Push, open the pull request with `Closes #39`, wait with `gh run watch`, merge when `gate` is green.
