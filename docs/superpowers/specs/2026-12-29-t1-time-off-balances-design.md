# T1: Policies and balances

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

A company says what time off there is and who has which, and every balance can be explained.
Accruing by itself is T4, and requests are T3.

## Hours or days, and rounding

- **Everything in hours.** One unit, but a company that gives 25 days would see 187.5 hours.
- **Everything in days.** Short, but wrong for whoever counts sick leave by the hour.
- **Each category says which (chosen),** as in BambooHR's API. It can't change once there are entries,
  because nobody could say what they mean then.

Amounts are kept as decimals with up to 4 places and are never rounded when they are added up. Only
what is shown is rounded, half away from zero: to 2 places, or what a program asks for.

## How it fits together

- A **category** (Vacation) has **policies** (Full-time, Part-time). Someone has at most one policy
  of a category. A policy is `manual`, with a balance that people enter, or `discretionary`: not
  limited, without a balance. T4 adds `accruing`.
- A **balance** is the sum of dated entries and is kept nowhere else. Entries are never changed or
  removed: another entry corrects a mistake. Each shows its day, amount, note, who made it, and the
  balance after it.
- Ending a policy keeps the entries. They count again with the next policy of the category.
- Categories and policies are archived, not removed. Whoever has one keeps it.
- Access to someone's time off is given in roles like access to a field, called `timeOff`. People see
  their own and managers that of everyone below them. HR changes it. The categories and policies need
  the permission `timeoff.manage`.

## Checks

- Sums, rounding, days before and after today, the year's use, and a policy that ends and comes back.
- Someone who may see an employee but not their time off, a manager, and nobody signed in.
- In a browser: a category, a policy, giving it to someone, adjusting, and the entries.
