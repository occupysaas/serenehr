# T3 Time Off Requests Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** People ask for time off, whoever has to approve decides, and the balance follows by itself.

**Architecture:** Requests are rows of their own in `internal/timeoff`, each with an amount per day and, unless it was recorded directly, an approval of `internal/approvals`. The last approval writes one `used` entry per day in the same transaction. What a request costs and whether it fits are pure functions, so the hard cases are tested without a server.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new packages.

**Spec:** [2026-12-29-t3-time-off-requests-design.md](../specs/2026-12-29-t3-time-off-requests-design.md)

## Global Constraints

- States are `requested`, `approved`, `denied`, `canceled`, `superceded`, spelled like this.
- Amounts have at most 4 decimals and are never rounded when added up. In Go they are whole ten-thousandths, never floats.
- Entries are never changed or removed. Cancelling writes entries that give time back.
- Nobody records or decides their own request.
- An approver without other access sees the name, category, days, note and that one balance.
- Every change takes locks in one order: **employee row, then approval row.** Otherwise deciding and replacing can wait for each other forever.
- Every read path is tested with someone who isn't allowed. Opening someone else's notes is logged with `access.Opened`.
- Interface texts in en, de, fr, pt-BR and he. At most 100 results a page. A new migration is `0010`; merged ones never change.
- Commits are signed off. No test measures time.

## Review Focus

1. A double click on "Ask": one request, and 409 for the second, because its days are taken (Task 3).
2. Someone cancels while the approver approves: exactly one of the two works, and the balance fits it (Task 4).
3. The manager changes while a request waits: the old one no longer sees it, the new one does (Task 5).
4. `amount` that doesn't fill the days, such as 1.5 days over a week: the first days are filled, and more than the days have is a 400 (Task 2).
5. A category's units change while a request waits: refused with 409, as with entries (Task 1).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0010_time_off_requests.sql` | Limit of policies, requests, their days |
| `internal/timeoff/cost.go`, `cost_test.go` | What a request costs, and whether it fits. No database. |
| `internal/timeoff/requests.go` | Preview, ask, record, replace |
| `internal/timeoff/decisions.go` | Approve, deny, cancel, history items |
| `internal/timeoff/request_lists.go` | Lists, and what waits for someone |
| `internal/server/requests_test.go` | All of it through the API |
| `web/src/timeoff/RequestDialog.vue`, `RequestList.vue` | Asking, and one's requests |
| `web/src/approvals/WaitingRequests.vue` | Deciding |

---

### Task 1: Limit of a policy, and the tables

**Files:** Create the migration. Modify `internal/timeoff/settings.go` (`settings`, `addPolicy`, `changePolicy`, `changeType`), `internal/server/time_off_test.go`, `internal/server/log_test.go`, `internal/audit/audit.go`, `api/own.json`, `web/src/timeoff/PolicyDialog.vue`, `web/src/timeoff/PoliciesPage.vue`, `web/src/locales/*.json`, `web/e2e/time-off.spec.ts`.

**Produces:** column `time_off_policies.below numeric(9,4) NOT NULL DEFAULT 0 CHECK (below >= 0)`, and in the API `below`, a text such as `"2.5"`, optional when writing (absent keeps it, or 0 for a new one). Tables:

```sql
CREATE TABLE time_off_requests (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    type_id     bigint NOT NULL REFERENCES time_off_types,
    -- Empty for what was recorded directly.
    approval_id bigint UNIQUE REFERENCES approvals ON DELETE CASCADE,
    replaces    bigint REFERENCES time_off_requests ON DELETE SET NULL,
    state       text NOT NULL CHECK (state IN ('requested', 'approved', 'denied', 'canceled', 'superceded')),
    starts      date NOT NULL,
    ends        date NOT NULL CHECK (ends >= starts),
    note        text NOT NULL DEFAULT '',
    answer      text NOT NULL DEFAULT '',
    created_by  uuid REFERENCES users ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    changed_by  uuid REFERENCES users ON DELETE SET NULL,
    changed_at  timestamptz NOT NULL DEFAULT now()
);
-- What each day costs, in the units of the type. Never changed.
CREATE TABLE time_off_request_days (
    request_id bigint NOT NULL REFERENCES time_off_requests ON DELETE CASCADE,
    day        date NOT NULL,
    amount     numeric(9, 4) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (request_id, day)
);
ALTER TABLE time_off_entries ADD COLUMN request_id bigint REFERENCES time_off_requests ON DELETE SET NULL;
```

Indexes: `(employee_id, starts)`, `(replaces) WHERE state = 'requested'` unique, and `(changed_at)`. `time_off_requests` gets the `log_change('employee_id', '', '')` trigger. `time_off_request_days` goes on the exempt list of `TestLogHasEveryTable` with "belongs to a request that is in the log, and is never changed". `request_id` is left out of the log's field names; the subject is `timeOffRequest`.

