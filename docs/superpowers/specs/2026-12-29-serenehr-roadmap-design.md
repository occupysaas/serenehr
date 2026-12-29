# SereneHR: roadmap design

Status: draft for maintainer approval (2026-12-29).

## Intent

SereneHR is an open-source HR system for US companies with about 20 to 200 people: employee records, time off and year-end reviews first, then hiring. Programs written for the BambooHR API can use it.

BambooHR charges for each employee each month, and review cycles need a plan above the cheapest one. SereneHR charges nothing for people.

## Decisions

- **Start from Gidora.** Same stack (Go, PostgreSQL, Vue, TypeScript), and it already has accounts, groups, single sign-on, email, files, webhooks, languages, CI and releases. F3 copies it at one recorded commit.
- **Compatible from the start, from a licensed source.** BambooHR publishes its API description, `specs/public.yaml`, inside its MIT-licensed Python and PHP libraries. The copy generated on December 22, 2026 has 397 operations. F4 takes the ones we need from there, keeps the MIT notice, and does not use the documentation site's text.
- **Reviews are our own design.** The public API covers goals, but has no operations for review cycles or finished reviews.
- **Access by field comes before features.** Pay, identity, medical and review data make a leak worse here than in any sibling product. A1 decides access in one place, and everything that shows data needs it.
- **History by date is the base.** Job, manager, pay and status are rows with a start date, so past and future changes are ordinary data.
- **No payroll.** Export to a payroll provider instead.

## Release 0.1.0

33 of the 47 items make up 0.1.0. The [roadmap](../../paths/README.md) marks them.

## Not planned for 0.1.0

- Hiring, onboarding and signatures, which come next
- Payroll, tax and benefits enrolment
- Time clocks and shift schedules
- Scoring applicants or employees with AI
- Laws outside the United States

## The longest chain

This order decides how soon 0.1.0 can ship, whatever the number of people:

F1 → F3 → F4 → E1 → E2 → A1 → N1 → R2 → R3 → R5 → L2 → L3

Give these items to the most available person first. Everything else can run beside them.

## Every plan keeps the same shape

1. Review BambooHR's public changelog since the last plan, where the item is about compatibility.
2. Observe or read the permitted sources in `CLEAN_ROOM.md`, and record what you learned in your own words in `docs/compat/observations/`.
3. Storage, through a forward-only migration with an upgrade test.
4. API operations, with the source of each.
5. Behavior, with access checks on every read path.
6. Interface, translated and usable by keyboard.
7. Tests, including one with someone who isn't allowed.
8. Documentation, decisions and known gaps.

## Risks

- **Copied code drifts from its sibling.** A security fix in one project must reach the others. F3 records the source commit, and security fixes name the sibling repositories to check.
- **Too many projects at once.** Gidora, Sophidora and Servidora are all under way. Take F1 to F4 here first, and start the rest as people become free.
- **Agents agree with each other.** The reviewer of a task is never the model that wrote it.
