# R3 Writing Reviews Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** People write their self-review, note or manager's review in a round, and both sides can read each other's text as soon as both are final, and never before.

**Architecture:** `internal/reviews` keeps `settle` as the only place that knows who writes. A paper gets its answers and a version. The moment in which a person's texts open is stored once on their row in `review_people` and never taken back, and one pure function, `mayRead`, decides for every path who reads which paper. Messages are made by a pass over the running rounds that the notification worker calls, and are checked once more when they are sent.

**Tech Stack:** Go 1.27, pgx 5, PostgreSQL 18, Vue 3.5, Playwright. No new package.

**Spec:** [2027-01-01-r3-writing-reviews-design.md](../specs/2027-01-01-r3-writing-reviews-design.md)

## Global Constraints

- Days are the company's (`Viewer.Today`). Text answers and notes have at most **10,000 characters**, plain text.
- **Nobody gets a draft of somebody else,** in any answer, count, message, error or log entry. Each answer with a text calls `mayRead`. `reviews.manage` opens nothing.
- **"Open" is per person in a round** (`review_people.opened_at`). Once set, it is never unset, and no self-review, manager's review or note about that person in that round can be written, finalized, taken back or given to somebody else.
- Every write of a paper is one transaction that takes the round `FOR SHARE`, then the person's `review_people` row `FOR UPDATE`, then works out the standing again. Without the second lock, two sides that finalize at once would each miss the other. Decisions and steps keep the round `FOR UPDATE`.
- **Every read that shows a text uses `atOnce`:** who may read, the states and the texts are of the same moment.
- **Employee 0 is nobody.** An account without an employee, a deleted writer and an empty `opened_to` never match each other. Each of the sides has to work here, also after the texts are open.
- Every successful write of a paper raises its `version`, also finalizing and taking back, and returns it. It is compared after both locks are taken.
- Whoever isn't the writer gets 404, whether the paper exists or not. 409 has `fields.reason`: `changed`, `final`, `opened`, `ended`, `missing`.
- No text, rating or name of a person in a message, an email or an error. No text or rating in the log.
- Every path is tested with someone who isn't allowed.
- Interface texts in en, de, fr, pt-BR and he. The migration is `0024`, or the next free number. Decisions start at 145.
- No required test measures time. **Locally run only the tests that a step names.** `server X` means `go test ./internal/server -run 'X'` with `SERENEHR_TEST_DATABASE_URL`, and `browser X` means `npm run test:e2e -- X` in `web/`. `server` always includes `TestContract` if a route changed. The whole suite runs in GitHub Actions. Commits are signed off.

## Review Focus

1. Both sides finalize in the same second, or one takes theirs back while the other finalizes: afterwards either both are final and open, or neither is open (Task 2).
2. The manager changes while the old one has the page open and types the first word: nothing is saved into somebody else's review, and what they typed stays on their screen (Tasks 1 and 6).
3. Somebody's sign-in or connection ends in the middle of a long answer: nothing typed is lost, and it is saved once they are back (Task 6).
4. A round is ended by mistake with half of the people unfinished, and opened again: those whose texts opened stay as they are, all others go on (Task 2).
5. A manager with ten reviews goes on leave before the due date and comes back after it: one reminder on the day they are back, and none for what was done meanwhile (Task 5).

## Files

| File | For |
|---|---|
| `internal/store/migrations/0024_review_texts.sql` | Answers, dates, opening, messages, log |
| `internal/reviews/paper.go` | Reading and saving one's own paper |
| `internal/reviews/final.go` | Finalizing, taking back, opening |
| `internal/reviews/read.go` | `mayRead`, and what the two sides and roles read |
| `internal/reviews/tell.go` | Who gets which message |
| `internal/reviews/{who,facts,decide,state,mine,people}.go` | Open people, own dates, who is late and away |
| `internal/away/until.go` | Until when somebody is away |
| `internal/notifications/notifications.go` | Four kinds, and a check before sending |
| `internal/server/review_{papers,reading,late}_test.go`, `internal/reviews/{read,tell}_test.go` | Tests |
| `web/src/reviews/{WritePage,AnswerField,ReadPage,BothTexts,PersonReviews,MoreTimeDialog}.vue`, `autosave.ts` | The pages |

---

### Task 1: Write and save

**Files:** Create the migration, `paper.go`, `internal/server/review_papers_test.go`. Modify `who.go`, `facts.go`, `reviews.go`, `internal/goals/goals.go`, `api/own.json` and the generated files.

