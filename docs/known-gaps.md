# Known gaps

What doesn't work yet and isn't an item on the [roadmap](paths/README.md) by itself.

| Since | Gap | Until then |
|---|---|---|
| F3 | People can't change or reset their own password. | Whoever runs the server uses `serenehr set-password`. |
| F3 | There are no pages for accounts or API tokens. | `serenehr add-user`, and the API for tokens. |
| F3 | One sign-in provider, without groups from it. Someone needs an account before their first single sign-on. | `serenehr add-user -no-password` |
| F3 | Pull requests aren't checked against GitHub's list of vulnerable packages. | `security.yml` checks each week and when packages change on `main`. |
| F3 | If a proxy isn't named in `SERENEHR_PROXIES`, or someone on your own private network pretends to be one, wrong passwords are only counted for each account, not for each network. Counting them for the proxy would lock everyone out at once. | Name your proxies. The log warns when one isn't named. |
| E5 | Files are kept in the database, up to 25 MiB each, rather than in S3. | Backups include all files automatically. |
| F3 | Five languages, of Gidora's 31. | Later items add more once the pages have settled. |
| F4 | BambooHR's API can also answer in XML, and does so for some operations when a program names no format. SereneHR always answers in JSON. | Ask for JSON, as BambooHR's own libraries do. |
| F4 | Programs can't get access with OAuth yet, only with an API token. | C3 decides. |
| E1 | Social security numbers and ethnicity aren't kept. The first needs encryption in the database, the second separate access. | Don't put them in other fields. |
| E1 | Ending someone's employment doesn't stop their account from signing in. | Empty the account in the employee's profile, so that it shows no record. It can be deleted under [Records](retention.md) 3 months after they left. |
| E1 | The list and `get employee` say nothing for BambooHR fields that SereneHR doesn't have yet. | `GET /api/v1/meta/fields` lists those it has. |
| E2 | The names of the columns in the pay and employment status tables aren't in the description. SereneHR's are our guess, and it also takes the names of the fields. | BambooHR's libraries accept any name, so C1 couldn't confirm them. `GET /api/v1/meta/tables` lists them. |
| E2 | Only the status that came as Terminated ends employment. It can be renamed, but there can't be a second one. | Use the reason and the kind of ending to tell them apart. |
| E2 | Pay schedules, overtime rates and teams aren't kept. | |
| A1 | Someone who may change a field for everyone may also change it for themselves, such as their own pay or time off. | Every correction keeps what was there. A2 brings approvals. |
| E4 | A photo that a program uploads isn't turned the right way up, if the camera only noted how it was held. | The web app turns it. |
| E4 | The directory and chart are sent as a whole, which is fine for some thousands of people. | |
| T2 | Holidays are entered by hand, each year again, or come from a BambooHR account. There is no catalog, so `globalHolidayUuid` answers 404. | |
| T2 | The country of an address must be a code or the English name to match a holiday. | Choose by location instead. |
| T2 | A change to the company's usual week also changes how the past counts. | Give people their own week from the day it changes. |
| T1 | The log says that someone's time off policy changed, not from which to which. | |
| A3 | Signing in isn't in the log, and neither are requests that were refused. | |
| A3 | Whoever runs the database can still remove the log's protection. | Give that access to few people, and keep backups elsewhere. |
| A3 | A connection pooler such as PgBouncer must keep a connection for a whole session (`pool_mode = session`). Otherwise the log can name the wrong person. | |
| T4 | Time can't carry over on the work anniversary, only on one day of the year for everyone with the policy. | Give each group its own policy with its own day. |
| T4 | Someone who already earned time gets another accruing policy only from today, not from a later day. | Change it on that day, or plan a new schedule for the policy. |
| T4 | If someone's leaving is recorded late, what they earned since then stays. | Adjust the balance. |
| T4 | Time can't be earned and locked for a while. A policy can only start earning later. | Say in the policy's name from when it may be used. |
| T4 | Hours of work are entered by hand, one person at a time. | Enter them for each pay period. |
| T5 | A proxy in front of the server may write the addresses of calendar feeds into its log. They work like passwords. | Leave `/api/serenehr/1/calendar/` out of the proxy's log. |
| T5 | Calendar apps read a feed when they like, often only once a day. | The page is always current. |
| T5 | `list-calendar-events` isn't there yet. | C3 adds it. |
| E6 | Programs written for BambooHR can't ask for a change that needs approval. | The web app, or our own API under `/api/serenehr/1`. |
| E6 | A work email address or employee number that someone else has can be asked for, if a role allows it, and then can't be approved. | The approver is told, and can refuse. |
| E7 | Someone who came back counts only from the new hire date, if it was never recorded that they left. | Add the day they left to the employment status history. |
| E7 | Choices of a list that weren't saved are gone after leaving the page. | Save the list. |
| E7 | Reports don't have time off, sums or averages, charts, or a schedule. | Export the list. |
| E7 | A CSV file opens in a single column if the computer's region expects another separator than the language of SereneHR. | Import the file, and choose the separator there. |
| E7 | `GET /api/v1/employees` can be filtered by a sensitive field, and the log has only those who were found. | |
| R1 | Milestones with numbers don't exist. BambooHR's description calls them outdated, and their fields are always null. | A milestone for each step. |
| R1 | The older forms of three operations (`update-goal-v1`, and `v1` and `v1_1` of the filters and the combined answer) don't exist. | The newest form of each. |
| R1 | There are no goals of the company or a team, and progress doesn't add up from one goal to another. | A manager sets a goal, and other goals say that they help with it. |
| R1 | Nobody gets a message about a goal that was set, shared or commented on. | |
| R1 | Whoever can't see the goal that another one helps with isn't told that there is one. | |
| A4 | Nothing is deleted by itself. | Administrators get a message each month. Issue [#84](https://github.com/occupysaas/serenehr/issues/84). |
| A4 | There is one set of rules, also for a company in several countries or states. | Use the longest period. Issue [#85](https://github.com/occupysaas/serenehr/issues/85). |
| A4 | Accounts of people without a record here can't be deleted. | Issue [#86](https://github.com/occupysaas/serenehr/issues/86). |
| A4 | Old records of people who still work here are never due, such as requests from years ago. | |
| A4 | Texts by others, files, and a name somebody had earlier aren't searched for the name of who is deleted. | [What to look at yourself](retention.md#delete-what-is-due) |
| A4 | The list of deletions can't recognize somebody in a CSV file, because it has no names. | Take them out of the file. |
| L1 | Nothing starts backups by itself or says that one failed. | Use the computer's timetable, which can send an email: see [Backups](backup.md). |
| L1 | A backup doesn't have the settings in `.env`, nor the private key. | Keep both in a password manager. |
| L1 | Moving to the next major version of PostgreSQL isn't automatic. | Make a backup, and restore it into a new installation with the newer version. |
| L1 | There are no programs for Windows, and those for macOS aren't signed by Apple. | Use Docker. |
| H1 | Nobody can apply on the careers page. | It shows an email address for applications, until H2. |
| H1 | Locations of openings have no address, and the careers page has no data for search engines. | |
| H1 | Nobody gets a message when an opening is about to go on hold. | The page about hiring shows it, until N1 adds messages. |
| H1 | The kind of employment is a text that isn't translated on the careers page. | Write it in the language of the opening. |
| H1 | When someone joins or leaves a hiring team, the log names them, but not the opening. | The opening shows who is on its team now. |
| E3 | Custom table rows aren't columns in single-row employee reports yet; standalone custom fields are. | Read custom tables on the employee profile or via `/api/v1/employees/{id}/tables/{table}`. |
| I1 | Excel files can't be imported. | Save the sheet as CSV. |
| I1 | A file has one line for each person. Earlier jobs and pay, custom tables, time off and files can't be imported from a file. | Import from the BambooHR account, or add earlier rows on the profile or with the API. |
| I1 | The import wasn't tried with a real export from BambooHR. | Look at the preview. I4 tries it. |
| I1 | An import can't be undone, and it can't empty a field. | Make a [backup](backup.md) before, and correct people on their profile. |
| I1 | While an import runs, saving someone who is in the file waits until it is over. | Import large files when few people are working. |
| I1 | A column with the id of the manager (`supervisorEid`) isn't matched by itself, because it isn't the employee number. | Export the manager's name too. |
| I2 | The import from a BambooHR account was never tried with a real one, only with a made-up one that follows the description in BambooHR's libraries. | Look at the report and the preview. I4 tries it. |
| I2 | The description doesn't say what the columns of pay and status are called. Those that we suggest are guesses. | Choose where each column goes, before the preview. A column that BambooHR doesn't name in its list of tables is only told, not copied. |
| I2 | BambooHR's list of tables has no labels, so a new table is called as in the API, such as "Employee education". | Change the name before the import. |
| I2 | An API key can't ask whether a custom table has dates, or whether a custom field is encrypted. | A new table with a column `date` is suggested as one with dates. Tick only the fields that you want here. |
| I2 | At most 2,000 people and 32 MB in one import. | |
| I2 | If the page is closed, everything has to be read again. | Keep the page open until the import is done. |
| I2 | Someone who was deleted in BambooHR, or a row that was, stays here. The preview lists the rows. | Remove them by hand. |
| I3 | Schedules of time off policies aren't copied from BambooHR. | Set up a policy that accrues before the import, and choose it there. |
| I3 | Requests that still wait in BambooHR aren't copied, only listed. | Decide them there, and import again. |
| I3 | How a balance came about before the day of the import can't be seen here, nor who approved a request. | Keep a report from BambooHR. |
| I3 | Time off of a category that isn't in BambooHR's list anymore has no name there, if only balances have it. | Rename it here, or leave it out. |
| I3 | If BambooHR sends a file from another address, by a redirect, it isn't copied. Its description doesn't say that it does, and it wasn't tried with a real account. | The file is listed as not copied. I4 tries it. |
| I3 | Files over 25 MiB aren't copied, and neither are photos, files of the company and who uploaded a file. | They are listed before copying. Keep them elsewhere. |
| I3 | The page has to stay open while files are copied. | Open it again, and it goes on with those that are missing. |
| R2 | Everyone in a round gets the same questions. | Make two rounds. |
| R2 | The questions and the scale aren't translated. | Write them in the language that everyone reads. |
| R2 | Rounds don't repeat or end by themselves. | A new round copies the questions of the last one. |
| R3 | Nothing is finalized by itself after a due date ([#82](https://github.com/occupysaas/serenehr/issues/82)). | Those who run the round get a message, and decide for each person. |
| R3 | Whoever runs the server can read drafts and reviews in the database and in backups that they can decrypt. | Say so to those who write. |
| R3 | "Away until" and reminders only know time off that was approved here. | Give more time by hand. |
| R3 | If a review is changed in two windows, the texts aren't merged. The second window keeps what was typed, to copy it. | Write in one window. |
