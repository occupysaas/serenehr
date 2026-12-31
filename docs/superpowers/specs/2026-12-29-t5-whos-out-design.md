# T5: Who is away

Status: built. Approved by the maintainer (2026-12-30), with the six calls at the end.

Issue: [#20](https://github.com/occupysaas/serenehr/issues/20). Needs T3 (requests), which is built.

## Goal

People see who of their team is away, so that they can plan and know whom not to wait for. Others
see that someone is away, never why.

Not here: writing into other calendars, birthdays and anniversaries, warnings when too many people
are away, and messages (N1).

## Who sees whom

- **Everyone sees everyone.** Easy to explain, like the directory. In a larger company it shows
  everybody's absences to people who never work with them.
- **Only what roles allow.** One rule for everything, but access to time off also opens balances and
  reasons, so colleagues could get none of it.
- **One's own team, unless the company chooses everyone (recommended).** A rule of its own beside the
  roles, as the directory has.

**The team** is, with the jobs of today:

- whoever has the same manager, and the manager
- whoever is in the same department
- everyone below the person

Whoever may see someone's time off through a role sees them here too. Administrators see everyone.
An administrator can switch the company to "Everyone who works here sees everyone".

Whoever doesn't work here anymore sees nobody, and nobody sees them.

## What they see

- **The name, the photo if the directory has it, and the days.** Part of a day says "Part of the
  day". Nothing says which category it is, the amount, the note, or that a request waits.
- Only approved time off. Cancelled or replaced time disappears at once.
- **Neighbouring requests of one person are shown as one,** also over days on which they don't work.
  Otherwise two in a row would tell that they are of different kinds.
- **From 31 days back until 12 months ahead.** Further back, one could count someone's sick days.
  Whoever may see a person's time off isn't limited for that person.
- The holidays that the person who looks has themselves.

## Pages

- **Who is away** is a page of its own in the menu.
- On a wide screen it is a month, with a row for each person who is away in it and a column for each
  day. Weekends, holidays and today are marked. On a phone it is a list by day.
- Above it are the month, with back and forward, and a choice of whom to show: everyone that the
  person may see, their direct reports, or one department or location.
- At most 100 people on a page. It works with a keyboard, and a screen reader hears a table.
- **Approvals:** a request that waits also says who else is away on those days, of the people whom
  the approver may see here. "Nobody else is away" only speaks of those people, and says so.

## The calendar feed

- A person can make a private address on this page, for their calendar app to subscribe to. It is in
  the iCalendar format (RFC 5545), with one all-day event for each absence: "Noa Adler is away".
- They choose what it has: only their own time off, or everyone whom they see on the page. Their own
  events also don't say why.
- **The address is the key,** because calendar apps can't sign in. It has a random secret, of which
  the database only keeps a hash. It is shown once. Each person has one, and a new one ends the old.
- What it shows is worked out each time with the access that the person has then. When their account
  or employment ends, the address answers 404, as a wrong one does.
- The dialog says that the calendar app's company also gets these names. An administrator can switch
  feeds off for the whole company, which ends all of them at once.
- The secret never appears in the server's log, also when a request fails. The answer says that it
  must not be kept by caches or found by search engines.

## BambooHR's API

| Operation | Here |
|---|---|
| `list-whos-out` | With `start` and `end`, 14 days when they are missing. Holidays too. `filter=off` changes nothing, because there are no saved filters. |
| `list-whos-out-v1` | With pages, `filter`, `directReportsOnly` and `includePersons`. |

- Both follow the same rule as the page. Days outside the 13 months are left out without an error.
- **`timeOffTypeId` is the reason,** so it is only there if the caller may see that person's time off.
- They give one item for each request, with its id, because programs look requests up by it. So two
  requests in a row can be told apart there. For people who may not see the person's time off,
  neighbours are one item with the id of the first.
- `list-calendar-events` has birthdays and anniversaries too, and stays with C3.

Both are added to the scripts in `compat/clients`.

## Checks

- Each part of the team rule, from both sides: who is in it, and who is just outside it. Someone
  without an employee record, someone who left, and someone who changes department.
- No answer, page or feed has a category, amount or note for someone who isn't allowed, and none has
  requests that wait, were refused or were cancelled.
- The first and last day that can be seen, and neighbours over a weekend and a holiday.
- The feed: a wrong and an old address, a role taken away, an account that ended, feeds switched off,
  names with commas and line breaks, and a failed request that leaves no secret in the log.
- In a browser: the month, the list on a phone, the choice of people, making and ending a feed, and
  the approver's line, in light and dark, and in Hebrew.

## Calls made here

For the maintainer to approve with the rest:

1. People see their own team. An administrator can open it to everyone.
2. Those who may not see someone's time off can look back only 31 days.
3. Requests in a row look like one absence.
4. The feed can have colleagues in it, with a warning, and administrators can switch feeds off.
5. Approvers see who else is away.
6. BambooHR's time off type is left out for whoever may not know it. Its libraries accept that,
   which the client checks will confirm.