**Interfaces:**
- `review_papers` gets `version integer NOT NULL DEFAULT 1`, `note text NOT NULL DEFAULT ''`, `overall integer`. `review_answers`: `paper_id, question_id, text, level integer`, key `(paper_id, question_id)`, both ids `CASCADE`. `level` and `overall` count from 0, the lowest level.
- `review_people` gets `opened_at timestamptz`, `opened_to bigint` (`SET NULL`), `self_due date`, `manager_due date`. `choice` gets `opened bool, openedTo int64, selfDue, managerDue string`, and all of it is part of `seen`.
- `question` gets `id int64`, and the API has it as `id` in a form to write.
- `settle` for an open person: `Duties` are only the papers that are final and not set aside, `Asks` is empty, `Opened` is true. This counts before every other rule, except that somebody who left is `Stopped`.
- `func (s *Service) writing(ctx, tx pgx.Tx, v, req) (*round, *board, duty, error)` takes the locks in the order above and answers 404 unless the viewer has this duty now. Each write uses it.
- `GET /api/serenehr/1/reviews/{round}/{employee}/{kind}` → `{round, kind, about, due, state, canWrite, questions, levels, overall, version, answers: [{question, text, level}], rating, note, earlierText, notes: [{name, text}], goals: [...], otherFinal}`. For the writer, and for whoever wrote a paper of this kind that is theirs, also set aside or unfinished in an ended round, with `canWrite: false`. `version` is 0 before the first word. `notes` are the final ones and only for `manager`. `earlierText` is what the writer of a note had written as a manager's review that was set aside. `otherFinal` is the only thing about the other side.
- `goals.Of(ctx, db, v, employee, first, last) ([]Line, error)`: nothing unless `v.Field(employee, fields.Goals) >= View`. Else goals that are open, or were due or completed from first to last. At most 50.
- `PATCH` of the same path `{version, save, answers: [{question, text} | {question, level}], rating?, note?}` with only what changed → `{version, state}`. `null` takes a level away. The first save with any content makes the paper. A first save without content makes none. A paper of the writer that was set aside comes back instead of a second one. An unknown question, one of the other side, or a level that isn't there is 400. `save` is a random id from the page, kept in `review_papers.last_save uuid`: the same one again gets the same answer as the first time and writes nothing, so that a save whose answer got lost isn't a conflict.

