# I3: Import time off and files

Status: waiting for the maintainer's approval. The opening balance (approach A) was chosen on 2026-12-31.

## Goal

After its people, a company brings their time off, its holidays and their files from BambooHR. On the day of
the move everyone has the balance that they had there, and can see where it comes from.

It must never happen that something is missing and nobody is told. That is the rule of
[I2](2026-12-31-i2-import-bamboohr-design.md), and what isn't said here is as it is there.

## What there is

"Import people, From BambooHR" gets three parts. Each is a run of its own, with the key entered again.

```text
From BambooHR
  1  People and their history     last on Feb 20, 2027
  2  Time off and holidays        not yet
  3  Files                        not yet
```

The second and third need the ids that the first one noted. Before that, they can't be opened and say why.
Whoever BambooHR has and we don't is counted in the report, and nothing of theirs is copied.

## Time off and holidays

The steps are those of I2: connect, what to read, reading, report, choices, preview, import. What was read
waits in the browser tab. The preview is the import, taken back.

### What our server asks for

All of these are in BambooHR's MIT-licensed description and accept a key.

| Operation | For | Requests |
|---|---|---|
| `list-time-off-types`, `list-time-off-policies` | Categories and policies | 2 |
| `list-employee-time-off-policies-v1_1` | Who has which policy | 1 for each person |
| `get-time-off-balance`, 4 decimals | The balance on the day of reading | 1 for each person |
| `list-time-off-requests` | Requests, one calendar year at a time | 1 for each year |
| `list-company-holidays` | Holidays | 1 for each 100 |

Requests are read from the year of the earliest hire date until two years from now. One that is in two years
comes twice and counts once.

### The balance

**The day** is the one on which the balances were read, by our company's time zone. The import has to be on
that day too. After midnight the page says that it has to read again, because something may have been
credited here since.

**One rule, for the first run and every other:** after everything else of the run is written, the difference
between BambooHR's balance on that day and ours is added on that day, if there is one.

```text
Mar 1, 2027   Balance from BambooHR    +12.5     12.5 days
Mar 8, 2027   Used                      -1       11.5 days
```

- It is an entry of a new kind, `opening`, not an adjustment with a note. So everyone reads it in their own
  language. Under it is: "This is what BambooHR had on this day. What came before is only there."
- In a later run the line says how much was added or taken to match BambooHR again. The first one stays.
- It isn't counted as earned, and not as used.
- A category without a limit has no balance and gets no entry.
- From the next day on, the rules of the policy here count for it, also if that is the day on which only a
  part carries over.
- "Used this year" also counts the days that the balance had already, or it would be too low.
- If BambooHR's balance is missing or was refused, that category of that person stays as it is here, with
  the requests and the policy, and is listed. Without the balance nobody can tell which absences it has
  already.
- Nobody's earlier accruals, corrections or expired days are copied. The description has no way to read
  them.

### Who earns what from then on

A balance needs a policy here. The page shows each of BambooHR's policies that somebody has, and asks for
one of:

- **One of our policies** in the same category. For a policy that accrues this is the way: its schedule is
  set up here beforehand, and the page links to where.
- **A new one,** with BambooHR's name. Possible for policies by hand and without a limit.
- **Keep the balance only,** for one that accrues. It becomes a policy by hand, and the page and the report
  say in so many words that nobody earns anything with it until it is replaced.

For a policy that accrues here the page also asks **from which day time is earned here**. It starts with the
day after the balance. Whoever moves in the middle of a month sets the first day that BambooHR hasn't
credited yet. That period then counts in part, also if the policy gives new people a whole first one.
Someone hired later starts on that day. The preview says when the first time is credited, and how much.
Whatever is credited here until the day of the balance is made up for by the rule above, so the total is
right on that day in any case.

Someone who has a policy in that category here already keeps it, and the preview says so. If one has a limit
and the other doesn't, that category of that person is left out with the reason. Give them another policy
here first.

