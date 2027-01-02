# Keeping and deleting records

SereneHR helps your company to keep what the law asks for, delete the rest, and answer people who ask for their data.
It can't make a company compliant, and this page isn't legal advice. Everything here is under **Records**, which
only administrators see.

**Nothing is ever deleted by itself.** An administrator confirms each deletion.

## Confirm the rules first

Until an administrator has confirmed the rules, nothing can be deleted there. There is one set for the company. Each
kind of record has two periods, counted from the day somebody left, or from the day a record was made if that is later:

- **Required:** how long the law asks you to keep it. 0 means that no law does.
- **Kept:** after this it is due to be deleted. It can't be shorter than what is required.

Start from one of these, and change what you need:

- **US rules:** the table below. They are federal rules. Your state can ask for more.
- **Other rules:** every period is empty. The GDPR has no periods of its own: it says to keep data only as long as it
  is needed (Article 5(1)(e)). The law of your country says what is required, such as for pay and taxes. Ask whoever
  does your taxes.

| Kind | Required | Kept | Source |
|---|---|---|---|
| Personal details, job history, requests for changes | 3 years | 3 years | [29 CFR 516.5](https://www.ecfr.gov/current/title-29/section-516.5), [29 CFR 1627.3(a)](https://www.ecfr.gov/current/title-29/section-1627.3) |
| Pay history, tax forms | 5 years | 5 years | [26 CFR 31.6001-1(e)](https://www.ecfr.gov/current/title-26/section-31.6001-1): 4 years after the tax is due or paid, which can be a year later |
| Time off | 3 years | 3 years | [29 CFR 825.500(b)](https://www.ecfr.gov/current/title-29/section-825.500) |
| Goals, reviews, performance files | 2 years | 2 years | [29 CFR 1602.14](https://www.ecfr.gov/current/title-29/section-1602.14), [29 CFR 1620.32(c)](https://www.ecfr.gov/current/title-29/section-1620.32) |
| Onboarding files | 3 years | 3 years | [29 CFR 516.5(b)](https://www.ecfr.gov/current/title-29/section-516.5) |
| Work authorization (I-9) | 3 years | 3 years | [8 CFR 274a.2(b)(2)(i)](https://www.ecfr.gov/current/title-8/section-274a.2): 3 years after hiring or 1 after leaving, whichever is later |
| Signed policies, general files, your own fields and tables | 1 year | 3 years | [29 CFR 1602.14](https://www.ecfr.gov/current/title-29/section-1602.14) |
| Medical files | 30 years | 30 years | [29 CFR 1910.1020(d)(1)(i)](https://www.ecfr.gov/current/title-29/section-1910.1020). It is about work with harmful substances. Without such work you can shorten it. |
| Photo, pronouns, marital status, private phone and email, LinkedIn | 0 | 3 months | None |
| Account and sign-ins | 0 | 3 months | None |
| The log, from the day of each entry | 0 | 7 years | None: our choice |

- **The name, employee number and status history go last,** when nothing else is left.
- A kind is due as a whole, when the latest record in it is.
- A file that is moved to another category keeps the longer periods, until an administrator confirms the shorter ones.
- A record that you enter today counts from today, also if it is about somebody who left long ago. What comes from an
  import counts from its own date.
- Whoever is hired again isn't due, from the day on which you plan it. If they leave again, the periods start again.

## Delete what is due

**Records** lists who has something due. On the first of a month administrators get a message if there is something.
Look at a person, or choose several, and type the name or the number of people to confirm. If anything changed since
you opened the page, nothing is deleted and you see how it is now.

- **What others have stays.** A review that the person wrote about somebody belongs to that person. Where a name
  stood, it says `[Redacted]`.
- **If they decide requests by name,** or something waits for them, choose who does that from now on.
- **On the ordinary pages** you can delete as usual while somebody works here. Once they left, what the law still
  requires can only be deleted under Records.
- **The list of deletions** has numbers and no names. Whoever may import people can tell from the preview that somebody
  was deleted. An import from BambooHR leaves out whoever is on it, until you
  choose **Allow again**, for example after they were hired again.

**Look at these yourself.** SereneHR can't find them:

- Texts that others wrote, and the contents of files, can still mention the name.
- If somebody had another name earlier, what others wrote or entered under it stays.
- Lists that others saved can look for the name or the email address. In the person's own lists it is replaced.
- The name of an API key is in the log. Don't put a person's name into it.
- The email address on the careers page can be a person's.
- A file with people to import can bring somebody back. Take them out of the file first.
- The headcount of earlier days is lower once somebody was deleted completely.
- Copies that you exported or sent are outside SereneHR.

## When somebody asks

**Note a request** when somebody asks for a copy of their data or for deletion, also if they still work here. You have
one month to answer (Article 12(3) GDPR). You get a message 7 days before and on the day. You can move the day once,
by up to two months, if you tell the person why within the first month.

- **A copy** is one ZIP file with a page to read, the same for other programs, and their files. The page lists what
  isn't in it because it may concern others. Your company decides whether to add that (Article 15(4)). Send the file
  so that only that person can open it.
- **Deletion:** everything that no law requires can go at once. Say in your answer what stays, why, and until when.
  While somebody works here, only the photo and the other voluntary details can go.
- **Close the request** when you have answered. SereneHR doesn't send the answer.

## During a claim

A **hold** stops deletion for some people or everybody, whatever the rules or a request say. Start one as soon as you
expect a claim. In the US, [29 CFR 1602.14](https://www.ecfr.gov/current/title-29/section-1602.14) also protects the
records of others in similar jobs.

- Everybody can go on working. SereneHR keeps what was there before a change, and administrators can read it.
  Files can't be deleted. Drafts that somebody is still writing aren't kept.
- To keep what somebody wrote about others, add those people too.
- **When you end it, the earlier versions are deleted at once,** except those of people whom another hold covers.
  Download them first if you need them.

## Two settings of the server

Whoever runs the server sets them in `.env`, and then runs `docker compose up -d`:

| Variable | Default | Otherwise |
|---|---|---|
| `SERENEHR_RETENTION_EARLY` | Empty: what the law requires stays until its time is over | `allow`: an administrator can delete it earlier, with a reason |
| `SERENEHR_RETENTION_ACTION` | `delete` | `redact`: the name becomes `[Redacted]`. Jobs, dates, pay and time off stay, without comments. Files, reviews, goals and your own fields are deleted. |

With `redact`, reports still add up. But in a small company others may know who it was, so it **isn't anonymous**, and
the GDPR can still apply to what stays.

## Backups

A backup still has everybody whom you deleted since. Delete backups after 30 days, as the
[guide](backup.md#each-night) shows, and say so to whoever asks. Keep the list of deletions as a file somewhere else.
After restoring an old backup, delete again what the list has since then.

## If you need something else

If you need something to behave in another way than described here, **ask the maintainer by
[opening an issue](https://github.com/occupysaas/serenehr/issues)** before changing the code or the database. Don't
write about real people there. Already asked for:
[deleting by itself](https://github.com/occupysaas/serenehr/issues/84),
[rules by country or state](https://github.com/occupysaas/serenehr/issues/85), and
[accounts without an employee record](https://github.com/occupysaas/serenehr/issues/86).
