# H1: Job openings and careers page

Status: approved by the maintainer on 2026-12-31.

## Goal

A company writes down whom it is looking for, and anyone can read it on a public page that works on
every device, also without scripts. Openings that nobody looks after disappear by themselves, so that
people don't apply for jobs that no longer exist.

## What there is

**An opening** has a title, a department, a place, on-site, remote or hybrid, the kind of employment,
experience, pay, a description, an internal code that isn't public, and a hiring team.

**Its status** is one of BambooHR's: draft, open, on hold, filled or canceled. Only open ones are
public. Deleting one hides it, and it can be brought back. It isn't erased, because employers in the US
must keep hiring records for a time (29 CFR 1602.14); A4 decides about erasing.

**The hiring team** is a hiring lead and any number of colleagues.

**The careers page** is `/careers`, with one page for each opening. It is off until someone turns it on
and enters the company's name, which SereneHR doesn't know yet. An address for applications can be
given too. It is on each opening until people can apply here (H2).

## When an opening is old

This is a decision that the brief asks for.

- An opening is **active** on the day it is opened or changed, or when someone on its team presses
  **Still hiring**. Later, working on an applicant counts too (H3). An application coming in doesn't,
  because it says nothing about the employer.
- **After 60 days** without that, it goes on hold and leaves the public page. "Still hiring" or
  opening it again brings it back.
- **For the last 14 days** before, the openings page says so to the team. Email follows with N1.
- **The public page says** when each opening was last active.

The date alone decides this, whenever an opening is read. So nothing has to run each night, and an old
opening can't stay public because something didn't run.

## Who may do what

| | |
|---|---|
| New permission `jobs.manage`: administrators, and at first whoever may manage lists, such as HR | Everything: create, publish, delete, choose the team, and the careers page's settings |
| Hiring lead | See the opening, change its text, say "Still hiring", put it on hold, mark it filled |
| The rest of the team | See the opening, and say "Still hiring" |
| Everyone else | Only what is public |

- The lead doesn't publish, because pay and wording are often checked first.
- Someone who left or hasn't started has no access through a team. If the lead leaves, the openings page
  shows managers that a lead is missing.

## The public page

- The server writes it as plain HTML with a small stylesheet, light and dark. It needs no script and no
  cookie, and loads nothing from elsewhere.
- Its own words are in the visitor's language, among our five. The opening stays as it was written.
- A draft, an opening on hold and one that never existed get the same answer, 404 with "This job isn't
  open". So trying numbers tells nobody about plans.
- It never shows the internal code, the names of the team, or that the company has other openings
  that aren't public.
- The description is plain text with paragraphs and lists. HTML that a program sends is turned into
  that, so nothing in it can run or change the page.

**Pay** is a text, as in BambooHR's API. Several US states require it in job adverts, so publishing
without it asks once whether that is intended. It doesn't forbid it.

## The API

Four of BambooHR's operations: `get-job-summaries`, `create-job-opening`, `get-hiring-leads` and
`list-company-locations`. The eleven questions for applicants that `create-job-opening` takes are kept
for H2. Numbers of applicants are 0 until then.

- `jobs.manage` is what the description calls access to the settings of applicant tracking.
- Our locations are names without addresses, so the parts of the address are null.
- An opening that went on hold because it was old is on hold here too.

The other hiring operations are about applicants and belong to H2 and H3. Changing an opening has no
operation at BambooHR, so our page uses our own.

## In the browser

- **Hiring**, a page in the menu for whoever manages openings or is on a team: the openings with status,
  lead, place and last activity, and a filter by status.
- Adding and changing one is a dialog with a preview of the public page.
- A dialog for the careers page: on or off, company name, address for applications.

## The log

Adding, changing, publishing and deleting are logged with the names of the parts and the opening's
title. Going on hold by date isn't, because nobody did it. Reading isn't, because it is about no person.

## TurboJobApply

The brief says to start from its data model, and asks who wrote it and its licence.

- **Who:** its main repository has 416 commits, all by Thomas Meadows.
- **Licence:** none, and it is private. CLEAN_ROOM.md allows OccupySaaS projects under Apache-2.0, so
  it isn't an allowed source as it stands. Its code hasn't been opened for this spec.

**Proposed: leave it out.** What an opening needs is in BambooHR's MIT description, which we have to
follow anyway. A second model would have to be translated into it, and private code would need a check
before it becomes public.

## Approaches

- **The server writes the public page; managing is in the app (chosen).** The only way that works
  without scripts. The brief names `web/src/careers`; instead the page is in `internal/jobs`, and
  managing in `web/src/hiring`.
- **Everything in the web app.** One way of building, but a blank page without scripts, and visitors
  would download the whole app.
- **Written files, made anew after each change.** Quick to serve, but old openings would stay until
  something rewrites them.

## Checks

- Each operation, with someone who isn't allowed: an employee, a team member of another opening, a lead
  who tries to publish, someone who left.
- Draft, on hold, filled, deleted, old and unknown openings can't be told apart from outside.
- The days around the limit: public on day 60, gone on day 61, back after "Still hiring".
- Descriptions with scripts, broken HTML, Hebrew and very long words.
- BambooHR's own Python and PHP libraries create an opening and find it in the list.
- Browser tests on a desktop and a phone, in three languages, light and dark, and the public page with
  scripts turned off.
- The upgrade check gets an opening.

## Not here

- Applying, applicants and their statuses (H2, H3).
- Paid adverts, and sending openings to job sites.
- Addresses for locations, and data for search engines, which needs them.
- Several careers pages, or one's own design.

## Calls to check

1. An opening goes on hold after 60 days without activity, with a warning for the last 14.
2. The public page shows when each opening was last active.
3. TurboJobApply is left out.
4. The careers page is off until someone turns it on, and shows an email address until H2.
5. A hiring lead can change an opening but not publish it.
6. Missing pay gets a question, not a refusal.
