# A3: Log of changes and sensitive views

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Find out who changed what, and who opened someone's pay or private fields. Nobody can change the
log, administrators included.

## Approaches to changes

- **Each operation writes its entry.** Simple, until one forgets it.
- **One entry for each request.** Forgets nothing, but doesn't know what changed, and can be lost
  between the change and the entry.
- **The database writes it (chosen).** A trigger on each table writes the entry in the same
  transaction, so there is no change without one. It also sees what is changed on the command line.
  A test fails for a table that is neither in the log nor on a short list with the reason.

The server tells the database whose request a connection works for (`store.As`).

## Which fields are sensitive

- **Pay:** the whole table, with comments.
- **Private:** birth date, gender, marital status and home address.
- **Medical:** nothing is kept yet, but notes on time off can say why someone is away. Opening the
  entries of a balance counts.

A field in the catalog says so with `Sensitive`. Later items mark theirs there.

## How it fits together

- An entry says when, who, what kind of thing, about whom, and the names of the fields. **It has no
  values,** because it can't be corrected or erased, and people have a right to both.
- Opening is noted before the answer is sent. If that fails there is no answer. One's own fields,
  empty fields and refused requests aren't noted. Finding someone by a sensitive value counts.
- The database refuses to change, delete or empty the table.
- Reading it needs the permission `log.view`, which only administrators have at first: it is also
  about HR. Names of people whom the reader may not see are left out.

## Checks

- Each way to pay and private fields, which gives one entry, and what must give none.
- Two people at the same time on the same connections, and the server by itself after someone.
- Every table, and that the log can't be changed.
