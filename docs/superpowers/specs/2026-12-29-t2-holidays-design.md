# T2: Holidays and working days

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Know for any person and day how long they work, and whether it is a holiday. Time off counts with it.

## Approaches to part-time

- **A percentage.** Short, but doesn't say which days: a day off on a free Friday would cost time.
- **A calendar of shifts.** Exact, and out of scope.
- **Hours for each weekday, from a day on (chosen).** Says which days and how long, and changes by
  date like a job does.

## How it fits together

- `workWeek` is one more table with dated rows, so it has the history, corrections, access and
  interface of the others. Without a row the company's usual week counts.
- A holiday has a first and last day and an audience as in BambooHR's API: everyone, people by
  location, department, division, job or employment status, or chosen people. More can be added and
  some left out, and it can be only for some countries.
- `calendar.Days` gives the hours of each day. On a holiday that applies they are 0.
- What counts is the job on that day. **Whoever may not see planned changes gets the days as they
  would be with today's job and week.**
- Everyone who works here sees the public holidays, and others only if they have them. Who may
  manage them is the permission `holidays.manage`, which HR has.
- How a holiday is paid is kept for programs, and not used: payroll is elsewhere.

## Checks

- Each kind of audience, together and against each other, and a part-time week that starts.
- Someone who may not manage holidays doesn't see one that is neither public nor theirs.
- In a browser: add, change and remove a holiday, and set a part-time week.
