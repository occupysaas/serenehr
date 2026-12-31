# I2 Import from a BambooHR Account Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A company brings its people, their whole history and its own fields over from BambooHR with an API key, sees every gap and every change beforehand, and can run it again without anyone or anything being there twice.

**Architecture:** `internal/bamboohr` only reads: each request of the page becomes one request to BambooHR, and its answer goes back in a form of our own. The page collects them into a snapshot and sends that with the report, the preview and the import. `internal/imports` writes: people and their fields go through I1's `running` with a line made for each person, then rows, then managers, in the same transaction.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2026-12-31-i2-import-bamboohr-design.md](../specs/2026-12-31-i2-import-bamboohr-design.md)

## Global Constraints

- The key is in the body of our own requests, never in an address or header of them. It isn't in a log, an error, the database or the browser's storage. It is dropped when reading ends.
- Only `https://<name>.bamboohr.com`, name `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$` after lowering. No redirect is followed. Basic sign-in with the key as name and `x` as password, `Accept: application/json`.
- Only the operations `list-fields`, `list-tabular-fields`, `list-list-fields`, `list-employees`, `get-employee-table-data` with `all`, and `get-employee`. No filter and no sort. One at a time.
- At most 2,000 people and 32 MiB for a snapshot, 16 MiB and 60 seconds for one answer of BambooHR.
- A value that isn't there is not the same as an empty one. In JSON the first is a missing key and the second is `null`. A missing one changes nothing. An empty one in a row that came from BambooHR empties that column too. An empty field of a person leaves ours, and the preview says so with `emptyThere`.
- Never asked for and never accepted: `ssn`, `sin`, `nin`, `nationalId`, `ein`, the tables `employeeCreditCards` and `employeePassports`, and in every table a column with one of these names. BambooHR sends whole tables, so our server takes such columns out before the page gets the answer.
- BambooHR's ids are never used as ours. They become ours only through what was noted for them, in this import or before.
- It takes `employees.add`, else 403. A field takes `Edit` for everyone, a table `Edit` for everyone on all its columns, a new field or table an administrator. All of it is checked again for each request.
- A preview leaves nothing. An import that would do something else than its preview is 409 with the new one.
- Interface texts in en, de, fr, pt-BR and he. The migration is `0021`, or the next free number. Decisions start at 124.
- **No test and no agent uses a real account or the network.** No test measures time.
- **Locally run only the tests that a step names, one part at a time if they need the database.** The whole suite runs in GitHub Actions at the end. Commits are signed off.

## Review Focus

1. BambooHR writes a day that isn't there as `0000-00-00`: it is empty, not a wrong date that leaves the person out (Task 1).
2. The person who imports is in the account too, with an earlier last day or another manager: the import finishes, and the preview shows it (Task 5).
3. Someone was hired, left and came back: all three statuses come over, and they are active (Task 5).
4. "Import" is clicked twice, or the answer is lost: the second one gets 409 with a new preview in which everything is the same (Task 4).
5. A label, a choice or a comment is longer than we allow: a label is cut, a choice or value is a problem at that person, and nothing fails as a whole (Task 4).

## Files

| File | For |
|---|---|
| `internal/bamboohr/client.go` | One request to BambooHR: address, sign-in, limits, errors |
| `internal/bamboohr/read.go` | The answers in our form; what is never asked for |
| `internal/bamboohr/service.go` | The four reading routes |
| `internal/bamboohr/bamboohrtest/fake.go` | A made-up BambooHR for tests |
| `internal/history/put.go` | A row exactly as it is somewhere else |
| `internal/customfields/create.go` | Making a field or table in somebody else's transaction |
| `internal/store/migrations/0021_imported_ids.sql` | BambooHR's ids of what was imported |
| `internal/imports/snapshot.go` | The snapshot and its checks |
| `internal/imports/report.go` | What was found, what is missing, what goes where |
| `internal/imports/account.go` | The import of a snapshot: routes, new fields, people |
| `internal/imports/ids.go` | Reading and noting BambooHR's ids |
| `internal/imports/rows.go` | History and custom tables |
| `internal/imports/reports_to.go` | Managers and employees in all rows |
| `internal/server/bamboohr_test.go`, `account_test.go` | Tests through HTTP |
| `web/src/imports/account/*.vue`, `reading.ts` | The page's steps, and reading with waiting and going on |

