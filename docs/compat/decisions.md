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
| 13 | 2026-12-29 | E2 | A change takes effect at midnight in the company's time zone, for everyone. | The description says "today in the company's time zone". A day for each location would make reports disagree. [Design](../superpowers/specs/2026-12-29-e2-employment-history-design.md) |
| 14 | 2026-12-29 | E2 | Job and pay fields sent to `update employee` add a row from today, as the description says of the employment status. The same values again add nothing. | One rule for all three tables. |
| 15 | 2026-12-29 | E2 | Rows dated in the future are left out for someone who may not change them. | A planned dismissal or raise isn't theirs to find out from a table. |
| 16 | 2026-12-29 | E2 | A list only takes names that it has. Others are refused with 406, or 409 on the employee. | A typing mistake must not make a new department. |
| 17 | 2026-12-29 | E2 | `status` can't be written. It follows from the employment status. | Two places would disagree. |
| 18 | 2026-12-29 | E2 | Pay is text such as `52000.00 USD` in `get employee` and tables, and an object with `amount` and `currency` in the list. | The description has the object for the list and only plain values for tables. |
| 19 | 2026-12-29 | A1 | By default managers see work contact, job and employment status of everyone below them, and not pay or private details. | Pay shouldn't be the default, and a company can add it. [Design](../superpowers/specs/2026-12-29-a1-roles-access-design.md) |
| 20 | 2026-12-29 | A1 | Access from several roles adds up. No role takes access away. | One can tell what someone may do without knowing an order. |
| 21 | 2026-12-29 | A1 | Someone whose employment ended sees only their own record. | Forgetting to take away a role must not leave everyone's data open. |
| 22 | 2026-12-29 | A1 | The list of users has numbers of our own, and leaves out the last sign-in. | The description wants a number. The time isn't kept. |
| 23 | 2026-12-29 | E4 | Everyone who works here sees the same chosen fields of everyone who works here. It isn't part of the roles. | One short list is easier to check than what several roles add up to. [Design](../superpowers/specs/2026-12-29-e4-directory-org-chart-design.md) |
| 24 | 2026-12-29 | E4 | Photos are always answered as JPEG, and `width` and `height` are ignored. `photoUrl` needs a sign-in, unlike BambooHR's signed address. | A link that works for anyone could be passed on. |
| 25 | 2026-12-29 | T2 | Part-time is hours for each weekday, from a day on. | A percentage doesn't say which days are free. [Design](../superpowers/specs/2026-12-29-t2-holidays-design.md) |
| 26 | 2026-12-29 | T2 | An audience with several list values needs one value of each list that is named: one of the locations and one of the departments. | The description doesn't say. Anything else would make a narrower choice reach more people. |
| 27 | 2026-12-29 | T2 | The countries of a holiday are compared with the home address. Someone without a country has no such holiday. | Locations have no country. The home address is what BambooHR's fields have. |
| 28 | 2026-12-29 | T1 | Each category is counted in hours or days. Amounts have up to 4 decimals and are only rounded when shown, half away from zero. | The API has both units, and a precision up to 4. [Design](../superpowers/specs/2026-12-29-t1-time-off-balances-design.md) |
| 29 | 2026-12-29 | T1 | Time off that isn't limited has a balance of 0, whatever was used. | The description doesn't say, and a number below zero would look like a debt. |
| 30 | 2026-12-29 | T1 | Without the permission to manage time off, the list of types has those that the person has a policy for. | The description says that the list depends on the role, not how. A category's name can say something about others. |
| 31 | 2026-12-29 | T1 | Managers see the balances of everyone below them until a role says otherwise. | They will decide on requests. In BambooHR it has to be given. An administrator can take it away. |
| 32 | 2026-12-29 | A3 | The log has pay, birth date, gender, marital status, home address and the notes on time off as sensitive. | What the brief names, with what the catalog has. [Design](../superpowers/specs/2026-12-29-a3-access-log-design.md) |
| 33 | 2026-12-29 | A3 | The log has the names of fields and no values. | It can't be corrected or erased. What a row in the job, pay or status tables said before is kept beside the table. |
| 34 | 2026-12-29 | C1 | BambooHR's libraries are pointed at another server with their own setting, `with_host` or `withHost`. SereneHR needs HTTPS for them. | Both have it and need no change. Both turn `http` into `https`. [Design](../superpowers/specs/2026-12-29-c1-client-checks-design.md) |
| 35 | 2026-12-29 | C1 | `filter` and `page` of the list of employees also work as one JSON object, yes and no also as `1` and `0`, and a photo form also without its content type. | The libraries send these, though the description says otherwise. |
| 36 | 2026-12-29 | C1 | Where the description has no answer besides a 200 or 201, we send `{}`. | The PHP library fails on an empty one after the work is done, and a program would do it again. |
| 37 | 2026-12-29 | A2 | Approval rules are our own: steps with approvers, of whom one or all are needed. SalesCompel's definitions aren't used. | Those are files with formulas, record locks and field updates, which this doesn't need. [Design](../superpowers/specs/2026-12-29-a2-approvals-design.md) |
| 38 | 2026-12-29 | A2 | Who has to approve is worked out when someone looks, and not kept with the request. | A new manager, an absence or a dismissal counts at once. |
| 39 | 2026-12-29 | A2 | Nobody decides on a request that is about them or that they made for someone else. If that leaves nobody who is here, administrators decide. | A request must neither approve itself nor wait for ever. |
| 40 | 2026-12-29 | T3 | Time off leaves the balance when it is approved, one entry for each day on that day. Cancelling adds entries that give it back. | Nothing is promised twice, and a refused request leaves no trace in the balance. [Design](../superpowers/specs/2026-12-29-t3-time-off-requests-design.md) |
| 41 | 2026-12-29 | T3 | Each policy says how far below zero a balance may go, 0 at first. The check looks at every day from the first of the request on. Other requests that wait count when someone asks, and not when one is approved. | The maintainer decided the limit. At approval the first one gets the time, so that two can't block each other. |
| 42 | 2026-12-29 | T3 | A short working day is a whole day in categories that are counted in days. The amounts are kept with the request, whatever becomes a holiday later. | The description doesn't say. What was approved shouldn't change by itself. |
| 43 | 2026-12-29 | T3 | Administrators can't approve out of turn, and refusing needs a note. In BambooHR the first is possible and the second isn't needed. | Nobody should pass over who was named. They can record time off for others as approved. |
| 44 | 2026-12-29 | T3 | A history item of the kind `used` answers 409 for an approved request. | The approval already wrote it. A second one would take the time twice. |
| 45 | 2026-12-29 | T3 | `approvers` of a new request has only the step that it waits for now. | Who comes later can change until then. |
| 46 | 2026-12-29 | T4 | What someone earns is written until today and worked out for later days, by one function. A nightly run writes it, and a late one makes no balance wrong. | The past doesn't change by itself, and people can plan. [Design](../superpowers/specs/2026-12-29-t4-accrual-design.md) |
| 47 | 2026-12-29 | T4 | A changed schedule counts from today or later. What was earned stays. | The maintainer decided it. Nobody loses days that they planned with. |
| 48 | 2026-12-29 | T4 | `accrualStartDate` is the day from which a policy counts, and everything since then is added. Years of service count from the hire date. | The description names only one date. With one, an import would add years of time that were used long ago, or lose the years of service. |
| 49 | 2026-12-29 | T4 | People can ask for time that they will have earned by then. The carry-over is worked out with the request in it. | Time that is taken in December isn't lost in January. |
| 50 | 2026-12-29 | T4 | An entry that comes late works out the last carry-over again, and writes the difference as an entry. | Otherwise too much stays cut. Older ones stay as they are. What counted on that day is kept, so another policy, schedule or hire date doesn't change it later. |
| 51 | 2026-12-29 | T4 | Balances can be asked for at most 5 years ahead, and later days answer 400. | One request for a day in the far future would keep the server busy. |
| 52 | 2026-12-29 | T4 | Hours of work are entered by whoever may change someone's time off. | There is no time clock. |
| 53 | 2026-12-29 | T4 | "The first period counts in full" counts the days before the start too, and only if nothing in the period was earned before. Who leaves in that period gets a share. | Otherwise ending a policy and giving it again earns the period twice. |
