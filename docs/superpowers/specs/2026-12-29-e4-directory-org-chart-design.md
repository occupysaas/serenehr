# E4: Directory, org chart and photos

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Everyone who works here can find everyone else, see who reports to whom, and put a face to a name.

## Approaches

- **Give the role Employees access to some fields of everyone.** One rule, but people would then
  also be in lists, reports and exports of records, and the API would open more than a directory.
- **A directory with its own list of fields (chosen).** What everyone sees of everyone is one short
  list that an administrator chooses. It can't hold pay or private details at all.

For the chart:

- **Boxes and lines on a canvas.** Familiar, but hard with a keyboard, a screen reader or a phone.
- **Lists in lists that open and close (chosen).**

## How it fits together

- `internal/directory` reads with `employees.LoadAll`, which doesn't ask the access rule, and
  applies its own: whoever works here sees the chosen fields of whoever works here today.
- By default that is photo, pronouns, job title, department, location, manager, work email and work
  phone. Mobile phone, hire date, division and LinkedIn can be added.
- Without the manager among them there is no chart.
- **A photo is made again in each size** with the JPEG encoder, so its place and camera aren't kept.
  Files with too many pixels are refused before they are unpacked. Photos are in the database.
- People change their own photo. The web app cuts out the middle; the API only takes squares, as
  the description says.
- Seeing a photo follows from access to the field `photoUrl`, or from the directory.

## Checks

- Someone without an employee record, and someone who left, get no directory. It shows no field that
  isn't chosen, and opens nothing else of the record.
- Photos in every size, wrong and hostile files, and a photo of someone who isn't visible.
- In a browser: search, open the chart by keyboard, choose and remove a photo.
