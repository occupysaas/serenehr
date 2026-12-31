# E6: People update their own details

Status: built (2026-12-30), after the maintainer approved it with the six calls at the end.

## Goal

People keep their own record right without writing to HR. Some fields they change at once. For
others they ask, and someone approves.

Pay, job and employment status stay out of it, as the brief says.

## How a field becomes one that people ask for

- **A fixed list in the program.** Little to build. A company that wants to approve home addresses,
  or not, can't say so.
- **A list of its own in the settings.** Two places would then say what people may do with their
  record: this list and the roles. They could disagree.
- **A third level in roles (recommended).** Roles already say for each field whether someone may see
  or edit it. "Ask to change" goes between the two, only for one's own record. One place decides, and
  the page for roles already exists.

Someone with several roles gets the highest level, as today. So HR staff who may edit everyone still
edit their own record at once. That is the known gap from A1, and stays one.

## Which fields at first

For the role "Employees", which everyone has. Administrators can change it.

| At once | With approval | Only to see, as today |
|---|---|---|
| Preferred name, pronouns, gender | First, middle and last name | Employee number, status, hire dates |
| Mobile and home phone, home email | Address, with city, state, ZIP code and country | Work email, phone and extension |
| LinkedIn address | Birth date, marital status | Job, pay |

- Names, addresses, birth dates and marital status end up in payroll, tax or insurance papers. The
  country also decides which holidays someone has.
- What is "at once" only says how to reach or address someone.
- Fields that belong to a table with history, such as job and pay, can't get the new level.

An update changes only what a company left as it was: a field that "Employees" could see gets its new
level, and one that was taken away stays away.

## Asking

- On their profile, people press "Edit" as others do today. Fields that need approval say so. One
  "Save" changes the first kind at once and asks for the others, and then says which is which.
- A note is optional. They can take a request back until someone has decided.
- What waits is shown in the profile beside the value that counts: "Asked for: 12 Harbour Street".
- **One request at a time.** Whoever asks for more while it waits gets one new request with both,
  because the profile has a form for each group and a wedding changes three of them. Two requests
  side by side could be answered in the wrong order.
- What was typed is checked at once, as in any other change. Nobody waits for an approval to
  learn that a date was wrong.

## Deciding

- It uses the approvals of A2, with a rule of its own that administrators can change.
- **At first the role "HR" approves, not the manager.** Managers don't see home addresses or birth
  dates today, and asking for a change shouldn't show them. Without anyone in "HR" it is the
  administrators, as the approvals already do. The page for rules warns if a manager is chosen.
- "Approvals" lists it with what waits for time off. It has the old and the new value of the fields
  asked for, and nothing else about the person.
- If a value was changed by someone else in the meantime, the approver sees both the value now and the
  one asked for. Approving sets the one asked for.
- One answer is for the whole request. Refusing needs a note, as for time off.
- If the person has left, approving still works, because papers may still be sent to them.

## BambooHR's API

- `update-employee` changes fields that the caller may edit. A field that they may only ask for
  answers 403, as today, and nothing is saved. A program that hears 200 must be able to rely on it.
- The compatible API gets no operation for these requests in this item. Ours are under
  `/api/serenehr/1`.

## Log and privacy

- The log says who asked, who decided, and which fields changed. It never has the values.
- The values that were asked for are kept with the request, because the person and the approver need
  them. A4 decides for how long.
- Requests are seen by the person, by whoever they wait for, and by whoever may see those fields of
  that person anyway. For someone who may see only some of the fields, the others are left out.

## Checks

- Each level of a field from both sides: view, ask and edit, for one's own record and someone else's.
- "Ask" can't be given for other people's records, nor for fields with history.
- An approver learns only the fields asked for. A manager who isn't an approver learns nothing.
- Nobody approves their own request, also not someone in HR.
- Taken back, refused, and approved after the value changed. Two people who decide at the same time.
- In a browser: a change at once and one that waits in the same form, the approver's list, and taking a
  request back, on desktop and phone, in light and dark, and in Hebrew.

## Calls made here

For the maintainer to approve with the rest:

1. "Ask to change" is a level in roles, only for one's own record.
2. The fields in the table above: names, address, birth date and marital status need approval.
3. HR approves at first, and not the manager, because managers don't see these details.
4. One request at a time for each person, answered as a whole.
5. Programs get 403 for fields that need approval, instead of a request in the background.
6. Gender can be changed at once, because nobody should have to approve it.
