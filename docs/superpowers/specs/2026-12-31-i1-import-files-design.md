# I1: Import people from files

Status: approved by the maintainer on 2026-12-31.

## Goal

A company puts all its people into SereneHR from one file, sees beforehand exactly what will happen,
and can do it again after correcting the file without anyone being there twice.

## What there is

A page **Import people**, opened from "People", with four steps.

1. **File.** A CSV file with one line for each person and names of columns in the first line. At most
   10 MB and 5,000 people.
2. **Columns.** Each column of the file is matched with a field. What we recognize is filled in; the
   rest can be chosen or left out. Three values from the file are shown beside each column.
3. **Values.** Only if something is unclear: choices that we don't have, and how dates and amounts are
   written.
4. **Preview.** How many people are added, changed, the same as before, and left out. Below it, each
   person with what changes, from what to what, and each problem with its line in the file. "Import"
   does it, and the same page then says what was done.

The people who were left out can be saved as a file with the reason in a last column, to correct and
import again. The browser makes that file, and the server doesn't keep it.

## The preview is the import

Preview and import run the same code in one database transaction. The preview takes everything back at
the end. So it can't promise something that the import then does differently.

The import compares its result with the preview that the person saw. If someone changed a record in
between, nothing is written, and the new preview is shown.

**Everything or nothing for each person.** Someone with a wrong value is left out as a whole, and the
others are imported. Running again brings in the rest.

The file is sent with each step and never stored. We keep who imported and when, the four numbers, and
which column went to which field, so that the next file is matched in the same way. Neither the file's
name nor any value from it is kept there.

## Who is who

This is what keeps a second run from making duplicates.

- A person is found by **employee number**, or by **work email** if the line has no number or nobody has
  that number yet.
- A line needs at least one of the two. Without them a second run couldn't find the person again, so the
  line is left out.
- If the number belongs to one person and the email to another, the line is left out.
- Someone found by email who has another number here is left out too.
- Two lines for the same person are both left out.
- Someone new with the same name as a person who is already here is held back, because that is often
  somebody who was typed in before. The preview lists them, and one box adds them.

## Managers

This is the decision that the brief asks for.

**First all people, then all managers.** So it doesn't matter where in the file a manager is.

- The column can have an employee number, a work email or a name. They are tried in that order. A name
  can be "Jonas Weber" or "Weber, Jonas".
- A name counts only if exactly one person has it, among those in the file and those already here.
- If the manager can't be found, or was left out, the person is imported without that change, and the
  preview says so. Running again fills it in.
- Managers are set from the top of the company down. Otherwise two people who swap places would look
  like a circle halfway through. A real circle is reported, and none of its links is set.

## What a value does

- **An empty cell changes nothing.** It never deletes what is there.
- **Job, pay and status have a day.** It comes from the file's column for it. Without one, it is the hire
  date for someone new, as when adding a person by hand, and for others a day that is chosen on the
  page, today at first. The same values again add nothing.
- **Choices that a company makes itself**, such as departments: a new one is added, replaced by one that
  we have, or left out. Adding needs the permission to manage lists. Nothing is added without asking,
  because a typing error would become a department.
- **A new employment status** also needs an answer to "Do these people still work here?". Otherwise
  someone who left would come back to life in the directory.
- **Fixed choices**, such as how pay is counted, can only be replaced by one of ours or left out.
- **People who left** need the day they left: a termination date, or an ended status with its day. A line
  that only says "Inactive" is left out, because we don't know since when.
- **Dates and amounts:** we look at the whole column. `31/12/2026` can be read in one way only. If every
  date could be read in two ways, the page asks. The same goes for `52.000`.
- **Custom fields** must exist before. The page links to where they are made.
- A file from our own reports can be imported: its translated names of columns and choices are known,
  the mark that keeps a spreadsheet from running a cell is taken off, and "No access" changes nothing.

## Who may import

- It takes the permission to add employees.
- Only fields that the person may change **for everyone** can be matched. So nobody writes or learns more
  with a file than by hand, and an employee number can't be used to test who exists.
- Old values of sensitive fields in the preview are noted in the log as opened, also if nothing is
  imported afterwards.
- Every change is in the log under the name of the person who imported, like one made by hand.

**Nobody is told.** Importing makes no accounts, sends no email and starts no approval.

## Reading the file

- UTF-8, UTF-16, or Windows' older encoding for Western languages, which some spreadsheets still write.
- Commas, semicolons or tabs, whichever fits the first lines.
- Text from the file is only ever shown as text.
- A file that can't be read says which line is wrong.

Names of columns are recognized from our fields in all five languages, and from the names in BambooHR's
MIT-licensed description. We have no real export to look at, and none may enter an AI session. How well
BambooHR's own files are recognized is found out in I4, by the maintainer. Until then, every column can
be matched by hand.

## Approaches

- **One transaction, sent again for each step (chosen).** Nothing personal is left on the server, and
  the preview is true. While it runs, changes to the same people wait, for some seconds with a large
  file. One import runs at a time.
- **Keep the uploaded file and work through it in the background.** Suits very large files, but keeps a
  copy of everyone's data that has to be protected and deleted, and can stop halfway.
- **The browser calls the API for each person.** Little to build, but no true preview, managers would
  need a second round, and closing the page stops it halfway.

## Checks

- A second run of the same file changes nothing, also with other upper and lower case.
- The preview leaves nothing behind: people, choices, the log of changes.
- The manager last in the file, unknown, left out, with a name that two people have, swapped, and in a
  circle.
- Someone without the permission, and someone who may change names but not pay.
- Something changes between preview and import.
- Files with other encodings and separators, line breaks in cells, too few cells, no lines, two columns
  with the same name, too large.
- Values with scripts and formulas, Hebrew and very long words.
- A file exported from our reports in each language comes back without a change.
- Browser tests on a desktop and a phone, in three languages, light and dark.
- 5,000 made-up people, run by hand, to see how long others wait. No test measures time.

## Not here

- Past jobs, pay and statuses with several lines for each person, and custom tables. I2 reads them.
- Excel files. They can be saved as CSV.
- Making custom fields, accounts or time off policies from a file. Time off is I3.
- Undoing an import. A second file corrects it, and history keeps what was there before.

## Calls to check

1. A line needs an employee number or a work email. Names alone never match people.
2. A person with a wrong value is left out as a whole, and the others are imported.
3. An empty cell never deletes anything.
4. New departments and other choices are added only after asking.
5. The file isn't stored. Only the numbers and the matched columns are.
6. Only CSV, and only one line for each person. Past history comes with I2.