---

### Task 1: Reading from BambooHR

**Files:** Create `internal/bamboohr/{client,read,service}.go`, `internal/bamboohr/bamboohrtest/fake.go`, `internal/server/bamboohr_test.go`. Modify `internal/server/server.go`, `api/own.json` and the generated files.

**Interfaces:**
- `server.Config` gets `BambooHR http.RoundTripper`. Nil is the usual one. Tests give one that leads to the fake. There is no setting for it.
- `func Site(text string) (string, bool)`: takes `acme`, `Acme `, `acme.bamboohr.com` and `https://acme.bamboohr.com/`, and gives `acme`.
- `type Client struct{ Transport http.RoundTripper }`, `func (c *Client) get(ctx context.Context, site, key, path string, query url.Values, into any) error`. `fields` is one value with commas: BambooHR drops repeated ones without a word. An error is an `*httpapi.Error` whose `Fields` have `reason`: `key` (401), `forbidden` (403), `missing` (404), `busy` (429 or 503, and `wait` in seconds from `Retry-After`, a number or a date, at most 600), `moved` (any redirect), `unreadable`, `tooLarge`, `down` (the rest, also no connection). Our status is 422 for `key`, `forbidden`, `missing` and `moved`, 429 for `busy` and 502 for the rest. The text never has anything from BambooHR or the key.
- Routes, all `POST` under `/api/serenehr/1/imports/bamboohr`, body `{site, key, ...}`:

| Route | More in the body | Answer |
|---|---|---|
| `/layout` | | `{site, fields: [Field], tables: [Table]}` |
| `/people` | `fields: [name]`, `cursor` | `{people: [{id, values, held: [name]}], next, total}` |
| `/table` | `table`, `columns: [name]` | `{rows: [{id, person, values}], hidden}` |
| `/person` | `person`, `fields: [name]` | `{values, hidden}` |

- 403 and 404 from BambooHR for one table or one person are a gap, not an error: the answer has `hidden: true` and nothing else. For `/layout` and `/people` they are errors.
- `/people` always asks for `status`, `terminationDate`, `reportsToId`, `jobInformationEffectiveDate`, `compensationEffectiveDate`, `employmentStatusEffectiveDate`, and the current job, pay and status fields too, because Tasks 5 and 6 need them. `photoUrl` is dropped, also from `held`. `total` is `meta.total`, which is for all pages.

- `Field{Key, Name, Label, Type string; Listed bool; Options []Option}`: `Key` is BambooHR's id as text, also `4340.4` or `-12`, `Name` the alias or else the id. `Listed` says that `/people` can give it: it is in `EmployeeOptionalField` or among the fields that are always there, kept as a list in `read.go` with the commit it comes from. `Option{ID, Name string; Archived bool}`.
- `Table{Name, Label string; Columns []Field; Dated bool}`: `Dated` if it has a column `date`. The description gives no label for a table, so it is the name made readable: `employeeEducation` is "Employee education". The page lets an administrator change it.
- Options come from `list-list-fields` by `fieldId`. If that is refused, the layout still comes, with `options: null`.
- What is never asked for is in the layout with `never: true`, so that the report can name it. `/people`, `/table` and `/person` answer 400 for it. What BambooHR sends beyond what was asked for is dropped.
- A value becomes text, a list of texts, or null: a number and a truth value as written, `{currency, value}` as `52000.00 USD`, `""` and `0000-00-00` as null. A missing one stays missing. Anything else is `unreadable`.
- `/people` asks for `page[limit]=250` and passes `meta.page.nextCursor` on as text. It never uses an address from the answer.
- `bamboohrtest.Fake` has exported maps for people, tables, fields and lists, `Hide(person, name string)`, and `Next(func(http.ResponseWriter, *http.Request) bool)` to spoil the next answers. `fake.Transport()` refuses any host but `*.bamboohr.com`. It answers as the description says, in no order for rows.

