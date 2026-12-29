# E1: Employees and their fields

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Add, read, change and deactivate employees, in the web app and with BambooHR's operations. A
read returns only the fields that were asked for and that the reader may see.

## Approaches

- **One record for an employee and their login.** Simple, but people who left, or haven't
  started, need a record without a login, and an administrator may not be an employee.
- **Two records with an optional link (chosen).** An administrator says which account belongs to
  an employee.

For the fields:

- **Rows of names and values.** Any field without a migration, but no types or unique values.
- **A column for each standard field, and one catalog in Go (chosen).** The catalog has each
  field's id, names, type and group. E3 adds custom fields beside it.

## How it fits together

- `internal/fields` is the catalog, and checks values.
- `internal/access` says what someone may do with a field of an employee: nothing, view or edit.
  For now administrators may do everything, and others may see their own record. A1 fills it in
  without changing who asks.
- `internal/employees` reads through one function, `Load`, which leaves out what the reader may
  not see. The list filters, sorts and cuts in Go after that, so there is one rule. It's made for
  some thousands of people.
- `web/src/people` has the list, and the profile in a large dialog with its own address.

The operations are create, get, update, list and the list of fields. The
[decisions](../../compat/decisions.md) 8 to 12 say what we chose where the description is open.

## Not in it

Job, pay and employment status come with E2, custom fields with E3 and photos with E5. The
[known gaps](../../known-gaps.md) have the rest.

## Checks

- Someone who isn't an administrator is refused on every read and write, and can't find out about
  others by filtering, sorting or guessing ids.
- Paging forward and back, also when someone on the page is gone.
- In a browser: add someone, change the profile, reload, in English, German and Hebrew.
