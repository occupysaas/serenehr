# SereneHR roadmap

This page splits SereneHR into items that several people and their agents can build at once. Each has a one-page brief here and an issue labelled `path`. The design behind it is [the roadmap design](../superpowers/specs/2026-12-29-serenehr-roadmap-design.md).

**Only the "Needs" column decides the order.** An item can be claimed when everything it needs has merged. GitHub shows the same on each issue as "Blocked by".

## Free on day one

- [F1](f1-source-policy.md) Source policy and project rules (maintainer-only)
- [F2](f2-interviews.md) Talk to HR managers (maintainer-only)

Merging F1 frees [F3](f3-skeleton-from-gidora.md) (Server and app skeleton from Gidora).

The live status is always the issue list:

```bash
gh issue list -R occupysaas/serenehr --label path --state open --limit 100
```

## Items

### Foundation

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [F1 Source policy and project rules](f1-source-policy.md) (maintainer-only) | Small | nothing | yes | {{issue:F1}} |
| [F2 Talk to HR managers](f2-interviews.md) (maintainer-only) | Small | nothing | yes | {{issue:F2}} |
| [F3 Server and app skeleton from Gidora](f3-skeleton-from-gidora.md) | Large | F1 | yes | {{issue:F3}} |
| [F4 API contract and mock server](f4-api-contract.md) | Large | F3 | yes | {{issue:F4}} |

### People

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [E1 Employees and their fields](e1-employees.md) | Large | F4 | yes | {{issue:E1}} |
| [E2 Job, pay and status history](e2-employment-history.md) | Large | E1 | yes | {{issue:E2}} |
| [E3 Custom fields and tables](e3-custom-fields.md) | Large | E2 | yes | {{issue:E3}} |
| [E4 Directory, org chart and photos](e4-directory-org-chart.md) | Medium | E2, A1 | yes | {{issue:E4}} |
| [E5 Employee files](e5-employee-files.md) | Medium | A1 | yes | {{issue:E5}} |
| [E6 People update their own details](e6-change-requests.md) | Medium | A2 | yes | {{issue:E6}} |
| [E7 Reports and export](e7-reports.md) | Medium | E2, A1 | yes | {{issue:E7}} |

### Access and privacy

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [A1 Roles and access by field](a1-roles-access.md) | Large | E2 | yes | {{issue:A1}} |
| [A2 Approvals](a2-approvals.md) | Medium | A1 | yes | {{issue:A2}} |
| [A3 Log of changes and sensitive views](a3-access-log.md) | Medium | A1 | yes | {{issue:A3}} |
| [A4 Keeping and deleting records](a4-retention.md) | Large | A3, E5 | yes | {{issue:A4}} |

### Time off

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [T1 Policies and balances](t1-time-off-balances.md) | Large | A1 | yes | {{issue:T1}} |
| [T2 Holidays and working days](t2-holidays.md) | Small | E2 | yes | {{issue:T2}} |
| [T3 Requests and approval](t3-time-off-requests.md) | Large | T1, T2, A2 | yes | {{issue:T3}} |
| [T4 Accrual and carry-over](t4-accrual.md) | Large | T1 | yes | {{issue:T4}} |
| [T5 Who is away](t5-whos-out.md) | Medium | T3 | yes | {{issue:T5}} |

### Reviews

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [R1 Goals](r1-goals.md) | Medium | A1 | yes | {{issue:R1}} |
| [R2 Review cycles and forms](r2-review-cycles.md) | Large | A1, N1 | yes | {{issue:R2}} |
| [R3 Self-review and manager review](r3-writing-reviews.md) | Large | R2 | yes | {{issue:R3}} |
| [R4 Feedback from colleagues](r4-peer-feedback.md) | Medium | R3 | later | {{issue:R4}} |
| [R5 Sharing and sign-off](r5-share-sign-off.md) | Medium | R3 | yes | {{issue:R5}} |
| [R6 Comparing ratings](r6-calibration.md) | Medium | R5 | later | {{issue:R6}} |

### Notifications

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [N1 Notifications and email](n1-notifications.md) | Medium | A1 | yes | {{issue:N1}} |

### Hiring

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [H1 Job openings and careers page](h1-jobs-careers-page.md) | Large | A1 | later | {{issue:H1}} |
| [H2 Apply without an account](h2-apply.md) | Large | H1 | later | {{issue:H2}} |
| [H3 Hiring pipeline](h3-pipeline.md) | Large | H2, N1 | later | {{issue:H3}} |
| [H4 Interviews and scorecards](h4-interviews-scorecards.md) | Medium | H3 | later | {{issue:H4}} |
| [H5 From offer to employee](h5-offer-to-hire.md) | Large | H4, O2 | later | {{issue:H5}} |
| [H6 Voluntary equal-opportunity questions](h6-equal-opportunity.md) | Medium | H2 | later | {{issue:H6}} |
| [H7 Open way to apply for programs](h7-open-apply.md) | Medium | H2 | later | {{issue:H7}} |

### Onboarding

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [O1 Joining and leaving checklists](o1-checklists.md) | Medium | N1 | later | {{issue:O1}} |
| [O2 Signatures with SignXLine](o2-signatures.md) | Large | E5 | later | {{issue:O2}} |

### Moving from BambooHR

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [I1 Import people from files](i1-import-files.md) | Large | E3, A1 | yes | {{issue:I1}} |
| [I2 Import from a BambooHR account](i2-import-bamboohr.md) | Large | I1 | yes | {{issue:I2}} |
| [I3 Import time off and files](i3-import-time-off-files.md) | Medium | I2, T3 | yes | {{issue:I3}} |
| [I4 Try a real move, and a guide](i4-real-import-check.md) (maintainer-only) | Medium | I3 | yes | {{issue:I4}} |

### Compatible API

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [C1 Checks with BambooHR's own libraries](c1-client-checks.md) | Medium | E1 | yes | {{issue:C1}} |
| [C2 Webhooks](c2-webhooks.md) | Medium | E2, A1 | later | {{issue:C2}} |
| [C3 The rest of the compatible API](c3-rest-of-api.md) | Large | E3, T3, R1, C2 | later | {{issue:C3}} |

### Payroll

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [P1 Export for payroll](p1-payroll-export.md) | Medium | T3 | later | {{issue:P1}} |

### Release

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [L1 Releases, upgrade and backup](l1-release-pipeline.md) | Medium | F3 | yes | {{issue:L1}} |
| [L2 Security and privacy review](l2-security-privacy-review.md) (maintainer-only) | Medium | A4, R5, I3, T5, E6, E7 | yes | {{issue:L2}} |
| [L3 Release 0.1.0](l3-first-release.md) (maintainer-only) | Small | F2, C1, E4, T4, R1, I4, L1, L2 | yes | {{issue:L3}} |

## Claiming

- **Claim:** comment `claiming` on the issue. The maintainer confirms by adding `claimed` and assigning you.
- **First comment wins** until the maintainer confirms or declines it.
- **Release:** comment `released` if you stop, and say where the work stands.
- **Finish:** the pull request says `Closes #<issue>`.

## Free items

An item is free when its issue is open, it has no `claimed` label and no waiting `claiming` comment, everything it needs has merged, and it isn't `maintainer-only` (unless you are the maintainer).

## Shared files

Two free items can still touch the same file. The ones to watch are the API contract, the database migrations, the language files and the route list.

- Change them in the smallest commit you can, and merge from `main` before opening the pull request.
- A migration takes its number when its branch merges: the next one after the latest on `main`. Never edit one that has merged.
