# R2 Review Cycles Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Somebody sets up a round of reviews with people, questions, scale and dates, looks at it, and starts it. From then on SereneHR knows who writes about whom, and asks only when a person has to decide.

**Architecture:** A new package `internal/reviews`. Tables hold what people chose and what was begun. Who writes what is never stored while a round runs: one pure function, `settle`, works it out from the job history for the list, the counts, the decisions, the start and each writer's own page. Ending a round stores its answer, and opening it again deletes that.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2027-01-01-r2-review-cycles-design.md](../specs/2027-01-01-r2-review-cycles-design.md)

## Global Constraints

- Periods, due dates and "today" are the company's days (`Viewer.Today`). "Works here" is status Active and hired by today. "Has an account" is `employees.user_id IS NOT NULL`.
- 1 to 30 questions, 3 to 5 levels, at most 2,000 people, also after the start. Names of rounds and levels at most 200 characters, questions 1,000, explanations 2,000. Plain text, trimmed.
- An earlier manager: at least **90 days** of the period in sum, both ends counted, or the last day of the period. Today is the last day while the period hasn't ended.
- Running rounds takes `manages(v)`: an administrator, or `reviews.manage` with `View` for everyone on `jobTitle`, `department`, `division`, `location`, `supervisor`, `hireDate` and `employmentHistoryStatus`, and working here. Checked for each request. Else 403. Whoever has the permission without all of that access gets only the names of the missing fields, no round and no number.
- No answer of this package has what somebody wrote, and `reviews.manage` gives no access to it.
- Every change of a round is one transaction that first takes `FOR UPDATE` on its row. R3 takes `FOR SHARE` on it before it saves a first word. Changes of the job history don't take it: who writes isn't stored, so a manager who changes at the same moment counts from the next answer on.
- Questions, explanations and levels are in no log entry and no error.
- No message, email or nightly run. The start dialog says that nobody can write yet.
- Interface texts in en, de, fr, pt-BR and he. The migration is `0023`, or the next free number. Decisions start at 139.
- No required test measures time. **Locally run only the tests that a step names.** `server X` in a step means `go test ./internal/server -run 'X'` with `SERENEHR_TEST_DATABASE_URL`, and `browser X` means `npm run test:e2e -- X` in `web/` with `SERENEHR_DATABASE_URL`, after building the page and the server. The whole suite runs in GitHub Actions at the end. Commits are signed off.

## Review Focus

1. Someone decides "Give to Ivo" on a page that is an hour old, and by now the manager is a third person: 409 with the new situation, nothing is moved (Task 4).
2. Two people start, or one starts while the other changes the questions: one wins, the other gets 409, and the round has one whole set of questions (Task 3).
3. A begun review goes to somebody else and later back to the first writer: their text is there again, and nobody has two reviews (Task 4).
4. Somebody's manager is corrected back in time, after the round started: notes and writers follow, and what was begun stays (Task 2).
5. A person taken out, an employee deleted, or a writer deleted while the round runs: the pages and counts still work, and no one else's review is touched (Task 4).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0023_reviews.sql` | Tables, log and the permission |
| `internal/reviews/reviews.go` | Routes, loading rounds, `manages` |
| `internal/reviews/form.go` | Questions, scale, and their checks |
| `internal/reviews/who.go` | `settle`: who writes what, and what has to be decided. No database |
| `internal/reviews/facts.go` | What `settle` needs, read for everyone or for a few people |
| `internal/reviews/round.go` | Making, changing, starting, ending, opening |
| `internal/reviews/people.go` | The list of people and decisions |
| `internal/reviews/mine.go` | To write, about me, and whether the menu has the page |
| `internal/server/reviews_test.go`, `internal/reviews/who_test.go` | Tests through HTTP, and of `settle` |
| `web/src/reviews/*.vue`, `reviews.ts` | The page and its dialogs |

---

### Task 1: Tables, permission and a draft

**Files:** Create the migration, `reviews.go`, `form.go`, `round.go`, `internal/server/reviews_test.go`. Modify `internal/access/access.go`, `internal/server/server.go`, `api/own.json` and the generated files, `scripts/smoke-upgrade.sh`, `web/src/log/LogPage.vue` and locales for the new permission and log subjects.

