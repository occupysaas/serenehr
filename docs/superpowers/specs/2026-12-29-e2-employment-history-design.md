# E2: Job, pay and status history

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Know what was, is and will be true of an employee's job, manager, pay and employment status on any
day, and correct mistakes without losing what was there.

## Approaches

- **Current values on the employee, and a log of changes.** Fast to read, but a change dated in the
  future needs a job that applies it, and a correction in the past is hard.
- **One table for every kind of row, with values in JSON.** Fewer tables, but the database checks
  nothing.
- **A table for each kind, whose rows count from a day until the next row (chosen).** What is true
  today is a query, so nothing has to run at midnight.

## How it fits together

- `job_rows`, `pay_rows` and `status_rows`. Of two rows with the same day, the later one counts.
  `fields.From` joins the rows of today, so job title, pay and the rest are fields like any other.
- **A day starts at midnight in the company's time zone,** `SERENEHR_TIME_ZONE`, for everyone.
- **Whether someone is active follows from their employment status.** One with `ends`, such as
  Terminated, makes them inactive from its day on.
- A correction or removal copies what the row said to `history_changes`, with who and when.
- Job titles, departments, divisions, locations, statuses and reasons are lists that
  administrators change on the Lists page. A rename shows everywhere. An archived choice stays
  where it is used.
- **Rows for days to come are only shown to someone who may change them.** Otherwise people would
  learn from their own record that they are about to be dismissed.
- The list of changed employees also has those whose row took effect since then.

The [decisions](../../compat/decisions.md) 13 to 18 say what we chose where the description is open.

## Checks

- A change takes effect at midnight in Denver, not in UTC, and shows as a change by itself.
- Corrections and removals keep the old row. Nobody can end up reporting to themselves.
- Someone who isn't allowed is refused for every table, and doesn't see planned rows of their own.
