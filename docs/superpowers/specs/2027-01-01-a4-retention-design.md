# A4: Keeping and deleting records

Status: approved by the maintainer on 2027-01-01. Codex read a draft as the builder, and its questions are settled below.

## Goal

Nobody can be deleted from SereneHR today, and everything is kept forever. With A4 a small company without a lawyer or
a records specialist can keep what the law asks for, delete the rest, and answer somebody who asks for their data or
for its deletion.

**It would be a failure if** a record was deleted that the law or a claim needs, if something about a person stayed
behind that we said was gone, if somebody who was deleted came back, or if it needed so much work that nobody did it.

SereneHR helps a company to follow the GDPR. It can't make a company compliant, and no text says so.

## The rules

One set for the whole company. Each kind of record has two periods, both counted from **the day somebody left, or the
day the record was made if that is later**, such as a tax form that arrives after they left:

- **Required:** how long the law asks the company to keep it. 0 means that no law does.
- **Kept:** when it is due to be deleted. It is never shorter than what is required.

| Kind | Required | Kept | US source for what is required |
|---|---|---|---|
| Address, birth date, job history, requests for changes | 3 years | 3 years | 29 CFR 516.5, 1627.3(a) |
| Pay history, tax forms | 5 years | 5 years | 26 CFR 31.6001-1(e): 4 years after the tax is due or paid, which can be up to a year after |
| Time off | 3 years | 3 years | 29 CFR 825.500(b) |
| Reviews, goals, performance files | 2 years | 2 years | 29 CFR 1602.14 (1 year), 1620.32(c) (2 years) |
| Onboarding files | 3 years | 3 years | 29 CFR 516.5(b) |
| Work authorization (I-9) | 3 years | 3 years | 8 CFR 274a.2(b)(2)(i): 3 years after hire or 1 after leaving, whichever is later |
| Signed policies, general files | 1 year | 3 years | 29 CFR 1602.14 |
| Medical files | 30 years | 30 years | 29 CFR 1910.1020(d)(1)(i) |
| Fields and tables of the company's own | 1 year | 3 years | 29 CFR 1602.14. We can't know what is in them. |
| Photo, pronouns, marital status, private phone and email, LinkedIn | 0 | 3 months | None |
| Account, sign-ins and notifications | 0 | 3 months | None |
| The log, from the day of each entry | 0 | 7 years | None: our choice |

- A kind is due as a whole, when its latest record is. If nobody knows when an imported file was made, the day of the
  import counts.
- Each category of files has its own periods. A new one starts with those of general files, or of medical files if it
  is medical. A file that is moved keeps the longest periods it ever had, until an administrator confirms the shorter
  ones.
- **The name, employee number and status history go last,** once no other kind is left. The rest needs an owner, and
  without a status somebody would count as working here again.
- Somebody who is hired again isn't a former employee, and nothing about them is due. If they leave again, the periods
  start again.

**Nothing can be deleted before an administrator has confirmed the rules.** The page first asks:

- **US rules:** the table above, with a link to each source. It says that states can ask for more.
- **Other rules:** every period is empty and has to be filled in. The page says that the GDPR has no periods of its
  own, and that what counts as required is the law of the EU or of a member state, not of the US.

A change to the rules is confirmed in the same way, says how many people more are due because of it, and is in the
log.

## What is due

`/records`, for administrators only. Pay, medical files and everything else are in one place here, so no other role
gets it.

```
Records                                                     [Rules]  [Holds]
Asked for       Dana Example   copy and deletion   answer by 2027-02-01
Due             3 people
  Dana Example  left 2022-03-31    Reviews, goals, photo        [Look at it]
  Ivo Example   left 2020-11-15    Everything                   [Look at it]
On hold         1 person
Log             1,204 entries older than 7 years                [Delete them]
```

- It is worked out whenever the page opens. No delete-by dates are stored, so a new period, a hold or a rehire counts
  at once.
- **Look at it** shows each kind with how much there is, the day it is due and why it is kept until then.
- Administrators get a message on the first of a month if something is due, and nothing otherwise.
- **Nothing is ever deleted by itself.**

## Deleting

1. The administrator chooses kinds that are due, or people with all that is due.
2. The dialog lists what goes and what stays, and asks them to type the person's name.
3. The server checks the rules, holds and dates again, and does it in one transaction. If anything changed since the
   page was opened, nothing is deleted and the page shows how it is now.

