# T4: Accrual and carry-over

Status: built. Approved by the maintainer (2026-12-29), with the six calls at the end.

Issue: [#19](https://github.com/occupysaas/serenehr/issues/19). Needs T1 (balances), which is built,
and changes the check of requests from T3.

## Goal

Balances grow by themselves, as each policy says. Everyone can see where each part of a balance
comes from, and ask today for time off that they will only have earned by then.

Not here: checking a policy against state law, clocking in and out, paying out what is left when
someone leaves, and BambooHR's newer operations for managing policies (C3).

## Approaches

- **Work everything out whenever someone looks.** Nothing can be added twice, because nothing is
  kept. But correcting a hire date or a policy silently changes every balance since then.
- **A nightly job writes entries.** The past stays as it was. But a night without the job leaves
  wrong balances, and nobody can see what they will have in summer.
- **Write the past, work out the future (recommended).** One function says what someone earns
  between two days. For days that have come, the result is written as entries. For later days it is
  only worked out. Each assignment keeps the day up to which it was written, and what is shown
  always adds the part after it. So a late job makes no balance wrong.

The job runs in the server at its start and after each midnight in the company's time zone. It
catches up on days that it missed. It locks the assignment, and writes the entries and the new day
together, so a second run or a second server adds nothing.

## What a policy says

A policy gets a third kind, `accruing`, with a schedule:

| Part | Choices |
|---|---|
| How often | each day, week, two weeks, half month (1st and 16th), month, quarter, half year, year, or work anniversary; or by hours worked |
| When in the period | on its last day, or on its first |
| Levels | an amount from the start, and others after some days, weeks, months or years of service. The first level can start later too: that is the waiting time. |
| New level in the middle of a period | from that day, by the share of days, or from the next period |
| First period | by the share of days, or in full |
| Highest balance | for each level, or none. What would go above it isn't added. |
| Carry-over | a day of the year, January 1 at first; how much may stay, for each level; and whether a balance below zero starts again at zero |

- Weeks start on Monday. Two-week periods are counted from the schedule's first Monday.
- Shares are calendar days of the period, rounded to 4 decimals.
- Years of service count from the hire date, and without one from the day the policy starts.
- On the day of the carry-over, first the rest is cut, then the new time is added.
- Someone who has left earns nothing from the day after. The last period counts by its share.
  Time that was added on the first day of a period isn't taken back.

**Hours worked.** SereneHR has no time clock. HR enters how many hours someone worked up to a day,
and the policy says, for example, 1 hour for every 30. Each such record becomes one entry.

## What was already earned

**The decision that the brief asks for.** Recommended: what was earned stays.

- A changed schedule is a new version that counts from a day, today or later. Entries before it
  stay, and the running period is split at that day by its share of days. Time that was already
  added for the whole period stays, and the new version starts with the next period.
- Giving someone another policy of the category, or ending one, works the same way from today.
- Whoever wants a change to count for the past adjusts the balance, which leaves a note of why.

The other choice is to work out everything again from the start. It repairs mistakes by itself, but
can take days from people who have planned with them.

### When something is entered late

If time off in December is entered in January, too much was cut on January 1. So an entry with a
date before the last carry-over works that carry-over out again, and the difference is
written as its own entry. Nothing is changed or removed. Older carry-overs, and
time that wasn't added because of the highest balance, stay as they are.

## When a policy starts

- Giving someone an accruing policy asks from which day it counts. The hire date is suggested for
  new people, and today for whoever is here longer.
- An earlier day adds everything since then. The dialog shows the balance that this gives **before**
  it is saved.
- An existing `manual` policy stays as it is. To let a balance grow, HR gives people an accruing
  policy of the same category. The entries stay, because they belong to the category.

## Requests

The check of T3 stays: on no day from the first day of the request on may the balance be below the
limit. It now also counts what will be earned and cut by each day. The request itself is part of
that: time taken in December isn't cut in January.

It looks ahead to the last day of the request or the last entry, whichever is later. Time that
someone is promised can still be missing in the end, for example because they work fewer hours.
Then the balance goes below zero, as it does with an adjustment.

## What people see

- **Policy:** the schedule in a small dialog, with levels as rows. Beside it stands **a worked
  example**, updated while typing: a made-up person who starts on a day that can be changed, and
  each entry of their first two years. It uses the same function as real balances.
- **Time off:** the balance today, what comes next and when, and what will be cut at the next
  carry-over if it isn't used. Entries say "Earned for March" or "Not carried over".
- **A balance on another day:** someone picks a date and sees what they will have.

For example, 1.25 days a month from March 16, at most 5 days carried over:

| Day | Entry | Amount | Balance |
|---|---|---|---|
| Mar 31 | Earned for March, 16 of 31 days | 0.6452 | 0.6452 |
| Apr 30 to Dec 31 | Earned, 9 months | 11.25 | 11.8952 |
| Jan 1 | Not carried over | -6.8952 | 5 |

## BambooHR's API

| Operation | Here |
|---|---|
| `accrualStartDate` when policies are given or listed | Kept and returned for accruing policies. |
| Estimate of future balances (`end`) | Counts what will be earned by then. |
| Policies and their kind | `accruing` appears. |

The schedule has the same parts as in BambooHR's description, so that C3 and the import (I3) can
fill it. Carry-over on the work anniversary isn't in that description and is left out.

## Access

As in T1: `timeoff.manage` for policies, and the access to someone's `timeOff` for the rest. Hours
worked are entered by whoever may change that person's time off.

## Checks

- Each interval, on the first and last day, with a leap year, the 31st, and a hire date of
  February 29.
- Waiting time, a new level in the middle of a period, the highest balance, and carry-over with a
  balance above, below and exactly at its limits.
- Running twice, two runs at once, and a server that was off for 40 days: the same entries as day by
  day.
- For made-up schedules: what was worked out ahead equals what is written later.
- A changed schedule, another policy, leaving, and time off entered late.
- Requests for time that will be earned, that would be cut, and across a carry-over.
- Someone who isn't allowed, for each operation. In a browser: a schedule with its example, giving
  it to someone, and asking for time that isn't earned yet.

## Calls made here

Approved by the maintainer with the rest:

1. What was earned stays when a policy changes. Changes count from today or later.
2. People can ask now for time that they will have earned by then.
3. Hours worked are entered by HR, because there is no time clock.
4. Years of service count from the hire date, not from the day the policy starts.
5. Someone who leaves earns the share of their last period, and time added in advance isn't taken
   back.
6. Time off entered late corrects the last carry-over by itself, with an entry that shows it.
