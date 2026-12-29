# A2: Approvals

Status: built (2026-12-29). The maintainer asked for the work to go ahead without separate
approvals, so this page is both spec and plan.

## Goal

Every kind of request asks the same rules who has to approve it. Time off (T3) is the first, and
change requests (E6) come later.

## Do SalesCompel's definitions fit?

Read at SalesCompel `122bceb2f9e7044296eb687ac7f4356a0e3017af`. No code was taken.

- **Use them as they are.** They are Salesforce's files, with formulas, record locks and actions
  that change fields. An administrator here should need none of that.
- **Our own, with three of the ideas (chosen).** Steps in order, one or all approvers of a step, and
  a request that keeps the rule it started with.

## Rules

- Each kind of request has 1 to 5 steps. A step has approvers: the manager, the manager's manager, a
  person or a role. One member speaks for a role.
- **One answer is enough, or all approvers are needed.** Either way one refusal ends the request.
- Only administrators change rules, because whoever does could approve anything.
- At first the manager approves time off.

## Who can decide

It is worked out each time, for the company's day:

1. The approvers of the present step who may sign in and still work here.
2. While one of them is away, also their stand-in. A stand-in's own stand-in doesn't count.
3. Never who the request is about, and never who made it.
4. If nobody who is here is left, the administrators, with the same exception.

One answer counts for every approver of the step that the person can answer for. So someone who is
both the manager and in the role answers once.

If the only administrator asks and has no manager, nobody can decide. The company then needs a
second administrator.

## Stand-ins

Everyone who works here can choose one for themselves, for up to a year, and administrators for
anyone. Someone has one at a time. People see their own, and administrators all.

## For the next items

`internal/approvals` has `Start`, `Decide`, `Cancel`, `Waiting` and `Deciders`. T3 adds the page with
what waits for someone, because only it knows what to show of a request. It also has to let
approvers see the request, and nothing else about the employee.

## Log

Changes to rules, requests and stand-ins are in the log. Single answers are in
`approval_decisions`, which is never changed.