- [ ] **Step 1: Failing tests** in `review_papers_test.go`: `TestReviewWrite` (first word makes the paper and the state `begun`; part by part; a level and taking it away; exactly 10,000 and 10,001 characters, counted in Hebrew and emoji too; questions of the other side; an empty first save; the same version twice is 409 `changed` and overwrites nothing; the same `save` twice is fine and written once, also for the first word), `TestReviewWriteNotAllowed` (for each kind: the person, an earlier manager, the next manager up, another manager, a colleague, `reviews.manage`, an administrator, someone who left, a writer whose review was given away: 404, and the answer is the same as for a round that doesn't exist), `TestReviewWriteManagerChanged` (the manager changes between GET and the first PATCH: 404 and no paper; after the first word it stays theirs), `TestReviewWriteAside` (given away and back: the same text; the note page has `earlierText`), `TestReviewWriteGoals` (seen, not seen by a chosen writer, before and after the period).
- [ ] **Step 2:** `server 'TestReviewWrite'`. Expected: FAIL with 404.
- [ ] **Step 3:** The migration and the code.
- [ ] **Step 4:** The same, `TestReview`, `TestMyReviews`, `TestGoal`, `TestContract`, `TestMigrat`, and `go test ./internal/reviews`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: Write and save a review`.

### Task 2: Final, back and open

**Files:** Create `final.go`. Modify `state.go`, `decide.go`, `review_papers_test.go`, `who_test.go`, the API description.

**Interfaces:**
- `POST …/{kind}/final` `{version}` → `{state: "done", opened, version}`. 409 `missing` with `fields` naming the questions by id (`question.12`, `rating`, `note`). A form without required questions and without an overall rating needs one answer.
- `POST …/{kind}/take-back` `{version}` → `{state: "begun", version}`. 409 `opened` once open.
- `func (b *board) ready(r *round, id int64) bool`: the person is in the round and not stopped, there are no `Asks`, at least one duty is a self-review or manager's review, and all of those are done. Notes don't count.
- `func open(ctx, tx, r, id, to int64) error` sets `opened_at` and `opened_to`, if they aren't set. `to` is the writer of the final manager's review. Else, in an ended round, whoever had begun it. Else today's manager, or nobody.
- Called after each finalizing and each decision if `ready`. `end` opens everybody in the round, also who left, with a self-review or a manager's review that is final. It reads the papers for this, because somebody who left has no duties. Who was taken out isn't opened.
- `func (b *board) unfinished(r *round, id int64) []Kind`: the self-review and manager's review that are asked for and not final, **also if nobody can write them now**. Nothing for somebody who is open, stopped or not in the round. The count for ending uses it, and later the filter, `late` and the messages.
- `decide`: for an open person everything except `add`, `takeOut`, `leaveOut` and `goOn` is 409 `opened`. `GET /review-rounds/{id}` gets `unfinished`, how many people have something in that list, for the dialog.
- The log: `review_papers` with `final` and `takenBack`, the person and the writer.

- [ ] **Step 1: Failing tests:** `TestReviewFinal` (each missing answer; the overall rating; an optional form; only one side asked opens at once and can't be taken back; a saved change after final is 409 `final`; taken back at once with the returned version; a window from before finalizing and taking back gets 409 `changed`), `TestReviewOpens` (self first, manager first; a note doesn't hold it up; not while a decision waits; `managerOnly` and `selfOnly` open what is final; afterwards every write and decision is 409), `TestReviewFinalTogether` (two sides at once, 20 rounds in parallel: always open; finalizing against taking back: never open with only one final), `TestReviewEndOpens` (self only, manager only, both, none, someone who left, someone taken out; opened again: the open ones stay, the others go on with today's manager), `TestReviewFinalLog` (names and fields, no text). `who_test.go`: `settle` for an open person after a new manager, a deleted writer and a deleted manager.
- [ ] **Step 2:** `server 'TestReview(Final|Opens|End)'`. Expected: FAIL with 404.
- [ ] **Step 3:** The code. R2's tests that set `done_at` by hand stay as they are.
- [ ] **Step 4:** The same, `TestReview`, `TestMyReviews`, `TestLog`, `TestContract`, `go test ./internal/reviews`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: Final reviews open for both sides at once`.

### Task 3: Who reads

**Files:** Create `read.go`, `read_test.go`, `internal/server/review_reading_test.go`. Modify `internal/fields/access.go`, `mine.go`, `internal/employees/employees.go`, `web/src/locales` for the name of the access, `scripts/smoke-upgrade.sh`, the API description.

**Interfaces:**
- `fields.Reviews = &Field{Name: "reviews", Group: "reviews", Sensitive: true}` in `SeparateAccess`. It isn't `Separate`, so `Field` gives at most `View`, and the page about roles offers only that.
- `type reader struct { employee int64; here, role bool }` and `func mayRead(x reader, about int64, p paper, c *choice) bool`. `reader.employee` 0 and `here` false only leave `role`. Then, in this order: a writer reads their own paper, always. Nobody else reads one that isn't final or is set aside. The person never reads a note. Before it is open, only a final note is read, by the current writer of the manager's review (`currentWriter int64` in `reader`). Once open: the person, `opened_to`, and `role`. `role` is `v.Field(about, fields.Reviews) >= View && !v.Away() && about != v.Employee`.
- `GET /reviews/{round}/{employee}` → `{round, about, questions, levels, overall, self, manager, notes}`, each text with its writer's name and the day on which it was final. A missing one is `null` with `selfMissing` or `managerMissing`: `notAsked` or `notFinished`. Nothing readable is 404.
- `GET /employees/{id}/reviews` → `{reviews: [{round, openedOn}]}` for `role`, newest first, pages of 50. `GET /employees/{id}/profile` gets `canSeeReviews`, which is `role`.
- `GET /reviews` gets `earlier: [{round, kind, about, state, readable}]`: open texts of the person and of reviews that the viewer wrote, and the viewer's own unfinished papers of ended rounds. `write` has `otherFinal` and `opened`, and `about` has `selfFinal`, `managerFinal`, `opened`. Both follow the person's own dates. `Has` is also true for `earlier`.
- Reading somebody's text by `role` and not as one of the sides calls `Opened.Add(v, employee, fields.Reviews)`.

- [ ] **Step 1: Failing tests:** `read_test.go`, `TestMayRead`: a table with every reader from the spec's checks against every kind and state (draft, final, set aside, open), also an administrator without an employee with a deleted writer, no manager, and an `opened_to` who left. `review_reading_test.go`: `TestReviewReading` (the same readers through each route, before and after opening, and that the whole answer has no other text), `TestReviewReadingByRole` (HR and a team role before it is open: 404 and no count; somebody with the role who becomes the manager, is chosen, gives it away and gets it back; an administrator about themselves gets no notes), `TestReviewReadingLater` (after the round ended; the writer isn't the manager anymore; a new manager; a writer who left; the person left), `TestReviewReadingMoment` (the writer is replaced and a note becomes final between the two queries of a read: the note isn't in the answer), `TestReviewReadingLog`.
- [ ] **Step 2:** `go test ./internal/reviews -run MayRead` and `server 'TestReviewReading'`. Expected: FAIL.
- [ ] **Step 3:** The code. The upgrade check leaves out the new access name as it does for goals, and its round gets both texts.
- [ ] **Step 4:** The same, `TestReview`, `TestMyReviews`, `TestRole`, `TestAccess`, `TestLog`, `TestContract`, `go test ./internal/fields ./internal/access`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: Read open reviews`.

### Task 4: More time, late and away

**Files:** Create `internal/away/until.go`, `until_test.go`, `internal/server/review_late_test.go`. Modify `decide.go`, `people.go`, `mine.go`, the migration's log function, the API description.

**Interfaces:**
- `away.Until(ctx, db, employees []int64, day string) (map[int64]string, error)`: the last day of the absence that has `day` in it, from approved time off, joined over days without work as the calendar does. Looks up to 400 days ahead. Days of which only a part is taken don't count.
- `func (r *round) due(c *choice, kind Kind) string`: the later of the round's date and the person's own. Notes have the round's.
- Decision `moreTime` with `{selfDue?, managerDue?}`: each is later than the one that counts now and not before today. If the self-review's goes past the manager's, that moves to the same day. 400 if this person has no such text to write. Nobody does this for themselves, except administrators.
- `member` gets `unfinished`, `opened`, `late: ["self", "manager"]`, `awayUntil: {self, manager}`, `selfDue`, `managerDue`. Late is: it is unfinished and its date has passed. Away is looked up for the due date, or today if that is later, and only for who isn't done. `?show=unfinished` is the filter, before the date too, and the counts get `unfinished` and `late`.
- The log: `moreTime` with the person.

- [ ] **Step 1: Failing tests:** `until_test.go` (a weekend at the end, a holiday between, two requests next to each other, half a day, 300 days, refused and waiting requests), `TestReviewMoreTime` (each date at its edge, past the manager's date, the round's date moved later and earlier, for oneself, for somebody who is done or open), `TestReviewLate` (the day itself isn't late, the next is; a note never; the filter and the count, before the date and for somebody whose manager left or has no account; away on the due date, back today, away since yesterday; no kind of time off anywhere in the answer).
- [ ] **Step 2:** `go test ./internal/away -run Until` and `server 'TestReview(MoreTime|Late)'`. Expected: FAIL.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `TestReview`, `TestMyReviews`, `TestAway`, `TestContract`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: More time, and who is late or away`.

### Task 5: Messages

**Files:** Create `tell.go`, `tell_test.go`. Modify the migration, `notifications.go`, `cmd/serenehr/main.go`, `web/src/notifications/NotificationsPage.vue`, locales, the API description.

**Interfaces:**
- Kinds `reviewToWrite`, `reviewDue`, `reviewOpen`, `reviewsLate`, with `entity_kind` `reviewRound` and the round's id. Links: `/reviews`, `/reviews`, `/reviews/{round}/{employee}`, `/reviews?round={round}`. Emails use the texts `email.reviewToWrite` and so on, without any value in them.
- `review_told` has one row for each message, made in the same transaction, so that two servers make one. The key depends on the kind:

| `what` | Key |
|---|---|
| `reviewToWrite` | round, writer |
| `reviewDue` | round, writer, due date, and 7, 2 or 0 |
| `reviewOpen` | round, account, the person it is about |
| `reviewsLate` | round, account, due date |

- `notification_deliveries` gets `about_id bigint REFERENCES employees ON DELETE CASCADE` and uses `due_at` and `reminder_num` (7, 2, 0), so that a message is known by the same things when it is sent.
- `func (s *Service) Tell(ctx, now time.Time) error` goes over running rounds, and `notifications.Service` calls it through a new field `Before func(context.Context, time.Time) error` at most every 5 minutes. An error in it is logged and doesn't stop other messages.
  - `reviewToWrite`: each writer of a round with something not done who wasn't told. At any hour. Everything that the person would be reminded of today counts as told too.
  - `reviewDue`: from 09:00. For each writer and due date the nearest of 7, 2 and 0 days that was reached. Only that one is sent, and the ones before it count as told. Not while `away.Until` has today, and then nothing is written down, so that it comes on the first day back. Off with the company's switch.
  - `reviewsLate`: from 09:00 on the day after a date, also a person's own, if a self-review or manager's review of that date isn't done. To every active account that `manages`, worked out with `access.Load`.
- `reviewOpen` is made by `open`, to the person and `opened_to`, as far as the other's text is there.
- `notifications.Service.Still func(ctx, Message) (bool, error)` with `Message{Kind, User, Round, About, Due, Days}` is asked before a message is shown in the app and before each try of an email. No is `superseded`. `reviews` answers:
  - `reviewToWrite`: still has something to write in the round.
  - `reviewDue`: still has something with exactly this due date, the switch is on, no nearer step was reached since, and they aren't away. If only being away says no, its `review_told` row is deleted, so that it comes on the first day back.
  - `reviewOpen`: may still read it. `reviewsLate`: `manages` now, and something of that date is unfinished.

- [ ] **Step 1: Failing tests** in `tell_test.go` with a clock and the mail server that `notifications_test.go` has: `TestTellStart` (each writer once, with ten reviews too; a new manager, a chosen writer and somebody added later; nobody without an account), `TestTellDue` (7, 2, 0 days; 08:59 and 09:00; done meanwhile; the due date moved; more time; the switch off; the server was down for a week: one), `TestTellAway` (Review Focus 5), `TestTellLate` (administrator and role, not a role that lacks a field; once for each date; none if all are done), `TestTellOpen` (both sides, only one side, ended round), `TestTellPrivacy` (the whole raw email and the message have no name, round name or text), `TestTellTwoServers` (at once, and one after the other on two days), `TestTellTwoOpenings` (the same manager, two people), `TestTellWhileMailIsDown` (finished meanwhile, leave began, all three reminders waiting, the switch turned off, no longer an administrator: nothing old is sent, and at most one), `TestTellNoMailServer`.
- [ ] **Step 2:** `go test ./internal/reviews -run Tell`. Expected: FAIL.
- [ ] **Step 3:** The code.
- [ ] **Step 4:** The same, `go test ./internal/notifications ./internal/mail ./cmd/...`, `server 'TestReview|TestContract'`, `npx vitest run src/notifications`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: Messages about reviews`.

### Task 6: The page for writing

**Files:** Create `WritePage.vue`, `AnswerField.vue`, `autosave.ts`, `autosave.test.ts`. Modify `router.ts`, `App.vue`, `stores/session.ts`, `ReviewsPage.vue`, `web/e2e/reviews.spec.ts`, locales. Delete `WriteDialog.vue`.

**Interfaces:**
- `/reviews/:round/:employee/:kind`. Form on the left, and goals and notes beside it. On a phone they are closed sections above it.
- `useAutosave(send: (changes) => Promise<Reply>)` → `{state: 'saved' | 'saving' | 'waiting' | 'changed' | 'gone', change(key, value), flush()}`. It waits 1 second after the last key, sends one request at a time with only what changed, and sends **the same request with the same `save`** again after 2, 5, 15 and then every 30 seconds. `changed` (409) and `gone` (404) stop it: the page says what happened, keeps the text so that it can be copied, and offers to load the newer one. **A 401 must not take the page away:** today `api/client.ts` clears the session and `App.vue` goes to the sign-in page. While something is unsaved, the session store keeps the page and shows "Sign in again" with a link that opens in a new tab. Saving goes on only after `/session` says that it is the same account. With another account it stops, and the text can be copied. `useUnsaved` is true until all is saved.
- Scale questions are radio buttons with the explanation of each level, and an optional one has "No answer". Text grows with what is typed, and a counter shows from 9,000 characters.
- "Finalize" flushes first, names what is missing with links to the questions, and then asks in a dialog who can read it and when: for a self-review, for a manager's review, for a note, and for one that opens at once. After it the page is for reading, with "Take it back" until it is open.

```text
Self-review · 2026 year-end                         Saved
Due Jan 15 · Period Jan 1 to Dec 31, 2026

1. What went well?                          | Goals
   Think of projects and people.            | Ship the new depot   80%
   [                                   ]    | Forklift licence     done
2. Team work                                |
   ( ) Needs work  ( ) Meets  ( ) Above     |
                                [Finalize]
```

- [ ] **Step 1: Failing tests:** `autosave.test.ts` with fake timers (one request at a time; what is typed during a save goes with the next; each answer 409, 404, 401, 500 and no connection; `flush` while one runs), and in `reviews.spec.ts`: write, reload and find it again; two windows; offline and back; a save whose answer is lost, with more typing after it; the sign-in ends, then the same account and another one in a second tab; the manager changes before the first word; finalize with a missing answer; take back; a note; `checkPage` in light, dark, German and Hebrew on a desktop and a phone, with 10,000 characters without a space.
- [ ] **Step 2:** `npx vitest run src/reviews` and `browser reviews`. Expected: FAIL.
- [ ] **Step 3:** The page and texts. Look at pictures of it before going on.
- [ ] **Step 4:** The same, `npm run typecheck`, `npm run check:locales`, `browser shell account`, `npx vitest run src/stores src/app`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: A page for writing`.

### Task 7: The pages for reading and for those who run rounds

**Files:** Create `ReadPage.vue`, `BothTexts.vue`, `PersonReviews.vue`, `MoreTimeDialog.vue`. Modify `ReviewsPage.vue`, `PeopleTab.vue`, `StepDialog.vue`, `ChooseWriterDialog.vue`, `reviews.ts`, `reviews.test.ts`, `ProfileDialog.vue`, `LogPage.vue`, `web/e2e/reviews.spec.ts`, locales. Delete `web/e2e/begin.go`.

**Interfaces:**
- `/reviews/:round/:employee` shows `BothTexts`: each question once, with the two answers side by side, and below each other on a phone. Ratings are shown by the level's name. Then the overall rating and the notes. A missing text says why.
- "About me" and "To write" say "Final, waiting for the other side" or "Open", with a link. A tab "Earlier" has `earlier`.
- `PeopleTab` has the filter "Not finished", and per person "Late", "away until …", the own date, and the actions "Give more time" and "Go on without it". The second says what opens, that it can't be undone, and that a begun text is kept for its writer.
- The dialog for ending says how many people are unfinished, and that their missing texts can't be written anymore once something has opened. `reviews.notYet` and `reviews.startNotYet` are gone in all languages.
- The profile has the tab "Reviews" with `canSeeReviews`. The log has words for `final`, `takenBack`, `moreTime` and for reading.

- [ ] **Step 1: Failing tests:** `reviews.test.ts` (the sentence for each state, which actions a person's line has), and in `reviews.spec.ts`: both finalize and read each other; HR reads in the profile, before and after; more time; go on without it; end a round with someone missing and open it again; the log; `checkPage` as in Task 6. The tests that used `begin.go` write through the interface.
- [ ] **Step 2:** `npx vitest run src/reviews` and `browser reviews`. Expected: FAIL.
- [ ] **Step 3:** The pages and texts. Look at pictures of them.
- [ ] **Step 4:** The same, `npm run typecheck`, `npm run check:locales`, `browser shell roles log people notifications`. Expected: PASS.
- [ ] **Step 5:** Commit `R3: Read reviews, and help with late ones`.

### Task 8: Documents, timing and the end

- [ ] **Step 1:** `docs/compat/decisions.md` from 145: both open at once and for good, roles wait for it too, notes aren't for the person, what ending opens, nothing is finalized by itself. `docs/known-gaps.md`: whoever runs the server can read drafts in the database, time off that wasn't entered isn't recognized, and issue 82. The line that nobody can write goes. `docs/paths/r5-share-sign-off.md`: there is no sharing step anymore, only comments, confirming and new versions, and what R3 left for it. `CHANGELOG.md`, `README.md`.
- [ ] **Step 2:** By hand on a temporary database with 2,000 made-up people and all texts: `/reviews`, the list with `late`, ending, and one `Tell`. Over 1 second for a page or 5 for the others: look for the slow query. The numbers go into the pull request.
- [ ] **Step 3:** Two outside reviews with Codex on two accounts, read-only: the whole branch with the Review Focus, and only who can read what, the locks and the messages. One pass of fixes, each test-first.
- [ ] **Step 4:** Push `r3-writing-reviews`, open the pull request with `Closes #23`, wait with `gh run watch`, merge when `gate` is green.
