# R2: Review cycles and forms

Status: approved by the maintainer on 2027-01-01. Codex read a draft as the builder, and its questions are settled below.

## Goal

A company with 20 to 200 people reviews everyone once or twice a year. Today somebody keeps a list of who
writes about whom, and repairs it each time a person joins, leaves or changes managers. SereneHR should
keep that list, and ask only when a person has to decide.

R2 is the round itself: who, what is asked, by when, and who writes. Writing is R3, feedback from
colleagues R4, sharing and signing R5. BambooHR's public API has no review rounds, so this design is ours.

**It would be a failure if** a review sat with the wrong person without anybody being told, if half a
review that someone wrote got lost, or if a role that runs rounds could read answers through it.

## A round

It has a name, such as "2026 year-end", and:

- **The period** that is looked at, such as Jan 1 to Dec 31.
- **Two due dates:** for self-reviews and notes, and for the managers' reviews. The second isn't earlier
  than the first.
- **People, questions and a rating scale,** see below.

| State | What can be done |
|---|---|
| Draft | Everything can be changed. Only those who run rounds see it. It can be deleted. |
| Running | The name and due dates can be changed, and people added or taken out. Questions, scale and period can't. While nobody has ever begun to write in it, it can go back to a draft. |
| Ended | Nothing is written anymore, and who writes what is kept as it was. It can be opened again, and then today's managers and people count. |

Nothing ends by itself. After the last due date the page suggests it. Several rounds can run at once, and the
preview names those who are in another one.

A new round starts as a copy of the last one's questions and scale. The first one has a few suggested
questions in the language of whoever makes it.

## People

- **Chosen by** everyone, or by departments, divisions or locations, and if wanted only those hired by a day.
  Two departments mean either of them. A department and a location mean both. Single people can be taken
  out or added, whatever the rule says.
- In a draft this is a rule, so somebody hired tomorrow is in it. Starting turns it into a list of people.
  The rule is kept to notice who joins later.
- Only people who work here are in it. At most 2,000.

## The form

- 1 to 30 questions in an order. Each has a text, an optional explanation, and whether it must be answered.
- Each is for **the person, the manager or both,** and is answered with **text or the scale.**
- **The scale** has 3 to 5 levels, from lowest to highest, each with a name and an optional explanation.
- **One overall rating** by the manager, on that scale. It can be turned off.
- Without a question for the person there are no self-reviews. Without a question or rating for the manager
  there are no managers' reviews. A round with neither can't start.
- These are the company's own words and aren't translated. They are plain text.
- The preview shows both forms just as the person and the manager will see them.

## Who writes

For each person in a round there is:

1. **A self-review,** by the person.
2. **A manager's review,** by today's manager.
3. **Notes** by earlier managers: everyone who managed the person for at least 90 days of the period in sum,
   or on its last day, and isn't the one who writes the review. A note is one text. It is asked for, and
   nobody has to wait for it.

Days are counted from the job history. While the period hasn't ended, today is its last day.

Somebody who runs the round can choose another writer for one person, or only a self-review. They can choose
themselves, and the log and the person see that. Nobody chooses the writer of their own review, except
administrators, and nobody ever writes the manager's review about themselves.

**A writer has to work here and have an account.** Without one there is nobody to ask. A note is then left
out, and the preview says so. For a self-review or a manager's review somebody has to decide.

## When something changes

**Until someone has begun to write a manager's review, its writer is always today's manager,** unless
somebody chose another. It is worked out whenever it is asked for, as all access is here, so there is no
nightly run that could be late. A change with a later date counts from that day.

**A chosen writer stays,** whoever becomes the manager, until they can't write anymore or somebody goes back to
"today's manager".

**From the first saved word on, a review stays with the one who wrote it.** R3 notes that moment. R2 has the
place for it and the rules that follow, and its tests set it. A review that is done is never moved, and
nobody is asked about it.

**Notes** follow the same rule: who is asked is worked out until they begin, and a begun note stays. Who
becomes the writer of the review isn't asked for a note, but one that they began stays theirs.

A list "Needs a decision" has these, and a round can't start while one of the first three is in it:

| What | Choices |
|---|---|
| Nobody can write the manager's review: no manager, no account, or the manager left | Choose a writer, only a self-review, take the person out |
| The person has no account for a self-review | Only the manager's review, take the person out |
| Nothing is left to write for somebody | Choose a writer, take the person out |
| There is a new manager, and the old one has begun | Keep the writer, give it to the new manager |
| A writer who was chosen or has begun can't go on: they left, or have no account anymore | Give it to today's manager, choose a writer, only a self-review |
| Somebody was hired or moved into what the round was chosen by, since the start. The day of hiring doesn't matter here. | Add, leave out |
| Somebody in the round left and was hired again | Go on, take out |