**Interfaces:**
- `review_rounds`: `id, name, starts, ends, self_due, manager_due, started_at, ended_at, places jsonb, hired_by date, overall boolean, scale jsonb, version integer, created_by, created_at, changed_at`. `places` is `{"departments": [ids], "divisions": [ids], "locations": [ids]}`, and empty is everyone. The state follows: no `started_at` is a draft, `ended_at` is ended. Checks: `starts <= ends`, `self_due <= manager_due`, no end without a start.
- `review_questions`: `id, round_id, position, text, explanation, required, asks` (`self`, `manager`, `both`), `kind` (`text`, `scale`).
- `review_people`: `round_id, employee_id, single boolean, taken boolean, self boolean DEFAULT true, manager boolean DEFAULT true, chosen boolean DEFAULT false, writer_id, kept_for_id, added_on date, asked_on date, returned_for date`, key `(round_id, employee_id)`. `single` is that somebody added or took out this person, and NULL leaves it to the rule. `taken` is who is in a running round, and NULL in a draft. `chosen` with an empty `writer_id` is a chosen writer who was deleted: nobody can write, and it never falls back to the manager by itself. `writer_id` and `kept_for_id` are `ON DELETE SET NULL`, the other ids `CASCADE`.
- `review_papers`: `id, round_id, employee_id, kind` (`self`, `manager`, `note`), `writer_id, begun_at, done_at, set_aside_at`. Unique `(round_id, employee_id, kind, writer_id)`, and one `manager` paper per person that isn't set aside. `writer_id` is `SET NULL`: a deleted writer's text belongs to the person it is about. R3 writes here, R2's tests insert.
- `review_ended_people`: `round_id, employee_id, stopped`, and `review_ended`: `round_id, employee_id, kind, writer_id`. What `settle` said when the round ended, also for people without a duty. Deleting a person deletes theirs, and deleting a writer leaves the duty without one.
- The log: a trigger function `log_review_round` with the name as the label, and fields `started`, `ended`, `opened`, `withdrawn` for a change of state, else the changed columns. `log_review_person` has the person and the writer in `employees`, and nothing for a row that only the start or the way back to a draft wrote or changed. Questions make the one entry `questions` of the round, by an update of its `version`. Setting a paper aside is an entry with the person and both writers.
- `access.ManageReviews = "reviews.manage"`, before `log.view`. The migration gives it to roles with `everyone`, `*`, `edit`.
- `func manages(v *access.Viewer) bool`, `func missing(v *access.Viewer) []string` with the names of fields.
- `GET /review-rounds` → `{rounds: [{id, name, state, starts, ends, selfDue, managerDue, people, done, duties, decisions}], manage, missing}`, newest first, pages of 50. People and counts come in Task 3.
- `POST /review-rounds` `{name, starts, ends, selfDue, managerDue, questions?, levels?}` → 201 `{id}`. It copies questions, scale and `overall` of the newest round, else takes the suggestions that the page sends in its language.
- `GET /review-rounds/{id}` → all of it with `version`. `PATCH` takes any part with `version`, questions always whole. 409 `changed` for another version, 409 `started` for what can't change anymore. `DELETE` only for a draft.
- `func (f *form) check() map[string]string`, such as `{"questions.3.text": "..."}` with 422.

- [x] **Step 1: Failing tests** in `reviews_test.go`: `TestReviewRoundDraft` (made, copied from the last one, changed, deleted, each limit at its edge and one over, `selfDue` after `managerDue`, a second change with the old version is 409), `TestReviewRoundsManagedBy` (the names of missing fields and nothing else; administrator, HR after the migration, `reviews.manage` with and without `supervisor` for everyone, a manager, a person, someone who left: 403 or 404 for every route), `TestReviewRoundLog` (the name and the fields, and no word of a question in the whole table).
- [x] **Step 2:** `server 'TestReview'`. Expected: FAIL with 404.
- [x] **Step 3:** The migration, the package and the API description. The upgrade check leaves out the new permission as it does `jobs.manage`, and compares it with the roles that have `*`.
- [x] **Step 4:** The same, `TestRole`, `TestLog`, `TestMigrat`, and the generated files. Expected: PASS.
- [x] **Step 5:** Commit `R2: Rounds of reviews as drafts`.

### Task 2: Who writes

**Files:** Create `who.go`, `who_test.go`.

**Interfaces:**

```go
type Kind string // "self", "manager", "note"

type Duty struct {
	Kind         Kind
	Writer       int64
	Begun, Done  bool
}

type Ask string // "noWriter", "noAccount", "nothing", "newManager", "writerGone", "joined", "returned"

type Standing struct {
	In, Stopped bool
	Duties      []Duty // self, manager, then notes by who managed first
	Asks        []Ask
	Manager     int64 // today's, or 0
	Omitted     []Omission // earlier managers who can't write a note: {Writer int64, Reason "left" | "noAccount"}
}

// seen is a short text that changes with everything above, for decisions about an old page.
func (s Standing) seen() string

// settle works out what is to be written about one person on a day.
func settle(r *round, p *choice, papers []paper, f *facts, employee int64, today string) Standing
```

