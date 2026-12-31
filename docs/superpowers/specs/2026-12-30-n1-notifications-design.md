# N1: Notifications and email

Status: building (2026-12-30). Incorporates all 9 review points from `thomasmeadows` on [#27](https://github.com/occupysaas/serenehr/issues/27).

## Goal

Tell people in the app and by email when a request waits for them, when their own request is
decided, when a waiting request needs a reminder, and when a deadline approaches (for later items
such as R2 review cycles and O1 checklists). Emails only say that something is waiting or was
decided and link to SereneHR — never user-supplied text, pay, medical details, or review content.

## Events covered

- **Approval waiting (T3 time off and E6 change requests):** In-app notification and email to the
  current deciders.
- **Request decided (approved or refused):** In-app notification and email to whoever asked, without
  the approver's note.
- **Step advance:** When a multi-step approval moves to the next step, notify the new step's
  deciders.
- **Edit-recreate deduplication:** When someone edits a waiting time-off or change request (which
  cancels the old approval and starts a new one), supersede the old pending deliveries in the same
  transaction. If an initial waiting email already went out for the replaced request, do not send a
  second immediate waiting email. If it failed, the new request sends it. If it is being sent
  during the edit, the new delivery waits for that claim to end and then sends only what did not
  go out.
- **Deadlines:** General `ScheduleDeadline` helper ready for R2 and O1 (`7 days`, `2 days`, and
  `0 days` before `due_at` at 09:00 in the company time zone).
- **Out of scope:** Chat programs.

## Dynamic recipients and terminated employees

- For approval notifications and reminders, recipients are never frozen when enqueued. At send time
  the worker loads `approvals.LoadPeople` and calls `approvals.People.Deciders(req)`, so stand-ins
  taking over, step advances, or administrator fallback are always picked up.
- Before sending any email (approver, requester, or deadline), verify the recipient's account is
  active and, if linked to an employee record, that the employee's status today is `Active`. A
  terminated employee gets zero emails even though their account can still sign in (E1 known gap).

## Transactions, multi-server claiming and idempotency

- Notification and outbox rows (`notification_deliveries`) are written inside the **same SQL
  transaction** as the request, edit-recreate, cancellation, or decision.
- Multiple servers share one database safely: workers claim due rows with
  `SELECT ... FOR UPDATE SKIP LOCKED` and a short lease (`claimed_until`).
- Before calling `mail.Sender.Send`, the worker persists a deterministic `message_id` per
  `(delivery_id, user_id)` in `notification_sent`. If a server stops between sending and marking
  the row sent, the retry reuses the exact same `mail.Message.ID`.
- A delivery shows its in-app message once to each account (unique `(delivery_id, user_id)` in
  `notifications`), so an email that is tried again never brings back a message that was read.
- Without `SERENEHR_SMTP_ADDR`, in-app notifications still work and email delivery is skipped
  without errors.

## Email privacy and language

- `mail.Message.Subject`, `Title`, and `Quote` are left completely empty. `mail.Sender` derives the
  subject strictly from the translated `Text` phrase, with no person names, field names, approver
  notes, pay, medical, or review text anywhere in headers or body.
- Reader language is stored in `notification_preferences.language` (default `'en'`, validated with
  `mail.Known`) and kept in sync when the signed-in user switches language in the web app.

## Reminders, business days and backup-restore safety

- **Pending reminders:** 1st reminder after **3 business days**, then **weekly (every 7 days)**, up
  to **3 reminders** total.
- **Business days:** Computed via `internal/calendar` using each recipient's own work week and
  holidays (falling back to the company week and all-employee holidays when an account has no
  employee record).
- **Smaller first version:** No configurable reminder intervals. Administrators have a single
  company-wide toggle (`company_settings.reminders`, default `true`), and each user has an email
  on/off preference plus language.
- **Backup-restore guard:** Any queued non-reminder email more than 24 hours past `scheduled_for` is
  marked `skipped` without sending. An overdue reminder on an item that is still open sends once
  (never bursting multiple missed reminders) and schedules any next reminder relative to `now`.

## Checks

- Terminated employee whose account can still sign in gets zero emails.
- Whole raw MIME email (including decoded `Subject:`) contains zero user-supplied words.
- Dynamic decider resolution via `approvals.People.Deciders` (stand-in takeover and step advance).
- Edit-recreate on both T3 time-off and E6 change requests sends at most one email, and
  still sends it when the first try failed, also when that try was under way during the edit.
- A read message stays read while its email is tried again.
- Same-transaction rollback leaves zero notifications/deliveries; crash retry reuses identical
  `Message-ID`; `FOR UPDATE SKIP LOCKED` claims each row once.
- Business-day calculation respects recipient's custom work week and holidays via `internal/calendar`.
- Backup-restore >24h stale skip guard for non-reminders and single-send cap for open reminders.
- Cross-user notification access isolation (`404`) and admin-only reminder toggle (`403`).
- In a browser (desktop + phone, dark mode, RTL `he`, axe-core): notification bell, inbox, mark
  read, preferences, and admin reminder toggle.
