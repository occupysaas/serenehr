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
| [F1 Source policy and project rules](f1-source-policy.md) (maintainer-only) | Small | nothing | yes | [#1](https://github.com/occupysaas/serenehr/issues/1) |
| [F2 Talk to HR managers](f2-interviews.md) (maintainer-only) | Small | nothing | yes | [#2](https://github.com/occupysaas/serenehr/issues/2) |
| [F3 Server and app skeleton from Gidora](f3-skeleton-from-gidora.md) | Large | F1 | yes | [#3](https://github.com/occupysaas/serenehr/issues/3) |
| [F4 API contract and mock server](f4-api-contract.md) | Large | F3 | yes | [#4](https://github.com/occupysaas/serenehr/issues/4) |

### People

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [E1 Employees and their fields](e1-employees.md) | Large | F4 | yes | [#5](https://github.com/occupysaas/serenehr/issues/5) |
| [E2 Job, pay and status history](e2-employment-history.md) | Large | E1 | yes | [#6](https://github.com/occupysaas/serenehr/issues/6) |
| [E3 Custom fields and tables](e3-custom-fields.md) | Large | E2 | yes | [#7](https://github.com/occupysaas/serenehr/issues/7) |
| [E4 Directory, org chart and photos](e4-directory-org-chart.md) | Medium | E2, A1 | yes | [#8](https://github.com/occupysaas/serenehr/issues/8) |
| [E5 Employee files](e5-employee-files.md) | Medium | A1 | yes | [#9](https://github.com/occupysaas/serenehr/issues/9) |
| [E6 People update their own details](e6-change-requests.md) | Medium | A2 | yes | [#10](https://github.com/occupysaas/serenehr/issues/10) |
| [E7 Reports and export](e7-reports.md) | Medium | E2, A1 | yes | [#11](https://github.com/occupysaas/serenehr/issues/11) |

### Access and privacy

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [A1 Roles and access by field](a1-roles-access.md) | Large | E2 | yes | [#12](https://github.com/occupysaas/serenehr/issues/12) |
| [A2 Approvals](a2-approvals.md) | Medium | A1 | yes | [#13](https://github.com/occupysaas/serenehr/issues/13) |
| [A3 Log of changes and sensitive views](a3-access-log.md) | Medium | A1 | yes | [#14](https://github.com/occupysaas/serenehr/issues/14) |
| [A4 Keeping and deleting records](a4-retention.md) | Large | A3, E5 | yes | [#15](https://github.com/occupysaas/serenehr/issues/15) |

### Time off

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [T1 Policies and balances](t1-time-off-balances.md) | Large | A1 | yes | [#16](https://github.com/occupysaas/serenehr/issues/16) |
| [T2 Holidays and working days](t2-holidays.md) | Small | E2 | yes | [#17](https://github.com/occupysaas/serenehr/issues/17) |
| [T3 Requests and approval](t3-time-off-requests.md) | Large | T1, T2, A2 | yes | [#18](https://github.com/occupysaas/serenehr/issues/18) |
| [T4 Accrual and carry-over](t4-accrual.md) | Large | T1 | yes | [#19](https://github.com/occupysaas/serenehr/issues/19) |
| [T5 Who is away](t5-whos-out.md) | Medium | T3 | yes | [#20](https://github.com/occupysaas/serenehr/issues/20) |

### Reviews

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [R1 Goals](r1-goals.md) | Medium | A1 | yes | [#21](https://github.com/occupysaas/serenehr/issues/21) |
| [R2 Review cycles and forms](r2-review-cycles.md) | Large | A1, N1 | yes | [#22](https://github.com/occupysaas/serenehr/issues/22) |
| [R3 Self-review and manager review](r3-writing-reviews.md) | Large | R2 | yes | [#23](https://github.com/occupysaas/serenehr/issues/23) |
| [R4 Feedback from colleagues](r4-peer-feedback.md) | Medium | R3 | later | [#24](https://github.com/occupysaas/serenehr/issues/24) |
| [R5 Sharing and sign-off](r5-share-sign-off.md) | Medium | R3 | yes | [#25](https://github.com/occupysaas/serenehr/issues/25) |
| [R6 Comparing ratings](r6-calibration.md) | Medium | R5 | later | [#26](https://github.com/occupysaas/serenehr/issues/26) |

### Notifications

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [N1 Notifications and email](n1-notifications.md) | Medium | A1 | yes | [#27](https://github.com/occupysaas/serenehr/issues/27) |

### Hiring

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [H1 Job openings and careers page](h1-jobs-careers-page.md) | Large | A1 | later | [#28](https://github.com/occupysaas/serenehr/issues/28) |
| [H2 Apply without an account](h2-apply.md) | Large | H1 | later | [#29](https://github.com/occupysaas/serenehr/issues/29) |
| [H3 Hiring pipeline](h3-pipeline.md) | Large | H2, N1 | later | [#30](https://github.com/occupysaas/serenehr/issues/30) |
| [H4 Interviews and scorecards](h4-interviews-scorecards.md) | Medium | H3 | later | [#31](https://github.com/occupysaas/serenehr/issues/31) |
| [H5 From offer to employee](h5-offer-to-hire.md) | Large | H4, O2 | later | [#32](https://github.com/occupysaas/serenehr/issues/32) |
| [H6 Voluntary equal-opportunity questions](h6-equal-opportunity.md) | Medium | H2 | later | [#33](https://github.com/occupysaas/serenehr/issues/33) |
| [H7 Open way to apply for programs](h7-open-apply.md) | Medium | H2 | later | [#34](https://github.com/occupysaas/serenehr/issues/34) |

### Onboarding

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [O1 Joining and leaving checklists](o1-checklists.md) | Medium | N1 | later | [#35](https://github.com/occupysaas/serenehr/issues/35) |
| [O2 Signatures with SignXLine](o2-signatures.md) | Large | E5 | later | [#36](https://github.com/occupysaas/serenehr/issues/36) |

### Moving from BambooHR

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [I1 Import people from files](i1-import-files.md) | Large | E3, A1 | yes | [#37](https://github.com/occupysaas/serenehr/issues/37) |
| [I2 Import from a BambooHR account](i2-import-bamboohr.md) | Large | I1 | yes | [#38](https://github.com/occupysaas/serenehr/issues/38) |
| [I3 Import time off and files](i3-import-time-off-files.md) | Medium | I2, T3 | yes | [#39](https://github.com/occupysaas/serenehr/issues/39) |
| [I4 Try a real move, and a guide](i4-real-import-check.md) (maintainer-only) | Medium | I3 | yes | [#40](https://github.com/occupysaas/serenehr/issues/40) |

### Compatible API

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [C1 Checks with BambooHR's own libraries](c1-client-checks.md) | Medium | E1 | yes | [#41](https://github.com/occupysaas/serenehr/issues/41) |
| [C2 Webhooks](c2-webhooks.md) | Medium | E2, A1 | later | [#42](https://github.com/occupysaas/serenehr/issues/42) |
| [C3 The rest of the compatible API](c3-rest-of-api.md) | Large | E3, T3, R1, C2 | later | [#43](https://github.com/occupysaas/serenehr/issues/43) |

### Payroll

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [P1 Export for payroll](p1-payroll-export.md) | Medium | T3 | later | [#44](https://github.com/occupysaas/serenehr/issues/44) |

### Release

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [L1 Releases, upgrade and backup](l1-release-pipeline.md) | Medium | F3 | yes | [#45](https://github.com/occupysaas/serenehr/issues/45) |
| [L2 Security and privacy review](l2-security-privacy-review.md) (maintainer-only) | Medium | A4, R5, I3, T5, E6, E7 | yes | [#46](https://github.com/occupysaas/serenehr/issues/46) |
| [L3 Release 0.1.0](l3-first-release.md) (maintainer-only) | Small | F2, C1, E4, T4, R1, I4, L1, L2 | yes | [#47](https://github.com/occupysaas/serenehr/issues/47) |

## Voting

Items marked "later" have the label `roadmap-vote`. **Add a 👍 to the issue** to vote for one:
[the items, most votes first](https://github.com/occupysaas/serenehr/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

- Votes help set the order after 0.1.0. They don't change what 0.1.0 has or what an item needs first.
- What HR managers say in [F2](f2-interviews.md) counts for more, because people vote for things they don't strictly need. Votes break ties.
- A vote is not a claim. To build an item, [claim it](#claiming).
- For something that isn't here, open a [feature request](https://github.com/occupysaas/serenehr/issues/new?template=feature-request.yml).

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