- [ ] **Step 1: Write failing tests** in `TestTimeOff`: a policy made with `"below":"2.5"` lists `below` `"2.5"`; one without lists `"0"`; `"-1"`, `"x"` and `"1.23456"` give 400; a `PUT` without `below` keeps `"2.5"`. Insert a waiting request by SQL, then changing the category's units gives 409.
- [ ] **Step 2: Run** `go test -run 'TestTimeOff|TestLogHasEveryTable' ./internal/server`. Expected: FAIL, unknown field `below`.
- [ ] **Step 3: Implement** the migration, the four functions and the contract. `changeType` counts requests like entries.
- [ ] **Step 4: Run** the same. Expected: PASS.
- [ ] **Step 5: Interface:** the policy dialog has "How far below zero", hidden for unlimited policies, read with `readAmount` but accepting 0. The list shows it if it isn't 0. Extend the browser test: enter `2,5`, save, see "2.5 days below zero".
- [ ] **Step 6: Run** `scripts/test-local.sh web browser`. Expected: both passed. Commit `T3: Limit below zero for policies`.

### Task 2: What a request costs, and whether it fits

**Files:** Create `internal/timeoff/cost.go`, `internal/timeoff/cost_test.go`.

**Produces:**

```go
type Amount int64 // ten-thousandths of an hour or a day
func ParseAmount(text string) (Amount, bool)
func (a Amount) String() string // "1.5", "8", "-0.25"
type Cost struct { Day string; Amount Amount }
// full is what each working day costs. Days without work aren't in it.
func full(days []calendar.Day, units string) []Cost
// chosen checks amounts by day; spread fills days in order. Both return a message for the person if it isn't possible.
func chosen(full []Cost, want map[string]Amount) ([]Cost, string)
func spread(full []Cost, total Amount) ([]Cost, string)
// lowest is the smallest balance on any day from the first of ask on, and when that is.
// entries has every entry and, as negative amounts, the other waiting requests.
func lowest(entries, ask []Cost) (Amount, string)
```

- [ ] **Step 1: Write failing table tests:**
  - `TestAmount`: `"7.5"` → 75000 → `"7.5"`; `"0.0001"`; `"-2"`; `"1.23456"`, `""` and `"1e3"` refused.
  - `TestFull`: Mon–Sun with 8,8,0,8,4,0,0 hours. In hours: four entries 8,8,8,4. In days: four entries of 1. A holiday (0 hours) isn't there.
  - `TestChosen`: half of a day kept; more than the day's amount, a free day and a day outside refused; 0 leaves the day out; all 0 refused.
  - `TestSpread`: 1.5 over three days → 1, 0.5; 3 → 1, 1, 1; 3.5, 0 and −1 refused.
  - `TestLowest`: +10 on Jan 1 and −8 on May 4, ask 2 on Mar 2 → 0 on May 4; ask 3 → −1 on May 4; an entry of +5 on Mar 3 with ask 12 on Mar 2 → −2 on Mar 2; across the year's end with +2 on Dec 1 and +5 on Jan 1, ask Dec 31 and Jan 4 → 1 on Dec 31.
- [ ] **Step 2: Run** `go test -run 'Amount|Full|Chosen|Spread|Lowest' ./internal/timeoff`. Expected: FAIL to build.
- [ ] **Step 3: Implement.** `lowest` adds up by day in order and looks at each day from the first of `ask` on, after all of that day's amounts.
- [ ] **Step 4: Run** again. Expected: PASS. Commit `T3: What a request costs`.

### Task 3: Preview, ask, record and replace

**Files:** Create `internal/timeoff/requests.go`, `internal/server/requests_test.go`. Modify `settings.go` (`Routes`), `api/operations.json` (`create-time-off-request` to built), `api/own.json`.

**Consumes:** Task 2; `calendar.Days(ctx, db, employee, first, last, known)`; `approvals.Start(ctx, tx, "timeOff", employee, user)`, `approvals.Cancel(ctx, tx, id)`.

**Produces:**

- `PUT /api/v1/employees/{employeeId}/time_off/request` (201, `Location` header).
- `POST /api/serenehr/1/employees/{id}/time-off/preview` with `{typeId, start, end, days?: [{date, amount}], replaces?}` → `{units, days: [{date, full, amount, holiday}], total, before, after, below, problem: null|"nothing"|"tooMuch"|"taken"|"noPolicy", problemDay}`. `before` and `after` are the balance on the last day, and null for unlimited policies.
- `type plan struct` with the checked request, and `func (s *Service) check(ctx, tx pgx.Tx, p *plan) error`, which Task 4 calls again.
- `func (s *Service) take(ctx, tx, request int64, user string) error`, which writes the `used` entries, and `giveBack` with the same parameters.

Rules the code follows:

