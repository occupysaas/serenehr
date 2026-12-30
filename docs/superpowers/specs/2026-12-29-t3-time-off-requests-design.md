# T3: Requests and approval of time off

Status: built. Approved by the maintainer (2026-12-29), with the five calls at the end.

Issue: [#18](https://github.com/occupysaas/serenehr/issues/18). Needs T1 (balances), T2 (working
days) and A2 (approvals), which are built.

## Goal

People ask for time off and see what would remain. Whoever has to approve decides with the same
numbers in view. The balance is right afterwards without anyone entering it.

Not here: medical leave cases, balances that grow by themselves (T4), who else is away (T5), and
messages about what is waiting (N1).

## Approaches to the balance

- **Take the time off when the day comes.** Needs a daily job, and shows a balance that is already
  promised to someone.
- **Take it when someone asks.** Nothing is promised twice, but a refused request leaves two entries
  that never meant anything.
- **Take it on approval, and count what is waiting when checking (recommended).** Approval writes one
  `used` entry for each day, on that day. Waiting requests are only counted, so they leave no trace
  if they are refused.

## May a balance go below zero?

**Decided by the maintainer:** each policy says how far, and zero is the default.

- A policy gets "How far below zero", in the units of its category. Policies that exist get 0.
  Unlimited (`discretionary`) policies have no check.
- The check looks at **every day from the first day of the request on**, not only its last. It counts
  entries with later dates and all other waiting requests. So time off in March can't use up what an
  approved week in May needs.
- It is made when someone asks and again at the last approval, because the balance can change between.
  At approval the requests that still wait don't count: the first one gets the time.
- An adjustment by HR may still go below the limit: it records what is true.

Until T4, next year's days count only once someone has entered them with a date in that year.

## What a request costs

- `calendar.Days` says how long the person works each day. Holidays and free days cost nothing.
- In hours, a day costs its working hours. In days, it costs 1 if the person works that day at all,
  so a short Friday is a whole day.
- The person can ask for less on a day, such as half a day, and never for more than the day has.
  Two requests can share a day if together they fit in it.
- A request needs at least one day that costs something, and is at most a year long.
- **The amounts of each day are kept with the request.** A holiday or a part-time week that is added
  later doesn't change it. Whoever wants the day back changes the request.

### The hard cases

| Case | What happens |
|---|---|
| Crosses a holiday | The holiday costs nothing. |
| Crosses the year's end | Each day counts on its own date, so in its own year. |
| The policy changes while it waits | The limit of the policy at approval counts. |
| The policy ends while it waits | It can't be approved, only refused or cancelled. |
| The policy changes after approval | Nothing: the entries belong to the category. |

## States

`requested`, then `approved`, `denied`, `canceled` or `superceded`: the words of BambooHR's API,
with its spelling.

- **Asking:** for oneself with a policy of the category. Whoever may change someone's time off can
  ask for them too, or record it as already approved or denied. Nobody records their own.
- **Deciding:** as A2 says. Refusing asks for a note, approving can have one.
- **Changing:** makes a new request that replaces the old one, as in BambooHR's API. If the old one
  was approved, its days come back only when the new one is approved. Until then the old one stands.
- **Cancelling:** the person, while it waits, and once approved until the first day. After that, whoever may change their time off.
  Cancelling approved time writes entries that give it back. Nothing is removed.

## Who sees what

- The person, and whoever may see their time off, see their requests.
- **Whoever has to decide sees the request, also without other access to the person:** the name, the
  category, the days, the note, and the balance of that category before and after. Nothing else, and
  only while it waits for them. They can read again what they decided themselves.
- The page tells the person who it is waiting for by name.
- Notes can say why someone is ill. Opening someone else's is in the log, as with entries.

## Pages

- **Time off** gets "Ask for time off", and lists one's requests with their state.
- The dialog has the category, the first and last day, and a note. Below it stand the days that
  count, which can be changed one by one, holidays by name, and what would remain. It is updated
  while typing, and says at once if it is too much.
- **Approvals** starts with what waits for the person: approve, or refuse with a note. Its entry in
  the menu shows how many there are.
- A profile shows the person's requests to whoever may see their time off.

## BambooHR's API

| Operation | Here |
|---|---|
| `list-time-off-requests` | All its filters. `actions` says what the caller can do. |
| `create-time-off-request` | With `dates`, or `amount` spread over the working days in order. `previousRequest` replaces. |
| `update-time-off-request-status` | `approved`, `denied`, `declined`, `canceled`, `cancelled` |
| `create-time-off-history` | `override` is an adjustment. `used` answers 409, because approval already wrote the entry. |

One difference: in BambooHR, administrators can approve out of turn. Here they can only when nobody
else can decide, as A2 settled. They can still record time off for others as approved.

All four are added to both scripts in `compat/clients`.

## Checks

- Each row of "The hard cases", in hours and in days, and a part-time week.
- The limit: exactly at it, just past it, with waiting requests, and with approved time later on.
- Two requests at once that only fit alone, and two approvals at once: one of each is refused.
- Someone who isn't allowed, for each operation. An approver who sees the request and nothing more,
  and stops seeing it when it is no longer theirs.
- Cancelling before and after the first day, and replacing an approved request.
- In a browser: ask, approve as the manager, refuse, cancel, in light and dark, and in Hebrew.

## Calls made here

Approved by the maintainer with the rest:

1. A short working day costs a whole day in categories that are counted in days.
2. Approved time can be cancelled by the person until its first day, without asking again.
3. Refusing needs a note.
4. Holidays that are added later don't give days back by themselves.
5. Administrators can't approve out of turn.