- [x] **Step 1: Failing tests** `TestBambooHRSite` (the four forms above; refused: empty, `evil.example/`, `localhost#`, `a.b`, `acme.bamboohr.com.evil.example`, `acme:8080`, `-a`, `ä`), `TestBambooHRRead` (all four routes against the fake: an alias that is missing, an amount with its currency, several choices, `0000-00-00`, a hidden field that is in `held`, one that is missing without a word, a second page by its cursor, `fields` with several names, one person and one table that are refused, more in the answer than was asked), `TestBambooHRRefuses` (each reason above, with `Retry-After` as number, date and missing; an error page with a script; a redirect to `http://127.0.0.1`, which must not be called; an answer over 16 MiB; one that breaks off), `TestBambooHRNever` (each name that is never asked for, on each route), `TestBambooHRKey` (after all of these, the key is in none of: answers, the captured `slog` output, any table of the database), `TestBambooHRAccess` (an employee and a manager get 403, nobody signed in 401).
- [x] **Step 2:** `go test ./internal/server -run TestBambooHR`. Expected: FAIL, 404 for the routes.
- [x] **Step 3:** The client, the reading, the routes and their description in `api/own.json`; `npm run generate` in `api`.
- [x] **Step 4:** `go test ./internal/server -run 'TestBambooHR|TestContract'`. Expected: PASS.
- [x] **Step 5:** Commit `I2: Read from a BambooHR account`.

### Task 2: Rows and definitions as they are

**Files:** Create `internal/history/put.go`, `internal/customfields/create.go`, tests beside them. Modify `internal/customfields/{customfields,tables}.go`.

**Interfaces:**
- `func (s *history.Service) Put(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64, date string, values map[string]any) (id int64, changed bool, wrong map[string]string, err error)`
  - `row` 0 adds a row, also if it says what the one before does. It takes nothing from that one: a column without a value is empty.
  - Otherwise it corrects that row of that employee. A column that isn't in `values` stays. What it said before goes to `history_changes`, as with a correction by hand. No difference is `changed == false` and writes nothing.
  - `date` is `""` for a table without dates. Works for built-in and custom tables.
  - An archived choice is allowed. An employee is only taken by our id. Circles aren't looked at: that is Task 6.
  - It doesn't ask for access. The caller has.
- `func (s *customfields.Service) CreateField(ctx context.Context, tx pgx.Tx, label, fieldType string, options []Option) (id int, name string, err error)` and `CreateTable(ctx context.Context, tx pgx.Tx, label, kind string, columns []NewColumn) (id int, name string, columns []MadeColumn, err error)`, with `Option{Name string; Archived bool}`, `NewColumn{Label, Type string; Options []Option}` and `MadeColumn{ID int; Name, Alias string}`. Everything is sensitive and in the group `custom`. `insertCustomField` and `createTableTx` become wrappers in a transaction of their own, and their answers don't change.