- **What others have stays.** Reviews that the person wrote about somebody belong to that person. Where the name
  stood, as a manager, a writer, who decided a request, or in a field or table of the company's own, it says
  `[Redacted]`. That also counts for earlier versions in a history. If a name there could be one of two people, it
  goes too.
- **What nobody else needs goes:** their drafts and unfinished reviews, and messages about them in anybody's inbox.
- **What is still needed has to be passed on first.** If they decide a kind of request by name, or a request is
  waiting for them, the page lists that and asks for somebody else. Reports they shared pass to the administrator.
- **Free text by others can mention the person.** SereneHR can't find that reliably. The dialog and the guide say so.
- **The log keeps its entries.** They have numbers and no names. The number of somebody who was deleted shows as
  `[Redacted]`. One new entry says who deleted which kinds of whom, and when.
- **What was deleted is written down** in a list of its own: the person's number here and in BambooHR, the kinds, the
  day, who did it, and the reason if there is one. It has no name, and the page asks to leave names out of the reason.
  It is kept without a limit, because the next point needs it. The reasons go when the log of that day does.
- **They don't come back.** An import from BambooHR leaves out people and kinds on that list, and the preview says how
  many. An administrator can allow it again, for example after a rehire. A file with their name can't be recognized,
  and the guide says so.
- The last administrator can't be deleted.

**Deleting the log.** Its protection stays: the database refuses every change, and every deletion of an entry younger
than the confirmed period, whoever asks. Without confirmed rules it refuses all, and a hold keeps the entries about
its people.

**On the ordinary pages** everything can be deleted as today while somebody works here, because that is how mistakes
are corrected. Once they have left, what the law still requires can only be deleted here, so that nobody gets around
the rules.

## When somebody asks

An administrator notes that somebody asked for a copy, for deletion or both, and on which day. This also works for
somebody who still works here.

- The page shows the day by which to answer: one month later, as in Article 12(3) GDPR. Administrators get a message 7
  days before, and on the day. They can move it by up to two months once, with a reason.
- **For deletion,** everything whose required time is over can go at once, also if the company usually keeps it
  longer. The page says for each kind that stays why, and until when, so that the administrator can write that in the
  answer.
- For somebody who still works here only the photo and the other voluntary details can go. The rest is needed for the
  job. Those details also go from earlier requests for changes, and one that waits is cancelled, so that it can't
  bring them back.
- The request is closed by hand, and goes with the profile.

**The copy** is one ZIP file: `records.html` to read, `records.json` for other programs, and the person's files. It
has everything in the table except the log, in the administrator's language. It never has passwords, keys or anything
else to sign in with.

- **What may concern others is left out and listed for the administrator:** notes of earlier managers, reviews that
  aren't open, files not shared with the person, who shared a goal with whom, and holds. Article 15(4) leaves that
  decision to the company, and the page says so.
- Who made a copy of whose records is in the log. The server keeps no copy of the ZIP.

## Holds

A hold stops deletion during a claim. It has a name, a reason, the people it covers and who made it.

- **It covers one or more people, or everybody.** 29 CFR 1602.14 also protects the records of others in similar jobs,
  and the page says so.
- **It always wins:** over the rules, requests, and both settings below.
- **It also counts on the ordinary pages and for the API.** A file can't be deleted: the server answers 409 and says
  to ask an administrator, without the reason. Everything else can be changed as usual, but the database keeps what
  was there before, also of a goal, a comment or a final review that is deleted. Administrators can read and download
  that. It goes when the hold ends. Drafts that somebody is still writing aren't kept.
- It covers the records about its people. To keep what they wrote about somebody else, add that person too.
- Only administrators see holds. It is ended by hand, after a question, and both are in the log.

## Settings of the server

For whoever runs the server, so that nobody switches them on with a click:

| Variable | Default | Otherwise |
|---|---|---|
| `SERENEHR_RETENTION_EARLY` | empty: what the law requires stays until its time is over | `allow`: an administrator can delete it earlier, with a reason that goes into the list of deletions |
| `SERENEHR_RETENTION_ACTION` | `delete` | `redact`: the person is removed, and facts without a name stay |

Another value stops the server at the start with a message. The page shows which of them are on.

**With `redact`,** each kind is handled when it is due, and no other kind before its time:

- The account, photo, contact details, birth date, gender and marital status go.
- Job titles, dates, pay and time off stay, without comments and notes, so that reports still add up.
- Files, reviews, goals, comments and the company's own fields are deleted, because a name can be anywhere in them.
- Last, the name becomes `[Redacted]` and the employee number goes. Such a person counts as having left for good:
  nothing about them is due again, no import finds them, and nobody can change them.
- The page says that in a small company others may still know who it was, so it isn't anonymous.

## Backups

A backup still has everybody who was deleted since. `docs/backup.md` already proposes to delete backups after 30 days.
The guide adds: say that to whoever asks, and after restoring an old backup, delete again what was deleted since. For
that, the page offers the list of what was deleted as a file, to be kept elsewhere.

## The guide

`docs/retention.md`: the rules with their sources, what to do outside the US, requests, holds, both variables,
backups, and the limits above. It isn't legal advice. It ends with: **if you need something to behave in another way
than described here, ask the maintainer by opening an issue** before changing the code or the database.

## Approaches

- **Work it out when asked, in one place (chosen by the maintainer).** `internal/retention` lists every kind, with its
  tables, and how to count, export, delete and redact it. A test fails if a table refers to people or accounts and
  isn't in that list, or in a list of exceptions with the reason. It also looks at numbers inside JSON, texts and
  links, which the database doesn't know as references. One package has to know every kind.
- **A delete-by date on every record.** Quick to read, but one missed update deletes too early.
- **Each part of the app for itself.** Close to the data, but a part is easily forgotten, and no single step deletes a
  person.

Also chosen by the maintainer: an administrator confirms each deletion, one set of rules for each company, and
deleting by request what no law requires.

## Checks

- Every kind, for: somebody who left a day too late, on the day and long ago; who was hired again; who leaves in the
  future; who never had a last day; who still works here. February 29. Each kind alone, with everything else staying.
  A record made after the last day, and a file moved to another category.
- After deleting somebody, no table has their number, name, email or a text of theirs, except what is said above: the
  log, the list of deletions, and what they wrote that belongs to others. The test looks through the whole database.
- A manager, a review writer, a job lead, somebody who decides requests and a stand-in are deleted. Every page,
  report, export and API answer about the others still works.
- A hold is made, a rule changed, or the person hired again while somebody confirms. Two administrators delete the
  same person.
- A hold against each ordinary way to delete, in the pages and the API.
- Both variables with each of their values, and a wrong one.
- The log: an entry a day too young, a change, and emptying it, straight in the database.
- Who isn't an administrator gets 404 or 403 everywhere, also with every other permission, and no message or count.
- The copy: whoever has every kind, nothing, 25 MiB files, names in Hebrew, and a name with a path in it. What is left
  out is listed.
- A second import from BambooHR of people, files and time off, after one kind, voluntary details and everything was
  deleted.
- Browser tests on a desktop and a phone, light and dark, in German and Hebrew. 2,000 people are timed by hand.
- The upgrade check: an existing company has no confirmed rules, and nothing is due.

## Not here

- Deleting by itself ([#84](https://github.com/occupysaas/serenehr/issues/84)), and rules by country or by state
  ([#85](https://github.com/occupysaas/serenehr/issues/85)).
- Old records of people who still work here, such as requests from years ago.
- Accounts of people without a record here, such as a consultant ([#86](https://github.com/occupysaas/serenehr/issues/86)).
- Applicants: H2 and H3 add them to the list of kinds. Limiting the use of data without deleting it (Article 18).
- Legal advice.

## Calls to check

1. Tax and pay are kept for 5 years, not 4, because the 4 years start when the tax is due or paid.
2. Medical files are kept for 30 years. The US rule is about workers exposed to harmful substances, but SereneHR can't
   know who was, and deleting too early is the worse mistake. A company without such work can shorten it.
3. Goals and reviews have a required time of 2 years, as they can explain differences in pay.
4. The log is kept for 7 years. No source asks for that.
5. Only administrators can do all this, and no role can be given it.
6. Somebody who asks for deletion while working here can only have voluntary details deleted.
7. A hold doesn't stop people from working. It keeps what was there before, and only files can't be deleted.
8. `redact` deletes files, reviews and goals instead of keeping them with gaps.
9. Accounts of people who left aren't switched off by A4 before they are due. That stays a task for an administrator.
10. Once somebody has left, required records can't be deleted on the ordinary pages anymore, also not to correct a
    mistake. That needs `SERENEHR_RETENTION_EARLY=allow` and a reason.
11. The list of deletions is kept without a limit. It has numbers and no names.