Schedules aren't copied. That is more than this item has, and ours don't have every rule of theirs.

### Requests

- **Approved ones** come over as approved, with their days and amounts exactly as they are there. They are
  not worked out again with our holidays and work weeks. Days until the day of the balance take nothing,
  because the balance has them already. Later days are taken from it as usual.
- **Denied, canceled and replaced ones** come as a record.
- **Those that still wait** aren't copied. They are listed, with who and when. Decide them in BambooHR and
  run this again. Copying them would ask managers here about something that they may also answer there.
- **If an imported request is canceled or replaced here,** the days that the balance had already come back
  on the day that it is canceled, in full. On their own days, an old carry-over could take them again. Later
  days come back on their own days, as usual. So each day of a request keeps whether the balance had it.

- The request says "Imported from BambooHR" where others have who approved it. BambooHR only gives an
  account's number for that. The day it was asked is BambooHR's.
- **Notes** can say why someone was ill. They come only if that is ticked. It isn't at first, and the report
  says that they stay behind.
- Nobody gets an email or a notification about anything imported.

**Requests that are here already:** one of the same person, category, days, amounts and state is taken as
the same, if there is exactly one on each side. Any other that overlaps time here which is approved or
waits, after the day of the balance, and leaves too little of a day, is left out with the reason.

**A second run** finds requests by BambooHR's id. If one was canceled, denied or replaced there, or has
other days or amounts, it becomes the same here, and what it took before comes back exactly once.

**If one was canceled here and is still approved there,** it stays canceled, and the balance of that
category of that person isn't matched this time. Otherwise the days that came back would be taken again. The
preview lists it.

**Someone who has no policy for a category there,** such as people who left, gets their past requests as a
record. Nothing is taken for them.

### Categories

Matched by name, or chosen, or made new, or left out with everything in them. Hours only go with hours and
days with days. A category that requests have but the list doesn't was deleted there. It is made as
archived.

### Holidays

- All that the account has, with name, days, countries, who has them, and pay, in the same form, which T2
  took from the same description.
- One with the same name and first day is taken as the same and corrected if it differs.
- Who has it can name departments, places and people. They are found by the ids of the first part. If one
  isn't here, the holiday is left out with the reason.
- The rule is copied, not the list of people. Someone who is only here, in a department that has the
  holiday, has it too.

## Files

Files can have 25 MiB each, so they can't wait in a browser tab, and all can't be in one transaction.

1. **Connect,** as before. The key stays in the page until the last file is copied or the person leaves it.
2. **Reading:** the list of files, one request for each person (`list-employee-files`). No file yet.
3. **Categories:** each of BambooHR's with how many files and how large. Each goes to one of ours, to a new
   one, or is left out.
4. **Overview:** how many files and megabytes come, by the sizes in the list, and which can't: over 25 MiB,
   empty, or of someone who isn't here. It says how much larger the database and each backup get.
5. **Copying:** our server fetches one file at a time (`get-employee-file`) and stores it before the next
   one. A bar, the number left, "Stop" and "Continue".
6. **Done:** what was copied, and each file that wasn't, with the reason and "Try again".

There is no preview that is taken back. Nothing here is changed or replaced, only added.

- **Each file is stored with its BambooHR id in one transaction, and an id counts once.** After a stop, a
  lost answer, in a second run or in two tabs it isn't copied again.
- If what arrives has another size than the list says, it isn't stored, and is listed.
- If the size in the list changed since an earlier run, the file is listed as changed there. Ours stays.
- **A file that was deleted here doesn't come back,** also if the person was deleted. It may have been
  deleted because it had to be. Only its number in BambooHR is kept for that. One that was renamed or moved
  here stays as it is. The overview counts both.
- Name, day and "shared with the employee" are BambooHR's. Names are cleaned as in E5. Who uploaded it isn't
  copied, because it is only a name there. The log says who imported it.