- `facts`: `jobs map[int64][]jobRow` sorted by `(starts, id)`, `here map[int64]bool`, `account map[int64]bool`, `left map[int64]string` with the day on which someone last left and came back after, `since map[int64]string` with the first day of their present time in the places of the round, and `places`. Both only look at rows until today, and of two rows of one day the later one counts. The pages take names from elsewhere.
- **The manager's review, in this order:** a done paper that isn't set aside; a begun one that isn't set aside; `writer_id`; today's manager. Who is found has to be able to write, except for a done paper. If not: `writerGone` for a begun or chosen one, `noWriter` for the manager.
- `newManager`: begun, not done, the writer wasn't chosen, today's manager is another person who can write, and isn't `kept_for_id`.
- `returned`: `left` isn't before `added_on`, the person is here, and `returned_for` isn't `left`. Until then `Stopped`.
- What is done is never asked about, and is a duty also if its writer left.
- **Notes:** everyone with 90 days or the last day, and everyone with a set aside manager's paper, without the writer of the review, the person, and whoever can't write. Begun notes always. Without a manager's review for the person only begun ones, and those of set aside reviews.
- No duties for who is stopped. In a draft every ask stops the start. In an ended round nobody asks `settle`.

- [x] **Step 1: Failing tests** in `who_test.go`, a table each, with made-up rows and no database:
  - `TestWriter`: the manager changed before, on and after the last day of the period; twice; with a later date; back again; a row corrected back in time. Each with nothing begun, begun, and done.
  - `TestChosenWriter`: stays with a new manager and with none, left, without an account, also in a draft.
  - `TestNotes`: 89 and 90 days; 45 and 45 in two parts; one day that is the last; a period that hasn't ended; left; no account; the writer themself; one who began a note and then became the manager; a set aside review, also with only a self-review; who is omitted, and why.
  - `TestAsks`: no manager; a manager without an account; the person without one; neither; a form only for the person, only for the manager; kept for Ivo, and then a third manager; two people who report to each other.
  - `TestStopped`: left, leaves next month, leaving corrected, a correction on the same day, left twice, hired again before and after "go on", taken out.
- [x] **Step 2:** `go test ./internal/reviews`. Expected: FAIL to compile, then FAIL.
- [x] **Step 3:** `settle`. Days of a manager are the overlap of each row with the period, until the day before the next row. Of rows with one day only the last counts.
- [x] **Step 4:** The same. Expected: PASS.
- [x] **Step 5:** Commit `R2: Who writes a review`.

### Task 3: People, preview and start

**Files:** Create `facts.go`, `people.go`. Modify `round.go`, `reviews.go`, `reviews_test.go`, `api/own.json`.

**Interfaces:**
- `func loadFacts(ctx context.Context, db querier, today string, only []int64) (*facts, error)`. `nil` is everyone. At most one query for each table.
- `func standings(ctx context.Context, db querier, r *round, today string, only []int64) (map[int64]Standing, *facts, error)`. In a draft the people are those of the rule and the single ones, and in an ended round the rows of `review_ended`.
- The rule: two departments are either, a department and a location are both; `hired_by` includes the day.
- `GET /review-rounds/options` → departments, divisions, locations that aren't archived. `GET /review-rounds/people?search=` → at most 20 who work here, with `account`.
- `GET /review-rounds/{id}/people?page=&search=&show=decisions` → `{people: [{id, name, jobTitle, in, stopped, duties: [{kind, writer: {id, name}, state}], asks, manager, omitted, otherRounds, seen}], count, decisions, hasMore}`, pages of 100, those with a decision first, then by name. `state` is `open`, `begun` or `done`.
- `POST /review-rounds/{id}/start` `{version}` → 204. 409 `changed`, `decisions` with their number, `empty`, `form` if no question or rating is left, `tooMany`.
- **Starting** sets `taken` and `added_on` for each person in it. Whoever works here, is in the places and isn't in it, by the day of hiring or taken out, gets `taken = false` and `asked_on` of that day, so that they aren't asked about as joiners.
- `joined`: works here, in the places, not taken, and has no row or `since` is after `asked_on`. So someone left out is asked about again only after they moved away and back.
- `/withdraw` `{version}` needs that no paper exists, set aside ones too, else 409 `begun`. It empties `taken`, `added_on`, `asked_on` and `returned_for`, and deletes rows without a `single` or another choice. Then the rule counts again. `/end` and `/open` write and delete the two tables of an ended round.

