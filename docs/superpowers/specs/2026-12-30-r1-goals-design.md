# R1: Goals

Status: approved by the maintainer on 2026-12-30.

## Goal

People and their managers agree on what someone wants to reach, and see how far it is. Programs
written for BambooHR's goals work with it. Reviews (R3) will show the goals beside the form.

## What there is

**A goal** belongs to one employee. It has a title, a description, a day when it is due, and progress
from 0 to 100 percent. With **milestones**, at most 10, progress is the share of them that is done,
and nobody sets it by hand. At 100 percent it is completed, with the day.

**Closing** ends a goal that isn't followed any more, with a comment if someone wants. A closed goal
can't be changed, only opened again or deleted.

**Sharing** lets colleagues see one goal with its comments, and write comments. They see nothing else
of the person through it.

**Aligning** says that a goal helps with one of a manager's. It is a link, not a tree: progress doesn't
add up.

## Who may do what

This is the decision that the brief asks for. Goals become one more thing that roles give access to,
beside `timeOff`: `goals`, with "view" or "edit" for oneself, one's team, or everyone.

| | At first |
|---|---|
| Employees | Set and change their own goals |
| Managers | Set and change the goals of everyone below them |
| HR | Everyone's, through the access to everything that it has |
| Whom a goal is shared with | See this goal and comment on it |

- A company where only managers set goals takes "edit" away from employees. They still see their goals,
  comment, and report progress on them.
- Nobody deletes a goal that someone else set for them. They can close it.
- Comments are changed and deleted by whoever wrote them. Administrators can delete any.
- The one with the goal chooses with whom to share it, and so does whoever may edit it. The choice is among
  the people in the directory. The person themself always stays.
- Aligning is for whoever may edit the goal, except its owner, as the API describes it. Options are the
  open goals of the managers above, as far as the one who chooses may see them. Whoever can't see
  the other goal isn't told its title.
- Someone who left sees their own goals and changes nothing. Goals shared with them are gone from view.

## The API

All 19 operations planned for R1, with their names, answers and errors: list, create, change, delete,
progress, milestones, sharing, close, open again, comments, options, counts and the two combined
answers. The rules that the description states are kept, such as:

- Progress by hand is refused for a goal with milestones.
- The day of completion is needed when progress is set to 100 percent on its own, and refused below.
  Where the description doesn't ask for it, it is today.
- The list of those it is shared with has to include the owner.
- A list has at most 50 goals, without the closed ones unless they are asked for.

The page uses an operation of our own, with pages, so that goal 51 can be found.

## In the browser

- **Goals**, a page in the menu: one's own goals, and those shared with me. In progress, completed and
  closed are apart.
- **A tab in the profile** for whoever may see that person's goals.
- A goal opens in a dialog with its milestones to tick, progress, comments and whom it is shared with.
- Setting or changing one is a small dialog. People are found by typing their name.

## The log

It says who added, changed or deleted a goal or comment of whom, and which parts. It never has the
title or the text, because entries can't be corrected. Opening a goal isn't logged: it isn't pay or
something private, and those who see it were given it on purpose.

## Approaches

- **One access for goals in the roles that exist (chosen).** One rule for the API, the page and later the
  reviews. Companies change it where they change everything else.
- **Fixed rules: owner and managers.** Less to build, but HR couldn't be kept out or let in.
- **Rights for each goal.** Sharing already does what people need of this.

## Checks

- Each operation, with someone who isn't allowed: a colleague, a manager of another team, someone whom
  another goal is shared with, someone who left.
- A goal, its title in an alignment and its comments don't show up for them anywhere, not even as a
  count.
- Two people who tick milestones at the same moment don't lose one.
- BambooHR's own Python and PHP libraries make, change, share, comment on and close a goal.
- Browser tests on a desktop and a phone, in three languages, light and dark.
- The upgrade check gets a goal. The roles have one more line after it, which the check has to expect.

## Not here

- Trees of company goals, and progress that adds up.
- Milestones with numbers. The description calls them outdated.
- Messages about goals (N1), and goals in reports.

## Calls to check

1. Employees set their own goals from the start, and managers those of everyone below them.
2. Everyone reports progress on their own goals, even where only managers set them.
3. Nobody deletes a goal that someone else set for them.
4. A shared goal shows its comments too, also those from before it was shared. The dialog says so.
5. An aligned goal is a link to a manager's goal, without adding up.
6. Opening a goal isn't in the log. Changes are, without their text.