- **Medical files:** for each category that wasn't copied from before, "Does it hold medical files?" must be
  answered, and nothing is ticked at first. If yes, it can only go to a medical category here.

- File names are only in the page. They are never in our log, in errors or in the list of imports.
- A file goes straight into the database, with the limits for memory and time of an upload in E5. It is
  never opened or given to the browser.

## Who may do it

| Part | Needs |
|---|---|
| Any of it | Permission to add employees, as in I2 |
| Balances and requests | May change time off for everyone |
| New categories and policies | `timeoff.manage` |
| Holidays | `holidays.manage` |
| Files and their categories | An administrator |

What someone may not do isn't offered, and the server refuses it if it is asked anyway.

Files need an administrator because names and categories from BambooHR can be medical before anybody here
has said so.

## What couldn't be read

- A person whose balance or policies are refused, or whose balances lack a category that they have a policy
  for.
- Requests can be hidden without a word. Someone who used time this year by their balance, but has no
  approved request this year, is listed.
- A request whose days don't add up to its amount is copied with its days and listed.
- No files for somebody can mean that there are none or that the key may not see them. The report says so.

As in I2, going on with gaps takes a tick.

## Limits

2,000 people, and 32 MB for time off, as in I2. Files have no limit for the sum. At 200 people, reading time
off takes about 420 requests, and the list of files 200.

## Approaches

**The balance**

- **A. One entry on the day of the move (chosen by the maintainer).** It is BambooHR's number and every line
  is true. How it came about can't be seen here.
- **B. Work backwards from today.** Each earlier absence is in the balance, but the first number is one that
  nobody ever had.

**The run**

- **Three runs (proposed).** Each is short and can be done again alone. People exist before their time off
  comes. The key is entered three times.
- **All in the run of I2.** The key is entered once. But a mistake in a holiday would hold up everyone's pay
  history, and files can't be part of the preview anyway.

## Checks

A made-up BambooHR in the tests, as in I2. No test and no agent uses a real account or the network.

- The balance here is BambooHR's on the day, for hours and days, below zero, with four decimals, and with a
  policy that credits at the beginning and at the end of a month, moved on the first, a middle and the last
  day.
- A carry-over on the day after the balance, and one before it.
- A request before, after and across the day of the balance, canceled or replaced here afterwards, with a
  balance at its limit.
- A balance read before midnight and imported after it is refused.
- A policy with a limit there and one without here, and the other way round.
- "Used this year" is BambooHR's after the import.
- A second run without changes writes nothing. After a new request, a canceled one and another balance
  there, it ends at BambooHR's balance. After one that was canceled only here, the days that came back stay.
- Requests that wait, lack days, overlap, are of a deleted category or of someone who isn't here.
- No email and no notification.
- A holiday for a department that isn't here isn't made.
- Files: too large while it says it is small, empty, gone, refused, cut off halfway, the same one twice at
  once, deleted here, a name with a path or directional marks, a redirect to another server.
- Someone who may not add employees, may not change time off, may not manage holidays, and isn't an
  administrator.
- The key and file names are in no log, error or table other than the file's own.
- Browser tests on a desktop and a phone, in light and dark, in Hebrew too.
- Made-up time off for 200 and 2,000 people, timed by hand. No required test measures time.

## Not here

- Working out old accruals again, and copying schedules.
- Files of the company, photos, and signatures that are still open.
- Comments and who approved.
- Keeping both systems in step after the move.

## Calls to check

1. Schedules of policies are set up here by hand before, not copied.
2. Requests that wait are listed, not copied.
3. Notes of requests stay behind unless ticked.
4. In a later run BambooHR's balance counts again, also over what was adjusted here. The preview shows it.
5. A file deleted here never comes back, unlike a row in I2.
6. Time off and files are runs of their own, and the key is entered again.
7. Only administrators can import files.
8. Someone whose balance can't be read gets nothing in that category, also not their requests.

Codex read a draft as the builder. Its 15 findings are settled above.
