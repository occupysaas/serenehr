# A1: Roles and access by field

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Say who may see and change which fields of which employees, with one rule for everything that shows
data.

## Approaches

- **Fixed roles in code.** Simple, but every company differs in who sees phone numbers or pay.
- **A list of rules with conditions.** Can say anything, and nobody can tell what it adds up to.
- **Roles that give a level for a field and a reach (chosen).** The levels are see and change. The
  reach is oneself, direct reports, everyone below, the department or everyone. Several roles add
  up; nothing takes access away.

## How it fits together

- `internal/access` loads what someone may do at each request, and answers `Field`, `Sees` and
  `May`. Everything that reads or writes about employees asks it.
- **Employees** and **Managers** are given by themselves: to everyone with an employee record, and
  to everyone who has someone reporting to them today. **HR** and further roles have members.
- **Managers see how to reach those below them and what they do. Not pay, birth date, home address
  or other private details.** People see their own record, without comments on pay and status.
- A table with dated rows has no access of its own: a row shows the fields that someone may see.
- What is made of other fields, such as the display name, follows from access to those.
- `*` is every field, also those that come later.
- Adding employees and changing lists are permissions, not fields. Adding someone doesn't let a
  person set fields that they can't change for everyone.
- **Whoever doesn't work here anymore only sees their own record,** whatever roles they have.
- Only administrators change roles and say which account belongs to whom. Anyone else who could
  would be able to give themselves anything.

## Checks

One test goes through every way to read employees as a manager, a manager's manager, HR, someone in
the department and someone who left, and tries to find out pay by filtering. A path that is added
later belongs in that test.