- `known` for `calendar.Days` is what `workdays` uses: whoever may not see planned changes gets today's week.
- `check` locks the employee row, then checks the policy, that no day has more than it holds together with other `requested` and `approved` requests (409), and `lowest(...) >= -below` (400 on `timeOffTypeId`, naming the day and what is missing). It leaves out the request that is replaced, with its entries.
- Asking needs `timeOff` view on oneself, or edit on others. `approved` and `denied` need edit, and are 403 for oneself.
- Replacing a `requested` one cancels its approval and makes it `superceded` at once. An `approved` one stays until the new one is approved. The person can replace an approved one until its first day, and whoever may edit always. A second replacement while one waits is 409.

- [ ] **Step 1: Write failing tests** with the company of `TestTimeOff` at 2026-06-15: Rosa leads Mei, who has 10 days from January 1 and Friday off.
  - `TestAskForTimeOff`: Mon Jul 6 – Sun Jul 12 with a holiday on Jul 8 previews 3 days, before 10, after 7, and names the holiday. Asking answers 201 with `status.status` `requested`, `dates` of 3 days, and `approvers` with Rosa. The balance on Dec 31 is still 10. The same again is 409.
  - `TestLimit`: with 7 waiting, 3 more fit and 3.5 don't (400). With `below` 0.5 they do. An unlimited policy takes any. No policy, an archived category, a year and a day, and the end before the start are 400.
  - `TestTwoAtOnce`: two goroutines each ask for 6 of 10 days on other dates: one 201, one 400.
  - `TestRecord`: Ada records an approved request for Mei and the balance falls at once; `denied` leaves it. Mei and Rosa get 403 for `approved`. An HR member with edit gets 403 for their own.
  - `TestReplace`: replacing a waiting one leaves one waiting; replacing an approved one leaves its entries.
  - Jonas gets 403 for Mei's preview and request, and nobody signed in gets 401.
- [ ] **Step 2: Run** `go test -run 'AskFor|Limit|TwoAtOnce|Record|Replace|Contract' ./internal/server`. Expected: FAIL with 404.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** again, with `-race`. Expected: PASS. Commit `T3: Ask for time off`.

### Task 4: Approve, deny and cancel

**Files:** Create `internal/timeoff/decisions.go`. Modify `requests_test.go`, `Routes`, `api/operations.json` (`update-time-off-request-status`, `create-time-off-history`).

**Consumes:** `approvals.LoadPeople`, `approvals.Decide(ctx, tx, p, id, user, approve, note) (State, error)`, `approvals.Cancel`; `check`, `take`, `giveBack` of Task 3.

**Produces:** `PUT /api/v1/time_off/requests/{requestId}/status` → `{}`; `PUT /api/v1/employees/{employeeId}/time_off/history` → 201 `{}`.

- [ ] **Step 1: Write failing tests:**
  - `TestDecide`: Rosa approves and the balance falls on each day; `usedYearToDate` counts it. Refusing without a note is 400, with one `denied`, and the balance stays. With two steps it stays `requested` after the first. Mei gets 403 for her own, Jonas 403, an id that doesn't exist 404 for Ada and 403 for others. Deciding twice is 409.
  - `TestHardCases`: the balance fell meanwhile, or the policy ended: approving is 400 and it still waits, refusing works. A new policy with another limit counts. A policy that changes afterwards changes nothing.
  - `TestCancel`: Mei cancels a waiting request, and an approved one before its first day; the balance is back and there are entries for both ways. On the first day she gets 403 and Ada can. What waits can always be cancelled by the person.
  - `TestReplaceApproved`: approving the new one gives back the old days and makes the old one `superceded`. If the old one was cancelled meanwhile, nothing is given back twice.
  - `TestCancelWhileApproving`: 20 rounds of both at once: the final state and the balance agree each time.
  - `TestHistoryItems`: `override` adjusts like `balance_adjustment`; `used` for an approved request is 409, for a waiting or unknown one 400.
- [ ] **Step 2: Run** `go test -run 'Decide|HardCases|Cancel|ReplaceApproved|HistoryItems' ./internal/server`. Expected: FAIL.
- [ ] **Step 3: Implement.** Read the request's employee without a lock, lock the employee, then call `Decide`. `check` runs only when the answer would be the last approval; since `Decide` says so afterwards, run it after `Decide` in the same transaction and roll back if it fails.
- [ ] **Step 4: Run** again, with `-race`. Expected: PASS. Commit `T3: Approve, deny and cancel`.

### Task 5: Lists, and what waits for someone

**Files:** Create `internal/timeoff/request_lists.go`. Modify `requests_test.go`, `Routes`, `api/operations.json` (`list-time-off-requests`), `api/own.json`, `compat/clients/python/check.py`, `compat/clients/php/check.php`.

**Produces:**

