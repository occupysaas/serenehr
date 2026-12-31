# I1 Import People from Files Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Someone who adds employees puts a whole company in from one CSV file, sees every change beforehand, and can run it again without duplicates.

**Architecture:** A new package `internal/imports`. Reading the file (`table.go`), matching and interpreting it (`match.go`, `written.go`) don't touch the database. `run` then does the whole import in one transaction through the code that adds and changes people today, with a savepoint for each person; a preview is the same `run`, rolled back. The browser sends the file with each step, and the server keeps nothing of it.

**Tech Stack:** Go 1.27 (`encoding/csv`, `golang.org/x/text`, which we have), pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2026-12-31-i1-import-files-design.md](../specs/2026-12-31-i1-import-files-design.md)

## Global Constraints

- At most 10 MiB, 5,000 people, 200 columns. More is 413 for the size and 400 for the rest, with the limit in the text.
- It takes `employees.add`, else 403. Only fields where `v.Field(0, f) == access.Edit` can be matched; another one in the choices is 403.
- A person is imported as a whole or not at all, except for the manager, which can be missing with a note.
- An empty cell, and "No access" from our own reports, change nothing.
- One import or preview at a time: `pg_try_advisory_xact_lock`, else 409 "Another import is running." The transaction ends after 4 minutes, before the server's limit of 5.
- Neither values nor the file's name are stored or written to the server's own log.
- Everything is under the name of the importer in the log. No account, email, notification or approval comes from an import.
- Interface texts in en, de, fr, pt-BR and he.
- The migration is `0020`, or the next free number. Decisions start at 118.
- **Locally run only the tests that a step names. The whole suite runs in GitHub Actions at the end.**
- Commits are signed off. No test measures time.

## Review Focus

