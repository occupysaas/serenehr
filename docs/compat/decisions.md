# Decisions

What we chose where the sources leave it open, or where the choice shapes the product. Newest last.

| # | Date | Item | Decision | Why |
|---|---|---|---|---|
| 1 | 2026-12-29 | F3 | The skeleton is copied from Sophidora, which has Gidora's foundation already trimmed. | The code is reviewed and tested, without the issue tracker. [Design](../superpowers/specs/2026-12-29-f3-skeleton-from-gidora-design.md) |
| 2 | 2026-12-29 | F3 | No shared library. A fix in shared code is checked against the sibling projects by hand. | Four young projects change too fast to agree on one. NOTICE records the commits. |
| 3 | 2026-12-29 | F3 | Our own API is under `/api/serenehr/1`. Every unknown path under `/api` answers 404 in JSON, never with the web app. | A program must not take a page for an answer. |
| 4 | 2026-12-29 | F4 | 81 of BambooHR's 397 operations are planned for 0.1.0: those that its items name. | Hiring, webhooks, datasets, reports, payroll, benefits, time tracking and training belong to later items or to none. |
| 5 | 2026-12-29 | F4 | The compatible API is at `/api/v1`, `/api/v1_1` and `/api/v1_2`, and also at the older `/api/gateway.php/{company}/v1`. Any company name works. | One server has one company, so its name can only be wrong. Refusing would only break programs that were set up with another name. |
| 6 | 2026-12-29 | F4 | An API token works as the Basic name with any password, as well as with the person's email address. | BambooHR's libraries send the key as the name and `x` as the password. |
| 7 | 2026-12-29 | F4 | Errors are our JSON, with the reason also in the header `X-BambooHR-Error-Message`. | The description gives most errors no body, and names this header. |
| 8 | 2026-12-29 | E1 | An employee and a login are two records, and an administrator links them. | Not every employee signs in, and not everyone who signs in is an employee. [Design](../superpowers/specs/2026-12-29-e1-employees-design.md) |
| 9 | 2026-12-29 | E1 | Reading a field that doesn't exist leaves it out. Writing one is refused with 400. | The description says so for reading, and nothing for writing. A typing mistake must not lose data quietly. |
| 10 | 2026-12-29 | E1 | Someone who may not see an employee gets 403 whether or not the employee exists. Administrators get 404. | The answer must not say who works here. |
| 11 | 2026-12-29 | E1 | A filter never finds an employee by a field that the reader may not see. | Trying values would give the field away. |
| 12 | 2026-12-29 | E1 | Field ids are our own. Programs should use names. | Ids aren't in the description, and differ between BambooHR's customers. |