- [x] **Step 1: Failing tests:** `TestReviewPeople` (rule with two departments, department and location, the hiring day itself, single ones in and out, somebody hired tomorrow, pages, search, another round that runs), `TestReviewStart` (each 409, started, someone moved into the department, someone cut by the hiring day isn't asked about, and is after moving away and back), `TestReviewStartTwice` (two at once, and a start against a change of questions, with `-race`: one wins), `TestReviewWithdrawEndOpen` (with a begun paper; back in a draft the rule is changed, and somebody with a chosen writer who came by the rule is out; ended with someone who left and someone without a writer, who are still listed; a manager changes while it is ended, and counts after opening).
- [x] **Step 2:** `server 'TestReview'`. Expected: FAIL.
- [x] **Step 3:** Loading, the list, and the four changes of state. Counts of the list of rounds come from `standings`.
- [x] **Step 4:** The same with `go test ./internal/reviews`. Expected: PASS.
- [x] **Step 5:** Commit `R2: Start a round with its people`.

### Task 4: Decisions

**Files:** Modify `people.go`, `reviews_test.go`, `api/own.json`.

**Interfaces:**
- `POST /review-rounds/{id}/people/{employee}` `{do, seen, writer?}` → the person as in the list. `do` is `add`, `takeOut`, `leaveOut`, `goOn`, `keep`, `give`, `choose`, `follow` (today's manager again), `selfOnly`, `managerOnly` or `both`.
- `seen` is that of the page, and is compared after the lock. Another one by now is 409 `changed` with the person as they are. A decision about somebody else doesn't matter.
- `add` and `takeOut` set `single` too. `add` and `goOn` are 409 `tooMany` over 2,000.
- `give`, `choose`, `follow` and `selfOnly` set a begun paper of somebody else aside. If the new writer has one that is set aside, it counts again. A begun self-review stays where it is and comes back with `both`. Anything after which something done wouldn't be a duty anymore is 409 `done`, except `takeOut`, which only stops.
- `choose` takes someone who works here, has an account and isn't the person. `choose`, `follow`, `keep`, `give` and `selfOnly` about oneself take an administrator, else 403.
- All of it works in a draft and a running round, where it makes sense, and never in an ended one: 409 `ended`.

- [x] **Step 1: Failing tests:** `TestReviewDecisions` (each row of the spec's table with each of its choices, and it isn't asked again; a third manager is), `TestReviewGiveBack` (given away and back: one paper, the same id, and a note is asked for in between), `TestReviewDecisionOld` (the manager changed since the page was read; two people who choose different writers from the same page), `TestReviewKeepsDone` (each `do` with a done self-review and a done manager's review), `TestReviewFull` (adding at 2,000, and two at once for the last place), `TestReviewOwnWriter` (403 for each, an administrator may), `TestReviewDeleted` (the person, the writer, a chosen writer, an earlier manager. The job history names managers without `ON DELETE`, so the test empties those rows first, as erasing will have to), `TestReviewDecisionLog` (who chose whom).
- [x] **Step 2:** `server 'TestReview'`. Expected: FAIL.
- [x] **Step 3:** One function with a `switch`. It asks `settle` before and after.
- [x] **Step 4:** The same. Expected: PASS.
- [x] **Step 5:** Commit `R2: Decide who writes`.

### Task 5: My reviews

**Files:** Create `mine.go`. Modify `internal/access/roles.go`, `internal/server/server.go`, `reviews_test.go`, `api/own.json`.

**Interfaces:**
- `GET /reviews` → `{write: [{round: {id, name, starts, ends}, kind, about: {id, name, jobTitle}, due, state, questions, levels, overall}], about: [{round, selfDue, managerDue, writer, notes: [names], state}]}`. Only running rounds. Notes and self-reviews are due on `selfDue`.
- `about.jobTitle` is that of today and comes with the duty, also for an earlier manager. Nothing else of the person. `questions` are only those for the kind, and a note has none.
- `func (s *Service) Has(ctx context.Context, v *access.Viewer) (bool, error)`: the exact answer for the menu. It first finds candidates with SQL (oneself, whom one ever managed in `job_rows`, `writer_id`, papers) and asks `standings` only for these.
- `access.Service` gets the field `Reviews func(context.Context, *Viewer) (bool, error)`, and `OwnAccess` gets `reviews`.

- [x] **Step 1: Failing tests:** `TestMyReviews` (the person, the manager, an earlier one with a note who can't open the person, a chosen writer, a manager of another team, `reviews.manage` alone, someone who left: what each sees, as the whole JSON), `TestReviewsInMenu` (each of them, a draft, an ended round, and a manager of three days who has nothing to write).
- [x] **Step 2:** `server 'TestMyReviews|TestReviewsInMenu'`. Expected: FAIL.
- [x] **Step 3:** The two functions.
- [x] **Step 4:** The same, `TestReview`, `TestOwnAccess`. Expected: PASS.
- [x] **Step 5:** Commit `R2: What I have to write`.

### Task 6: The pages

**Files:** Create `web/src/reviews/{ReviewsPage,NewRoundDialog,RoundDialog,PeopleTab,ChooseWriterDialog,QuestionsTab,DatesTab,PreviewTab,FormPreview}.vue`, `reviews.ts`, `reviews.test.ts`, `web/e2e/reviews.spec.ts`. Modify `router.ts`, `NavLinks.vue`, locales.

**Interfaces:**
- The menu entry `/reviews` has `meta.reviews` and `session.access.reviews`, after goals. Whoever has the permission without the access has it too, and "Rounds" says what is missing.
- The page has the tabs "To write", "About me" and "Rounds", without those that are empty for the person. `/reviews?round=7` opens a round.
- `RoundDialog` is `large` with the tabs people, questions, dates, preview. The footer has the one next step: Start, End, or Open again. "Back to draft" and "Delete" are in the menu. Each of them asks in a small dialog that says what happens.
- A row with a decision says in a sentence what happened, with the choices as buttons, as in the sketch:

```text
! Mei Tanaka       New manager Ivo Marin. Noor Haddad has begun.   [Keep Noor] [Give to Ivo]
! Omar Diaz        Joined Jan 4.                                   [Add] [Leave out]
```

- `suggested(t): Question[]` has four: what went well (both), what was hard (both), what to work on next (both), how the manager can help (person). The suggested levels: "Needs work", "Meets expectations", "Above expectations".
- Questions are moved with buttons "Up" and "Down" that the keyboard reaches. A change that was 409 `changed` keeps what was typed and offers to load the new state.
- The dialog for giving a begun review away says that the text is kept, that only its writer sees it, and that they are asked for a note if they can still write one. The preview names the notes that are left out, and why.
- `FormPreview` draws the form from `{questions, levels, overall, kind}` and has no state of a round, so that R3 can use it.

- [x] **Step 1: Failing tests:** `reviews.test.ts` (sentences and choices for each ask, moving questions, 409 keeps what was typed) and `reviews.spec.ts` with our real server: make, fill, preview and start a round; the decisions of a new manager with a begun paper (made by a new `web/e2e/begin.go` with `//go:build ignore`, which writes one into the database of `SERENEHR_DATABASE_URL` and is run with `go run`); a joiner; the page of a manager and of an earlier one; end and open again; `checkPage` on each tab, desktop and phone, dark, German and Hebrew, with long names.
- [x] **Step 2:** `npx vitest run src/reviews` and `browser reviews`. Expected: FAIL.
- [x] **Step 3:** The pages and texts. Look at pictures of each tab in light and dark before going on.
- [x] **Step 4:** The same, `npm run typecheck`, `npm run check:locales`, and `browser shell roles log`. Expected: PASS.
- [x] **Step 5:** Commit `R2: Review rounds in the browser`.

### Task 7: Documents, timing and the end

- [x] **Step 1:** `docs/compat/decisions.md` from 139: who writes and when it stops moving, 90 days, what the permission opens, hand-over keeps the text, no messages before R3. `docs/known-gaps.md`: nobody can write yet, one form for everyone in a round. `docs/paths/r3-writing-reviews.md` gets a line on `review_papers`, `FOR SHARE`, messages at the start, and the same release. `CHANGELOG.md`, `README.md`.
- [x] **Step 2:** By hand on a temporary database with 2,000 made-up people: the list, a start, and `/access` and `/reviews` of a manager. Over 1 second for a page or 5 for the start: look for the slow query. The numbers go into the pull request.
- [x] **Step 3:** An outside review (Codex, read-only) of the whole branch with the Review Focus. A second one (Codex on another account, as Grok has no balance left) only for access and the log. One pass of fixes, each test-first.
- [x] **Step 4:** Push `r2-review-cycles`, open the pull request with `Closes #22`, wait with `gh run watch`, merge when `gate` is green.