- [x] **Step 1: Failing tests** `TestPut` (two rows that say the same are two rows; an empty column doesn't get the value of the row before; an archived choice; a correction is in the history with what was there; the same again changes nothing; a row of another employee is an error; a wrong amount is in `wrong` under its name; a custom table with and without dates) and `TestCreateInTransaction` (rolled back, nothing is left; committed, it is in `fields.Load` with its archived choice; a label that is there already gets a name of its own).
- [x] **Step 2:** `go test ./internal/history ./internal/customfields -run 'TestPut|TestCreateInTransaction'`. Expected: FAIL, undefined.
- [x] **Step 3:** Move what `create`, `update`, `createCustom` and `updateCustom` share into functions that both use. `option` gets a parameter for archived ones.
- [x] **Step 4:** The same, and `go test ./internal/server -run 'TestHistory|TestCustom'`. Expected: PASS.
- [x] **Step 5:** Commit `I2: Put rows and make fields within an import`.

### Task 3: The report

**Files:** Create `internal/imports/{snapshot,report}.go` with tests, `internal/server/account_test.go`. Modify `internal/imports/imports.go`, `api/own.json`.

**Interfaces:**

```go
type Snapshot struct {
	Site   string
	Total  int // how many people BambooHR says it has
	Fields []bamboohr.Field // those that were asked for, and those that are never
	Tables []bamboohr.Table
	People []bamboohr.Person        // ID, Values map[string]any, Held []string
	Rows   map[string][]bamboohr.Row // by table: ID, Person, Values
}
func readSnapshot(data []byte) (*Snapshot, error)

type AccountChoices struct {
	Fields map[string]string      // Field.Key to a target of ours, "new", or "" for left out
	Tables map[string]TableChoice // by Table.Name
	Values map[string]map[string]Value // as in I1, by target
	SameName, Gaps bool // Gaps: import although something is missing
	SameSite string // the other name of the account that the ids here belong to
	Seen string
}
type TableChoice struct {
	To, Label, Kind string            // a table of ours, "new" or ""; the last two are for a new one
	Columns map[string]string // column to ours, "new" or ""
}
type Report struct {
	People, Left int
	Fields []FieldReport // Key, People, Missing, Never
	Tables []TableReport // Name, Rows, Columns []FieldReport, Never
	NoName int           // people whose name is held back
	NotCame int          // Total minus those who came
	NotHere []string     // timeOff, files: what this import never has
	Suggested AccountChoices
	OtherSite string     // if ids from another account are here
}
func report(cat *fields.Catalog, s *Snapshot) Report
func gaps(s *Snapshot) int
```

- `POST /imports/bamboohr/report` with a form that has `snapshot`, answers a `Report`. The two parts of the form are `snapshot` (32 MiB) and `choices` (2 MiB).
- `readSnapshot` refuses with 400 and a reason: a name of an account that isn't one, an id of a person or a row that isn't digits or is there twice (people, or rows of one table), a field's key twice, a row of somebody who isn't there, a value that isn't text, a list of texts or null, more than 2,000 people, a value of something never asked for (its name alone may be there, for the report; found by name, and by a label that says `SSN`, `Social Security`, `SIN`, `NIN` or `National ID` as words of a field with a standard name).
- `Missing` counts people or rows that lack the key. A field in `Held` counts as missing too. A gap is: any `Missing`, a table without rows, `NoName`, `NotCame`.
- Suggestions: BambooHR's name is one of `Name` or `Also` of a field of ours. `state` in a table and names of columns are looked up in that table first. `reportsTo` in `jobInfo` and `supervisor` are the manager. These are guesses that only count inside their table. `compensation`: `rate` is `payRate`, `type` is `payType`, `reason` is `compensationChangeReason`, `comment` is `compensationComment`. `employmentStatus`: `status` is `employmentHistoryStatus`, `terminationTypeId` is `terminationType`, `terminationReasonId` is `terminationReason`, `comment` is `employmentStatusComment`. `date` or `effectiveDate` in a built-in table is the day, and the page asks for the day's column if neither is there. Everything else is `"new"` if we have its type, or `""`. Nobody but an administrator gets `"new"`.
- What follows from other values is `""`: `age`, `tenure`, `isManager`, `displayName`, `firstNameLastName`, `bestEmail`, `status`, and names that end in `Id` beside one without it. These can't be `"new"` either: that is 422. `status`, `terminationDate`, the three effective dates and `reportsToId` are used by Tasks 5 and 6 and aren't offered. `Kind` is `history` with a column `date`, else `grid`.

- [x] **Step 1: Failing tests** `TestSnapshot` (each refusal above, and one that is fine) and `TestReport` (one hidden cell in pay is `Missing` 1; a hidden field for one person; an empty table; a name held back; 3 of 4 people came; an empty value is no gap; the suggestions for the fields of the fake, for an administrator and for HR), `TestAccountReport` through HTTP (a snapshot read from the fake with the four routes; 403 for an employee; it writes nothing: `s.tables()` before and after).
- [x] **Step 2:** `go test ./internal/imports -run 'TestSnapshot|TestReport'` and `go test ./internal/server -run TestAccountReport`. Expected: FAIL.
- [x] **Step 3:** Both files, the route and its description.
- [x] **Step 4:** The same with `TestContract`. Expected: PASS.
- [x] **Step 5:** Commit `I2: Say what was found and what is missing`.

### Task 4: People and their fields

**Files:** Create `0021_imported_ids.sql`, `internal/imports/{account,ids}.go`. Modify `run.go`, `who.go`, `imports.go`, `internal/server/log_test.go`, `api/own.json`.

**Interfaces:**

```sql
CREATE TABLE imported_ids (
    site        text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('person', 'row', 'field', 'table', 'column', 'choice')),
    source      text NOT NULL, -- BambooHR's: 12, jobInfo/77, 4340, customCerts, customCerts/4341, 4340/9
    ours        text NOT NULL, -- our id, or the name of a field, table or column
    employee_id bigint REFERENCES employees ON DELETE CASCADE,
    PRIMARY KEY (site, kind, source),
    CHECK ((employee_id IS NOT NULL) = (kind IN ('person', 'row')))
);
CREATE INDEX imported_ids_employee ON imported_ids (employee_id);
ALTER TABLE imports ADD source text NOT NULL DEFAULT 'file' CHECK (source IN ('file', 'bamboohr'));
```

- Routes `POST /imports/bamboohr/preview` and `POST /imports/bamboohr`, a form with `snapshot` and `choices`, answering I1's `Result` with more in it. `GET /imports` gets `source`. Gaps without `Gaps: true` are 422 on both, and `OtherSite` without an answer too: `SameSite` is that name, or `"-"` for another company.
- `Person` gets `Rows []RowChange`, `Source string` (BambooHR's id). `RowChange{Table, Date string; What string; Changes []Change; Problems []Problem}` is filled in Task 5. `Result` gets `Made []Made{Key, Label, Table string}`: what is new.
- `type ids struct{...}` with `func loadIDs(ctx context.Context, tx pgx.Tx, site string) (*ids, error)`, `find(kind, source string) (ours string, ok bool)`, `note(ctx context.Context, tx pgx.Tx, kind, source, ours string, employee int64) error`. With `SameSite`, the old ids are moved to the new name first. An id whose person, row or field is gone counts as not there.
- `running` gets `account *account`, which is nil for a file. `account` makes a `Table` for I1's code: one column for each matched field without a table (job, pay and status never go this way, because `Append` would add rows of its own, and I1's `managers` isn't called), one line for each person, numbered by place, and always the ISO form of dates with `Dates: "ymd"` and `Decimal: "."`. `r.who()` asks the ids first. A person without number and email is then new instead of `noKey`. A noted id wins over number and email, but if those belong to somebody else the person is left out with `twoPeople`.
- New fields and tables are made first in the transaction, and `v.Catalog` is loaded again from it into a copy of `v`. In results, choices and the digest a new field is `new:<Key>`, because its id and name differ from run to run.
- The digest is over the results, whom they are about, and `AccountChoices` without `Seen`.
- Someone whose name is held back is left out with `nameHidden`, also if they are here already.
- A label is cut to 100 characters before a field is made. A choice that is too long is `tooLong` at its people, as in I1.
- An employee in a custom field isn't written here, but in Task 6.
- Choices go by their id in the snapshot's options: what is noted is used, also under another name. Archived ones are added as archived, without I1's `addOption`, which would make them available again, and can still be written for a person or a row that has them. New ones are in `Unclear` as in I1.

- [x] **Step 1: Failing tests** `TestAccountPeople` (from the fake, preview then import: names, contact, address, hire date, custom fields of every type, a new field with an archived choice; `imports` has `bamboohr`; the second run changes nothing), `TestAccountWho` (someone without number and email comes once in two runs; found by number and by email from I1; a new number and address are changes; the id of one and the number of another; two people of theirs who are one of ours; the same name; a person deleted here), `TestAccountRenamed` (a field, a choice and the account get another name), `TestAccountGaps` (refused without the tick; a hidden value leaves ours without a word, an empty one with `emptyThere`; someone whose name is hidden isn't changed), `TestAccountPreview` (`s.tables()` is the same after it; a change in between is 409; two clicks), `TestAccountAccess` (without `employees.add`; HR can't make a field; without `Edit` on birth dates; the old sensitive value is noted as opened; a snapshot forged with a field that is never asked for), `TestAccountLong` (Review Focus 5).
- [x] **Step 2:** `go test ./internal/server -run 'TestAccount(People|Who|Renamed|Gaps|Preview|Access|Long)'`. Expected: FAIL.
- [x] **Step 3:** The migration, then the files. I1's tests must not change.
- [x] **Step 4:** The same with `TestImport`, `TestLog` and `TestContract`, in two commands. Expected: PASS.
- [x] **Step 5:** Commit `I2: Import people from a BambooHR account`.

### Task 5: The whole history

**Files:** Create `internal/imports/rows.go` with a test. Modify `account.go`.

**Interfaces:**
- `func (r *running) rows(ctx context.Context, p *Person, person string, id int64) error`, called in the savepoint of each person after their fields, so that a person is whole or not there.
- `func place(source []int64, linked map[int64]int64, here []int64) map[int64]int64`: for the rows of one day in one table with dates, which of our rows each of theirs is; 0 is a new one. Linked rows keep theirs. If exactly one unlinked row is on each side, they are the same. All others are new, and are added in rising order of BambooHR's id.
- The highest id of a day counts here. If our ids of a day's linked rows aren't in the order of BambooHR's, because one was deleted here or moved to another day, the whole rows change places, with the columns that didn't come, and their links go along. Otherwise nothing is touched.
- A table without dates goes by the noted ids. An unlinked row there that says exactly the same is the same one. All others stay, and theirs are added.
- Manager and employee columns are left out of `Put` here: Task 6 writes them. Until then a new row is empty there, and one that is here keeps what it has.
- An old value of a sensitive column in a `RowChange` is noted with `r.opened.Add`, as in I1's `write`.
- A row without a day in a table with dates, or without a value it needs, isn't written and has the problem `noDay` or `noValue`. The person still comes, as the spec says.
- `What` of a `RowChange`: `added`, `changed`, `notReturned` (it was imported before and didn't come now), `onlyHere` (later than their last and not from BambooHR, so it counts today or will). The last two write nothing. They are only there if the table was read, and appear for whoever may change the table.
- **No rows for someone in a built-in table, but current values in the list:** one row from these, on `jobInformationEffectiveDate`, `compensationEffectiveDate` or `employmentStatusEffectiveDate`, else on the hire date, else the person has the problem `noDay`. Its id is `<table>/now/<person>`. When real rows come in a later run, that row is removed first, with what it said in the history, so it never outlasts the real ones.
- **Leaving:** rows of the status go in as they are. If the list says `Inactive` and no status that ends is in effect today, a row is added on `terminationDate` with the status that I1's `ended()` gives. Without that date the person is left out with `leftSince`. If the list says `Active` but the history ended, the history counts.
- After the rows, today's job title, department, division, location, pay rate and status are compared with the list. A difference is the problem `differs` with the field and BambooHR's value, and doesn't leave the person out.

- [x] **Step 1: Failing tests** `TestPlace` (none here; one each; two each unlinked are all new) and `TestAccountRows` (three jobs, two that say the same, one to come, two on one day sent in both orders; no day; no amount; a comment that is hidden; an archived department; a table of theirs with dates and one without, which keeps its own column `date` and has a row from here that says the same), `TestAccountRowsAgain` (nothing changes; one corrected there, one added, one gone, one deleted here between two others of its day, after which the last one still counts; one moved to another day; one changed here; a comment emptied there; the history shows what was there; the old pay is noted as opened), `TestAccountAfterFile` (I1 first with the same day, and with today: no row twice, the later one is `onlyHere`), `TestAccountLeft` (left with a status, left with only the last day, inactive without a day, came back, the importer's own last day), `TestAccountNoHistory` (pay without rows gives today's as one row; then the key sees the history, and the row from before is gone, also if its day is later), `TestAccountRowsAccess` (who may not change pay gets 403 for matching it, and no `onlyHere` of it).
- [x] **Step 2:** `go test ./internal/imports -run TestPlace` and `go test ./internal/server -run 'TestAccount(Rows|After|Left|NoHistory)'`. Expected: FAIL.
- [x] **Step 3:** `rows.go`.
- [x] **Step 4:** The same with `TestAccount`. Expected: PASS.
- [x] **Step 5:** Commit `I2: Import the whole history`.

### Task 6: Managers and other employees

**Files:** Create `internal/imports/reports_to.go` with a test. Modify `account.go`, `rows.go`.

**Interfaces:**
- `func (r *running) reportsTo(ctx context.Context) error`, after everyone is in. It fills the manager of each job row, and employees in custom fields and tables.
- It writes `manager_id` and the custom values itself, by our id. It never gives a value of BambooHR to `SetManager`, `Put` or `CleanCustomWrite`, which would take their id for one of ours.
- Whom a value means, in this order: an id in the row, through the ids noted for people (`reportsToId`, `supervisorId`, `supervisorEid`); for the row that counts today, `reportsToId` of the list; a name, if exactly one person of the snapshot has it and no name is held back and everyone came. A name is first and last, or preferred and last, or "last, first". Problems: `managerUnknown`, `managerSeveral`, `managerLeftOut`, and `managerUnsure` if not all names could be read. For another employee than a manager the codes are the same.
- A row that has no value for the manager gets none. A row whose key for it is missing keeps ours, and a new one has none.
- Circles only matter for who reports to whom today or later: `circular` looks at no earlier day either. All managers are written, then for today and each later day on which an imported job starts, circles among everyone are looked for with one query. Each imported row in a circle gets back what it had, or nobody, with `managerCircle`. This is done again until there is none, at most twice for each row.

- [x] **Step 1: Failing test** `TestAccountManagers` (by id, where BambooHR's id is also the id of somebody else here; an earlier one by name; a name that two have; a name while another is held back; someone who left; someone left out; two who swapped over the years, which is fine; a circle today; one that starts in the future; no manager in a row after one with a manager gives none; hidden managers on a second run keep ours; an employee in a custom field and in a table; the second run changes nothing).
- [x] **Step 2:** `go test ./internal/server -run TestAccountManagers`. Expected: FAIL.
- [x] **Step 3:** `reports_to.go`.
- [x] **Step 4:** `go test ./internal/server -run 'TestAccount|TestImportManagers'`. Expected: PASS.
- [x] **Step 5:** Commit `I2: Managers from a BambooHR account`.

### Task 7: In the browser

**Files:** Create `web/src/imports/account/{AccountPage,ConnectStep,WhatStep,ReadStep,ReportStep,MatchStep}.vue`, `web/src/imports/account/reading.ts` with a test, `web/e2e/account.spec.ts`. Modify `ImportPage.vue`, `PreviewStep.vue`, `ValuesStep.vue`, `router.ts`, the locales.

**Interfaces:**
- `/people/import` first asks "From a file" or "From BambooHR", as two links. The second is `/people/import/bamboohr`.
- `reading.ts`: `function read(ask: Ask, plan: Plan, on: (p: Progress) => void, signal: AbortSignal): Promise<Snapshot>` with `Ask = (route: string, body: object) => Promise<Reply>`. It goes on after `busy` (what BambooHR says, else 5, 10, 20, 40, then 60 seconds, without an end) and stops after `down` was tried 3 times. It keeps what it has in `plan.done`, so that calling it again goes on. After `key` or `forbidden` that is emptied, because another key can see other things. It stops with `tooLarge` when `total` is over 2,000 after the first page, or what it has is over 32 MiB. `Progress` is `{done, of, waiting?: seconds}`.
- The key is a variable of `AccountPage.vue`, not in a store. It becomes `''` when reading ends or the page is left. The input has `type="password"` and `autocomplete="off"`. After reading, the page says to delete the key in BambooHR.
- `ConnectStep` says that the key needs an administrator who sees every employee and every field.
- `WhatStep` has ours ticked and the others not, one tick for all of them, and a warning at a label that looks like an identity number. Only an administrator can tick the others. What is never copied is listed below with the reason.
- A table isn't asked for if none of its columns is ticked. A label or a column that looks like a licence or passport number has the warning too.
- `ReportStep` shows the report as a table with what this import never has, and the tick "Import although something is missing" if there are gaps. `MatchStep` shows where each field and table goes, and for a new table its name and whether its rows have dates.
- `ValuesStep` and `PreviewStep` are I1's. New choices are set to "Add" at first here, but not new statuses, which need the answer whether the person still works there. `PreviewStep` also shows rows by table and day, and what is new.

- [ ] **Step 1: Failing tests** `reading.test.ts` with a made-up clock (each wait; goes on where it stopped; a page that is there twice; refused key starts again; a refused person doesn't; too many people; too large; stopping) and `account.spec.ts`, which answers the four reading routes in the browser and lets the server do the rest: the whole way with a gap, a new field, a new status and a table; waiting is shown; another key; an administrator and HR; the key isn't in `localStorage`, `sessionStorage`, an address or the later requests; leaving asks first; the second run says that all is the same; German and Hebrew, dark, phone, aligned inputs, a very long name with a script in it.
- [ ] **Step 2:** `npx vitest run src/imports` and `npx playwright test account`. Expected: FAIL.
- [ ] **Step 3:** The components, routes and texts, as the rules in [Working with agents](../../agents.md) say.
- [ ] **Step 4:** The same with `imports`, `npm run typecheck` and `npm run check:locales`. Look at each step in light and dark, on a desktop and a phone. Expected: PASS.
- [ ] **Step 5:** Commit `I2: Import from BambooHR in the browser`.

### Task 8: Documents and the pull request

- [ ] **Step 1:** `TestLogHasEveryTable`: `imported_ids` "only has ids, and each change is in the log". `scripts/smoke-upgrade.sh` still passes with the migration.
- [ ] **Step 2:** 200 and 2,000 made-up people with 5 rows in each table, from a script in the scratchpad on the temporary database. Note preview and import in the pull request. Over 2 minutes for 2,000: load what is asked for each row once instead.
- [ ] **Step 3:** Decisions from 124 on (who asks BambooHR and what stays where; what a missing value means; exact rows and same days; BambooHR's value wins; managers of earlier jobs; an empty field leaves ours; what is never copied; the ids), each with its source. `docs/known-gaps.md`: not tried with a real account, columns of pay and status are guesses, no labels of tables, 2,000 people, the operations for custom fields take no key; and the line of I1 about earlier rows. `CHANGELOG.md`, `README.md`.
- [ ] **Step 4:** Commit, a fresh review of the branch by Codex, fix what matters test-first, open the pull request with `Closes #38`, merge when `gate` is green.