1. A column for the phone has `'+1 555 0100` from our own export: the apostrophe goes, and a name such as `'t Hart` keeps its own (Task 1).
2. Excel wrote the employee number `007` as `7`: the preview shows a new person with the same name as one who is here, and holds them back (Task 2).
3. The file has the importer's own line with an earlier last day: they'd lose access at once. The preview shows it like any change, and the import finishes (Task 3).
4. Someone clicks "Import" twice, or the answer is lost and they try again: the second run finds everything the same (Task 2).
5. The file has a hire date in the future, or an effective date before the hire date: both work as when typed in by hand (Task 3).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0020_imports.sql` | `imports(id, user_id, at, added, changed, same, left_out, columns jsonb)` |
| `internal/employees/write.go` | `Add` and `Change`, moved out of `create` and `update` |
| `internal/imports/table.go` | Bytes to lines: encoding, separator, limits |
| `internal/imports/match.go` | Columns to fields, in five languages |
| `internal/imports/written.go` | How dates and amounts are written |
| `internal/imports/run.go` | The import: who is who, values, savepoints, result |
| `internal/imports/managers.go` | Managers, from the top down |
| `internal/imports/imports.go` | Service, routes, reading the upload |
| `internal/server/imports_test.go` | Tests through HTTP |
| `web/src/imports/*.vue`, `web/e2e/imports.spec.ts` | Page and steps |

---

### Task 1: Reading a file and matching its columns

**Interfaces:**
- Produces, in `internal/imports`:
  - `type Table struct { Header []string; Lines []Line }`, `type Line struct { Number int; Cells []string }`. `Number` is the line in the file, also after cells with line breaks.
  - `func ReadTable(data []byte) (*Table, error)`: the error is an `*httpapi.Error` that names the line.
  - `func suggest(cat *fields.Catalog, header []string, earlier map[string]string) []string`: a target for each column, or `""`. No target twice; the first column wins.
  - Targets are field names, and four of our own: `jobDate`, `payDate`, `statusDate`, `manager`. `status` and `terminationDate` can be matched too, though they can't be written elsewhere.
  - `func dateOrder(values []string) (order string, sure bool)` with `ymd`, `dmy`, `mdy`; `func readDate(text, order string) (string, bool)`; `func decimalMark(values []string) (mark string, sure bool)`; `func readAmount(text, mark string) (string, bool)`, which gives `52000.00 USD`.
- Names are compared without case, accents and punctuation. They come from `Label`, `Name`, `Also`, and `field.*` in the locales through `mail.Translate`. `earlier` goes first.
- The apostrophe goes only when `= + - @` or their wide forms follow, the rule of `harmless` in `internal/reports/export.go`.

- [x] **Step 1: Failing tests** `TestReadTable` (comma, semicolon, tab; UTF-8 with and without mark, UTF-16, Windows-1252 `Müller`; a line break in a cell keeps the numbers right; too few cells are empty ones, too many are an error with the line; blank lines are skipped; no lines, 5,001 people, 201 columns, an open quotation mark; a zero byte), `TestSuggest` (each writable field by its label in each language; `Employee #`, `Reports To`, `supervisorEid`; a custom field; two columns of the same name; an earlier choice), `TestDates` (`2026-12-31`, `31/12/2026`, `12/31/2026`, `31.12.2026`; only `03/04/2026` isn't sure; `31/12` with `12/31` is no order; `30/02/2026` is wrong), `TestAmounts` (`52,000.00`, `52.000,00`, `52 000,00 €`, `$52,000`; only `52.000` isn't sure; `USD 52000`), `TestApostrophe` (`'+1 555`, `'t Hart`).
- [x] **Step 2:** `go test ./internal/imports`. Expected: FAIL, the package doesn't exist.
- [x] **Step 3:** `table.go`, `match.go`, `written.go`. Of the currency signs only `€`, `£` and `$` are read; `$` is the company's currency if that is a dollar, else a problem.
- [x] **Step 4:** `go test ./internal/imports`. Expected: PASS.
- [x] **Step 5:** Commit `I1: Read a file and match its columns`.

### Task 2: Adding and changing people

**Interfaces:**
- Consumes: Task 1.
- Produces, in `internal/employees`:
  - `func (s *Service) Add(ctx context.Context, tx pgx.Tx, v *access.Viewer, body map[string]any, dates map[string]string) (int64, error)`
  - `func (s *Service) Change(ctx context.Context, tx pgx.Tx, v *access.Viewer, id int64, body map[string]any, dates map[string]string) error`
  - `dates` has the day for the tables `jobInfo`, `compensation` and `employmentStatus`. Without one, the rules of today stay. `create` and `update` call these, and their answers don't change.
- Produces, in `internal/imports`:
  - `type Choices struct { Columns []string; Dates, Decimal, Day string; Values map[string]map[string]Value; SameName bool; Seen string }`
  - `type Value struct { Use string; Add, Ends bool }`. A zero `Value` leaves the value out.
  - `type Result struct { Added, Changed, Same, LeftOut int; People []Person; Unclear []Unclear; Digest string }`
  - `type Person struct { Line int; Name, What string; Changes []Change; Problems []Problem; Cells []string }`, `Cells` only for those left out, `What` is `added`, `changed`, `same` or `leftOut`; `Change{Field, From, To}`; `Problem{Field, Code, Value}`, with codes that the interface translates.
  - `func (s *Service) run(ctx context.Context, v *access.Viewer, t *Table, c Choices, keep bool) (*Result, error)`
- `Unclear` lists choices that we don't have, with how many people have them, and dates or amounts that could be read in two ways. While there is any, people with them are left out.
- `Digest` is SHA-256 of `People` without ids. With `keep`, another digest than `Seen` writes nothing and is 409 with the new result.
- Routes under `/api/serenehr/1`, all multipart with `file` and `choices` as JSON: `POST /imports/columns` → header, three values for each column, suggestions, the fields that can be matched; `POST /imports/preview` → `Result`; `POST /imports` → `Result`. `GET /imports` → the last 100, for whoever may import. `api/own.json` gets them, and `npm run generate` in `api/`.

- [x] **Step 1: Failing tests** `TestEmployeesAddChange` (what `create` and `update` answer stays as it is: run the ones that exist), `TestImportPeople` (two new, one changed, one the same; the second run is all the same, also with other case in the email; an empty cell keeps the value; "No access" too), `TestImportWho` (number; email without a number; email while nobody has the number; number and email of two people; found by email with another number; neither; two lines for one; same name held back and then added with `SameName`; `7` for `007`), `TestImportWrongLine` (one wrong email leaves out all of that person and nobody else), `TestImportChoices` (an unknown department is unclear with its count; `Use`, `Add`, left out; `Add` without `lists.manage` is 403; an archived one is unclear; a fixed choice can't be added), `TestImportPreview` (preview leaves every table as it was, compared by counting rows and by `log`, except for what was opened; a change in between is 409 and writes nothing), `TestImportAccess` (an employee and a manager get 403 on all four; someone with `employees.add` but without pay can't match or see pay, and columns with it aren't suggested; signed out 401; old sensitive values are in the log as opened after a preview).
- [x] **Step 2:** `st.sh 'TestImport'`. Expected: FAIL with 404 for the addresses.
- [x] **Step 3:** Move `Add` and `Change` into `write.go`, with the checks inside the transaction. Then `run.go`, `imports.go` and the migration. Each person is `tx.Begin` within the transaction, rolled back on an `*httpapi.Error`; any other error ends the import. A preview saves what was opened after its rollback.
- [x] **Step 4:** `st.sh 'TestImport' 'TestEmployee|TestCustom' 'TestLog|TestHistory'` and `go test ./internal/imports ./internal/employees`. Expected: PASS.
- [x] **Step 5:** Commit `I1: Import people with a true preview`.

### Task 3: Days, leaving and managers

**Interfaces:**
- Consumes: `run`, `Choices.Day`, `Change`, `history.Append`.
- Produces: `func (r *running) managers(ctx context.Context) error` in `managers.go`, called after all people. Its problems have the codes `managerUnknown`, `managerSeveral`, `managerLeftOut` and `managerCircle`, and don't leave the person out.
- Order: a person is ready when their new manager has no change waiting. Those that never become ready are a circle.

- [x] **Step 1: Failing tests** `TestImportDays` (`jobDate`, `payDate`, `statusDate` from the file; without them the hire date for someone new and `Day` for others; the same again adds no row; a row before the newest one goes in between; a hire date to come; a day before the hire date), `TestImportLeft` (termination date alone gives `Terminated` from that day; an ended status with its day; "Inactive" alone is left out with `leftSince`; a new status with `Ends` makes its people inactive; the importer's own last day), `TestImportManagers` (last in the file; by number, email, `Jonas Weber`, `Weber, Jonas`; preferred name; unknown; two with the name; left out; two who swap; a chain of 50 turned round; a circle of three, of which nobody is set and everyone is imported; oneself; the second run sets one who was missing).
- [x] **Step 2:** `st.sh 'TestImport(Days|Left|Managers)'`. Expected: FAIL.
- [x] **Step 3:** The days and leaving in `run.go`, then `managers.go`. A name is looked up once for all, in the database after everyone is in.
- [x] **Step 4:** `st.sh 'TestImport' 'TestHistory|TestEmployee'`. Expected: PASS.
- [x] **Step 5:** Commit `I1: Days, leaving and managers`.

### Task 4: In the browser

**Interfaces:**
- Consumes: the four routes.
- `ImportPage.vue` at `/people/import` holds the file and the choices, and shows `ColumnsStep.vue`, `ValuesStep.vue` and `PreviewStep.vue`. It isn't in the menu: `PeoplePage.vue` has a button "Import" for `employees.add`.
- `leftOut.ts`: `function leftOutFile(header: string[], people: Person[], reason: (p: Problem) => string): Blob` makes the file of those left out, with the marks against formulas and the reasons in a last column. The cells come from `Person.Cells`, so that the browser needs no CSV reader of its own.

- [x] **Step 1: Failing tests** `leftOut.test.ts` (quotation marks, line breaks, `=1+1`, a mark for UTF-8) and `imports.spec.ts`: choose a file, change one column, answer the values (a new department, a new status that ended, the order of dates), see the preview with someone added, changed and left out, import, read the result, save the file of those left out; the same file again says that all is the same; a change in between shows the new preview; leaving the page with a file asks first; an employee has no button and gets "no access" at the address; German and Hebrew, dark, phone, aligned inputs; more than 100 people are on pages.
- [x] **Step 2:** `web.sh imports` and `npx vitest run src/imports`. Expected: FAIL, no page.
- [x] **Step 3:** The components, the route and the texts. Errors of a step appear in it, and the file stays chosen.
- [x] **Step 4:** `web.sh 'imports|people'`, `npm run typecheck`, `npm run check:locales`, `npx vitest run src/imports`. Expected: PASS.
- [x] **Step 5:** Commit `I1: Import people in the browser`.

### Task 5: Our own exports, documents and the pull request

- [x] **Step 1: Failing test** `TestImportOwnExport`: a list with every writable field and the manager, exported in each of the five languages, comes back with everyone the same. Decide from what fails: names of columns and choices are translated in `match.go`, and the two columns that an amount has there become one value.
- [x] **Step 2:** `st.sh 'TestImport'`. Expected: FAIL, then PASS after the fix. Commit `I1: Files from our own reports`.
- [x] **Step 3:** `TestLogHasEveryTable`: `imports` "is itself the list of who imported what, and each change is in the log". `scripts/smoke-upgrade.sh`: `GET /api/serenehr/1/imports` for versions that have it.
- [x] **Step 4:** 5,000 made-up people from a script in the scratchpad, on the temporary database: note how long the import and a colleague's change meanwhile take, in the pull request. If it is over 2 minutes, load the choices and people once instead of for each line.
- [x] **Step 5:** Decisions from 118 on (who is who, whole people, empty cells, the day, managers, nothing stored), `docs/known-gaps.md` (no Excel files, one line for each person, not tried with a real BambooHR export), `CHANGELOG.md`, and the README's list of what there is.
- [ ] **Step 6:** Commit, one fresh review of the branch, fix what matters test-first, open the pull request with `Closes #37`, merge when `gate` is green.
