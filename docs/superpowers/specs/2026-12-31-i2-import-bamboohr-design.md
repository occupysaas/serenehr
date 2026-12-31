# I2: Import from a BambooHR account

Status: approved by the maintainer on 2026-12-31.

## Goal

A company that leaves BambooHR brings its people, their whole history and its own fields into SereneHR
with an API key. It sees beforehand what comes over and what couldn't be read, and can do it again
later without anyone being there twice.

It must never happen that something is missing and nobody is told.

## What there is

"Import people" asks first: from a file, or from BambooHR. The second has six steps.

1. **Connect.** The company's name in the BambooHR address, and an API key. The page says which access
   the key needs.
2. **What to read.** The fields and tables that the account has. Those that we have too are ticked. The
   others are ticked by an administrator, one by one or all at once.
3. **Reading.** A progress bar. Nothing is written.
4. **Report.** What was found, and what couldn't be read.
5. **Choices.** Which field goes where, and unclear values.
6. **Preview**, then "Import", as with a file.

```text
Report
  212 people, 38 of them left              all read
  Job history              540 rows        all read
  Pay history              0 rows          empty, or not visible to this key
  Employment status        251 rows        no comment in 12 rows: not visible, or not there
  T-shirt size             97 people       new field
  Certifications           64 rows         new table
  Social security number   not copied      SereneHR doesn't keep it encrypted
  Time off, files          not part of this import
```

Only what is ticked is asked for. So what nobody wants never leaves BambooHR.

## Where the data waits

**In the browser tab.** Our server asks BambooHR, passes the answer to the page and keeps nothing. The
page sends what was read with the preview and with the import, as I1 does with the file.

- **The key** is only in the page's memory and goes with each request to our server. It is dropped when
  reading ends, so before the preview. It is never in an address, a log, an error message, the database
  or the browser's storage. The page then reminds the person to delete the key in BambooHR.
- **Too many requests:** we wait as long as BambooHR says, or longer each time if it doesn't say, and go
  on with the same request. The page shows that it waits.
- **The connection breaks:** what was read stays, and "Continue" goes on from there.
- **The tab is closed:** everything read is gone. Reading starts again. The page warns before closing.
- **The key is refused halfway:** the page asks for one and reads from the start, because another key can
  see other things.

## What our server asks for

Only reading, only these operations of BambooHR's MIT-licensed description, and all accept a key:

| Operation | For | Requests |
|---|---|---|
| `list-fields`, `list-tabular-fields`, `list-list-fields` | What fields, tables and choices exist | 3 |
| `list-employees` | Everyone with the standard fields | 1 for each 250 people |
| `get-employee-table-data` with `all` | One table for everyone | 1 for each table |
| `get-employee` | Fields that the list doesn't have | 1 for each person and 400 fields |

The operations made for custom fields and custom tables take only OAuth, not a key. So we learn about
them from the general lists, which say less: not whether a table has dated rows, and not whether a field
is calculated or encrypted.

- The address is always `https://<name>.bamboohr.com`, and the name can only have letters, digits and
  hyphens. Redirects aren't followed. So nobody can use this to reach another server.
- One request at a time, and answers have a size limit.
- An error page from BambooHR is never shown. The person gets our words for its status.

## What couldn't be read

The key can do what the person who made it can do. The page asks for a key made by someone who can see
every employee and every field.

BambooHR leaves out most of what a key may not see without saying so. So we compare, for each person and
each row, and keep "not there" apart from "empty":

- `list-employees` names the fields it held back for each person. The report counts them as not visible.
- Anything else that we asked for and that isn't in the answer is "not visible, or not there". The
  description doesn't let us tell which. The same goes for a table without any row.
- The number of people that BambooHR says it has is compared with those that came. We never filter or
  sort by a field, because that would hide people.
- Someone whose name is held back can't be imported, and is counted.

**The import can go on with gaps,** but only after a box is ticked under the list of them. A gap never
empties anything here, and never takes over the value of another row.

## What is copied

- **Standard fields** that we have too. They are matched by BambooHR's names for them. Each can be
  changed or left out on the page.
- **Job, pay and employment status: every row,** past and future, with its day, exactly as it is there,
  also if two rows say the same. Rows of the same day go by BambooHR's row number.
- **If a history can't be read,** the current values of the list are taken instead, as one row, and the
  report says that the earlier ones are missing.
- **If the history and the current value disagree,** the history counts, and the person is listed.
- **Fields that we don't have** become custom fields, if we have the type. The key can't tell us whether
  a field holds something secret, so an administrator ticks each one.
- **Tables that we don't have**, such as emergency contacts and the company's own, become custom tables.
  With a column `date` it is suggested as a table with dates, otherwise as a plain list. The person can
  change that before it is made, not after.
- **Choices**, also archived ones that a row still has. They are added as archived.
- **Nobody new sees anything new.** No role gets access to a new field or table. Only administrators and
  roles that have everything see it, and it counts as sensitive in the log.

**Never asked for, and said so in the report:** social security and other national identity numbers, passports,
and company credit cards, by BambooHR's names for them. Our custom fields aren't encrypted, and these do the
most harm if they leak. A field that a company made itself for such a number has a name we can't know for
sure. If the name looks like it, the page warns before it is ticked.

Also not copied: values that follow from others, such as age, and fields of a type we don't have.