- `GET /api/v1/time_off/requests` with all filters of the contract. `start` and `end` together or `updatedSince`, otherwise 400. An employee whose time off the caller may not see gives an empty list.
- `GET /api/serenehr/1/employees/{id}/time-off/requests?page=` → `{requests: TimeOffRequest[], hasMore}`, newest first, 100 a page.
- `GET /api/serenehr/1/time-off/waiting?page=` → `{requests, count, hasMore}`, oldest first, each with `before` and `after`.
- Schema `TimeOffRequest`: `id, employeeId, name, typeId, typeName, units, start, end, total, days: [{date, amount}], state, note, answer, waitingFor: string[], canCancel, canChange, canDecide, before, after, createdAt`.

Someone sees a request if it is theirs, if they may see the employee's time off, while it waits for them, or if they decided on it.

- [ ] **Step 1: Write failing tests:**
  - `TestRequestLists`: overlap at both edges of `start`/`end`, `updatedSince`, `status` and `type` with several values, `id`, `myRequests`, `approve`, `excludeNote=1` without `notes`, `actions` for Mei, Rosa and Ada.
  - `TestApproverSeesOnlyTheRequest`: a rule names Jonas, who has no access to Mei. He sees the request with note and balance, and gets 403 for her profile and time off. After another person decides it is gone; after he decides it is still in the list. A new manager sees it at once and the old one doesn't.
  - Opening someone else's request writes one `view` entry with `timeOff` in the log, one's own none, and `excludeNote` none.
  - 101 requests come in two pages.
- [ ] **Step 2: Run** `go test -run 'RequestLists|ApproverSees|Contract' ./internal/server`. Expected: FAIL.
- [ ] **Step 3: Implement**, and use all four operations in both client scripts. Give a second account in `clients_test.go` as the approver, because Ada can't approve what she asked for: `APPROVER_KEY`.
- [ ] **Step 4: Run** `scripts/test-local.sh go clients`. Expected: both passed. Commit `T3: Lists of requests`.

### Task 6: Asking, in the interface

**Files:** Create `web/src/timeoff/RequestDialog.vue`, `web/src/timeoff/RequestList.vue`, `web/e2e/requests.spec.ts`. Modify `TimeOffPage.vue`, `TimeOffBalances.vue` (emits `changed`), `web/src/people/ProfileDialog.vue`, `web/src/locales/*.json`.

**Produces:** `RequestDialog` with props `employee: string`, `types: Schemas['TimeOffBalance'][]`, `request?: Schemas['TimeOffRequest']`, event `saved`. `RequestList` with prop `employee: string`, and `reload()`.

- [ ] **Step 1: Write the failing browser test:** a new employee with an account signs in, asks for two days, changes one to `0,5`, sees what would remain change, and sends. The list shows "Waiting for" with the manager's name. Too much says so before sending, and Save stays usable and leads to the message. Cancel asks first. `checkPage` on the page and the dialog, in light and dark.
- [ ] **Step 2: Run** `scripts/test-local.sh browser`. Expected: this test fails.
- [ ] **Step 3: Implement.** The preview is asked again 300 ms after the last change, and an older answer never replaces a newer one. The days stand in a `FormRow` list with the weekday, and holidays by name without a field.
- [ ] **Step 4: Run** `scripts/test-local.sh web browser`. Expected: passed. Commit `T3: Ask for time off in the interface`.

### Task 7: Deciding, in the interface, and the end

**Files:** Create `web/src/approvals/WaitingRequests.vue`. Modify `ApprovalsPage.vue`, `web/src/app/NavLinks.vue`, `web/src/stores/session.ts` (`waiting: number`, `countWaiting()`), `web/src/router.ts` (`meta.count`), `requests.spec.ts`, locales, `docs/compat/decisions.md`, `docs/known-gaps.md`, the spec's status.

- [ ] **Step 1: Write the failing browser test:** the manager sees "Approvals 1" in the menu, opens it, sees the days, the note and both balances, approves one, and refuses another, where an empty note is asked for. The number is gone. In Hebrew and on the phone: `checkPage`.
- [ ] **Step 2: Run** `scripts/test-local.sh browser`. Expected: it fails.
- [ ] **Step 3: Implement.** The menu says "Approvals, 1 waiting" to screen readers. It is counted after signing in and after each decision, not repeatedly.
- [ ] **Step 4: Documents.** Decisions 40 on: when the balance is taken, the limit and its check, a short day as a whole day, no approving out of turn, `used` items answer 409. Known gaps: remove A2's row; add that next year's days have to be entered until T4, and that nobody is told that something waits until N1.
- [ ] **Step 5: Look** at screenshots of asking and deciding, in light, dark and Hebrew.
- [ ] **Step 6: Push, open the pull request** with `Closes #18`, wait with `gh run watch --exit-status`, and merge when `gate` is green.
