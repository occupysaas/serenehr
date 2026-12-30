# E7: Reports and export

Status: built (2026-12-30). The maintainer approved it with the seven calls at the end.

## Goal

HR answers everyday questions without asking a programmer: how many people work here, who joined and
who left, and "a list of everyone with these fields". The list can be opened in a spreadsheet.

Nobody learns more from a report than from opening the profiles one by one.

## What there is

A page "Reports" for everyone who may see records of other people, with three parts.

**Headcount.** How many people work here on a day, today at first, and at the end of each of the 12
months before it. It can be split by department, division, location, job title or employment status,
as each was on that day. People without a value are their own group, "Not given".

**Joiners and leavers.** Between two dates, at most 5 years apart: who started, by hire date, and
who left, with the day, kind and reason of leaving as far as the reader may see them. Someone who
left and came back is in both lists.

**Lists.** The reader chooses fields and their order, filters, and how it is sorted:

- Fields are those of the catalog that the reader may see for anyone. For fields with history it is the
  value on a day that the reader chooses, today at first.
- Who: those who work here on that day, by the rule of the headcount, or everyone.
- Filters: a value from a list is one of several; a date is between two days; text contains; any field
  is given or not. All of them have to fit.
- The page shows 100 people at a time. "Export" gives all of them.
- A list can be saved under a name. It keeps the choices and never the people or values.
- A saved list is one's own, or shared with everyone who can open "Reports". Everyone who opens it
  gets the people and fields that they may see themselves. Only its owner and administrators change it.

## Who sees what

- Every number and row asks the access rule of A1, for each person and field.
- In a list, a value that the reader may not see is empty and marked "No access". It isn't the
  same as "Not given".
- Filtering or sorting by a field leaves out people for whom the reader may not see it. Otherwise
  "pay over 100,000" would tell what the list hides. The page says how many were left out this way.
- Splits work the same: people whose department the reader may not see aren't counted.
- **The smallest group:** none is needed, because each number counts only people whose value the reader
  could open one by one. The page says "Of the people whom you can see". A least size, such as 5, is
  needed only once a report shows totals about people whom the reader can't open. No report here does.

## Export

- CSV in UTF-8, with semicolons where the language expects them, with the names of the fields in the reader's language. Dates are written `2026-12-31` and
  money as a number with its currency in a column of its own, so spreadsheets can sort them.
- A cell that a spreadsheet would run as a formula gets an apostrophe before it. Anyone can type
  their own preferred name, and HR opens the file.
- An export goes into the log with the names of its fields, how many people it had and whose sensitive
  fields were in it. A list on the page is logged as views are today.
- At most 10,000 people in one file, which is far more than the companies this is for.

## BambooHR's API

This item adds no compatible operations. The official description has reports and datasets
(`request-custom-report`, `get-company-report`, `get-data-from-dataset-v2` and others). They need
custom fields (E3) to be of use, so C3 takes them. The code that chooses, filters and checks
access is written so that C3 can use it.

## Left out

- Scheduled reports, as the brief says.
- Averages and sums, such as of pay. Those need the smallest group above.
- Charts, Excel files and PDF.
- Time off. T1 and T5 show balances and absences.

## Checks

- The same report for an administrator, HR, a manager and someone without any reports: numbers, rows,
  marks for "No access" and the export.
- A filter, a sort or a split by a field that the reader sees for some people only tells nothing about the others.
- A shared list opened by someone with less access than its owner.
- Headcount on a day before someone changed department, on the day someone left, for a future
  start, and for someone who came back.
- Formulas in names, commas, quotes, line breaks and Hebrew in the export.
- The log has the export, with fields and people and without values.
- In a browser: making, saving, sharing and exporting a list on desktop and phone, in light and dark, and in Hebrew.

## Calls made here

For the maintainer to approve:

1. No smallest group, because every number counts only what the reader could open anyway.
2. Filtering, sorting and splitting leave out people whose value is hidden, and say how many.
3. "Reports" is for whoever sees other people's records. There is no permission of its own.
4. Saved lists are private or shared with everyone who can open "Reports", and never with single people.
5. CSV only.
6. No averages of pay.
7. BambooHR's report operations come with C3, after custom fields.