- **Giving a begun review to someone else** keeps what was written, and only its writer sees it. They are
  asked for a note instead, if they can still write one. The dialog says so.
- **Who was decided about isn't asked about again,** until something changes again, such as a third manager.
- **Who leaves:** from the day on which their employment status says so, their review has stopped. What was
  written is kept, and nobody is asked for anything. If the leaving is corrected, it goes on by itself.
- **Who is taken out:** the same, and adding them again goes on where it was.
- **Who is deleted** is gone from the round with everything about them, as everywhere.
- **Who moves to another department** stays in the round.

## Who may do what

| Who | What |
|---|---|
| Administrators | Run rounds |
| Roles with the new permission `reviews.manage` | Run rounds, if a role also lets them see these of everyone: job title, department, division, location, manager, hire date and employment status. Otherwise the page says what is missing. |
| Both | Names of everyone, as in the directory. |
| The person | The round's name, dates, and the questions for self-reviews. Who writes about them. |
| Who writes a review or note | The person's name and job title, the dates and the questions for it. Nothing else of the person that they couldn't see anyway. |

- Running rounds never shows answers, only whether someone hasn't begun, has begun or is done. Who may read
  what is decided in R3 and R5, by review and not by this permission.
- An earlier manager gets access to their note, and not to the person again.
- After the upgrade, roles that may edit everything of everyone have the permission.

## In the browser

**Reviews** is a new page in the menu. Everyone in a running round, everyone who has something to write,
and everyone who runs rounds has it.

- **To write:** whose review or note, by when, and the questions. The button for writing comes with R3.
- **About me:** the rounds that I am in, with the dates and who writes.
- **Rounds,** for those who run them: name, state, dates, how many are done, and how many need a decision.

A new round is a small dialog with name, period and dates. A round opens in the large dialog, with tabs for
people, questions, dates and the preview. The list of people has a pager of 100, a search and a filter for
decisions.

**Nobody gets a message yet.** R2 on its own can't take answers, so messages about a start and due dates
come with R3. N1 has deadlines but nothing for the start of a round, so R3 adds that. Until then starting
works, and the dialog says that nobody can write yet. R2 and R3 come in the same release.

## The log

Who made, changed, started, ended, opened or deleted which round, with its name. Who added or took out whom,
and who chose which writer. Never the text of questions.

## Approaches

**While a round runs**

- **It follows today's manager until someone begins (chosen by the maintainer).** Nothing gets lost, and few
  changes need a person.
- **Nothing moves by itself.** Predictable, but reviews sit with the wrong person until somebody looks.
- **It always follows.** A half-written review could be gone overnight.

**When the manager changed during the year**

- **The current one writes, and the earlier one is asked for a note (chosen by the maintainer).**
- **The current one alone.** Months of work are judged by someone who wasn't there.
- **Whoever managed the longest.** They may have left, and the current manager works with a review that isn't
  theirs.

## Checks

- The writer, with a manager who changed before, on and after the last day of the period, twice, with a later
  date, and back again. The same after writing has begun.
- Notes at 89 and 90 days, in two parts, and by someone who left or has no account.
- No manager, a manager without an account, two people who report to each other.
- Somebody hired, leaving, back again, deleted, or taken out while a round runs, before and after writing began.
- A writer who leaves halfway, and a round that is ended, changed around and opened again.
- A form only for the person, only for the manager, and for neither.
- A round that two people start or change at once.
- Someone with the permission but without access to jobs, a manager of another team, the person, an earlier
  manager, someone who left. None sees another's review in a list or as a count.
- No answer and no text of a question in the log.
- Browser tests on a desktop and a phone, light and dark, in German and Hebrew, with long names.
- 2,000 people, timed by hand.

## Not here

- Writing, drafts, messages and reminders (R3). Colleagues (R4). Sharing and signing (R5). Comparing (R6).
- Different forms for different people in one round. Make two rounds.
- Rounds that repeat by themselves, weights, and ratings that are worked out.

## Calls to check

1. The permission `reviews.manage` doesn't open answers, and needs access to everyone's job data.
2. 90 days, or the last day of the period, make somebody an earlier manager who is asked.
3. A round can go back to a draft until someone begins.
4. An ended round can be opened again.
5. Notes are due with the self-reviews, so that the manager has both.
6. The name of who writes about someone is shown to that person.
7. No messages before R3.
8. A writer whom somebody chose stays when the manager changes.
9. Who runs a round can name themselves as the writer. It is in the log, and the person sees it.
10. A review that is done stays as it is when the manager changes.
11. Somebody who was hired again goes on only if somebody says so.