## Who is who, also the second time

- We keep BambooHR's id of each person, table row, field, table, column and choice, with the name of the
  account. A second run finds them by that, even if a number, a label or an email address changed. I3
  needs the same for time off and files.
- Someone without such a note is found as in I1: by employee number, or else by work email. Unlike in I1,
  someone with neither can be imported, because the id is enough.
- The rules of I1 for contradictions and for the same name stay.
- If the ids here belong to an account with another name, the page asks whether it is the same company
  under a new name. If not, the ids aren't used.

**Rows that are here already,** by hand or from a file, have no id of BambooHR. A row with the same day in
the same table is taken as the same one, if there is only one on each side, and is corrected if it
differs. Other rows here stay. If one of them is later than BambooHR's last, it stays the current one, and
the person is listed, because the current value then isn't BambooHR's.

**A second run** brings what is new or different in BambooHR. A row that was corrected there is corrected
here too, not added again. If someone changed the same value here in between, BambooHR's counts, and the
preview shows both. A row that didn't come this time stays here and is listed as "not returned": it can be
deleted there or hidden from the key. A row deleted here comes back, and the preview shows it. A field of a
person that is empty there and not here stays, and the preview says so.

## Managers

Where BambooHR gives a manager's id, it is used. That is so for the current manager. The description
doesn't say whether earlier jobs have one. If they only have a name, it counts if exactly one person in
the account has it, and only if the key could read the names of everyone. Otherwise the row is imported
without the manager, and the result says so. A manager who is not there is never filled in from the row
before, because managers get access to people. Circles are handled as in I1.

## The preview is the import

As in I1: the same code in one transaction, taken back at the end of a preview, and compared again
before the import. New fields and tables are made in that transaction too, so a preview leaves none.

A person is imported whole or left out with the reason. Two things can be missing, and the preview lists
both: a row without a day or without a value it needs, such as the amount of a pay row, and a manager who
can't be found. People who left need the day they left, from the status history or the termination date.

What the page sends is checked again as if it came from a stranger: who may change what, what is never
copied, the limits, and ids that are there twice.

## Who may do it

- Reading and importing take the permission to add employees, and only what the person may change for
  everyone can be matched, as in I1.
- Making new fields and tables takes an administrator. Others see them in the list and can't tick them.
- As in I1, nobody learns from a match or a difference about someone or something they may not see.
- The report shows data from BambooHR to someone who has a key for it. Old values from here are noted in
  the log as opened.
- The log has every change under the importer's name. The list of imports says "BambooHR" and the numbers.

## Limits

2,000 people and 32 MB in one import. SereneHR is made for 20 to 200 people. More is refused after the
list of people. The size is counted while reading, and reading stops with a message when it is reached.

## Approaches

- **The browser tab keeps what was read (chosen).** Nothing personal is left on the server and there is
  nothing to delete. Closing the tab means reading again.
- **Our database keeps it, encrypted, until the import is done.** The tab can be closed. But a copy of
  everyone's pay has to be protected, deleted and kept out of backups.
- **Write person by person while reading.** Needs little memory. But there is no true preview, and a stop
  leaves half a company.

## Checks

A made-up BambooHR in the tests answers as the description says. No test and no agent uses a real account.

- It holds back a field, a column, one cell, a table, a name and a whole person: each is in the report as
  far as it can be known, and nothing is emptied.
- Rows that say the same, two on one day in any order, without a day, and with an archived choice.
- An import after I1 for the same people makes no row twice.
- Fields and choices that got a new name between two runs.
- It says "too many requests" with and without a time, breaks off, answers slowly, sends an error page,
  refuses the key halfway, repeats a page, and redirects to another server.
- The key is in no log, no error and no table of the database.
- A name of an account such as `evil.example/` or `localhost#` is refused.
- A second run changes nothing. After corrections, additions and deletions there it does what is above.
- Preview leaves nothing behind, also no field, table or choice.
- Managers: earlier ones with a name that two people have, someone who left, a circle.
- Someone who may not add employees, someone who may not change pay, and someone who isn't an
  administrator.
- Text with scripts, Hebrew and very long words. Browser tests on a desktop and a phone, light and dark.
- 200 and 2,000 made-up people, run by hand. No required test measures time.

## What we don't know

We only have the description. How a real account names the columns of pay and status, what it does at its
limit, and whether hidden fields really are left out, is seen in I4 by the maintainer. Until then the page
lets every column be matched by hand, and `docs/known-gaps.md` says so.

## Not here

- Time off, holidays, files and photos (I3 has time off and files), goals, hiring, accounts and roles.
- Keeping both systems in step. This is for moving, though it can be run again until the day of the move.
- Signing in to BambooHR with OAuth.
- Deleting here what was deleted there.

## Calls to check

1. In a second run BambooHR's value always wins over one that was changed here, and the preview shows it.
   The other way would be to leave alone what BambooHR didn't change since last time. That is safer for
   a company that already works in both, and means keeping a fingerprint of every value.
2. A row of the same day that is here already is taken as BambooHR's and corrected.
3. Identity numbers and credit cards are never copied. Other unknown fields come only if an administrator
   ticks them.
4. The import can go on although something couldn't be read, after a box is ticked.
5. We keep BambooHR's ids and the name of the account.
6. At most 2,000 people.
