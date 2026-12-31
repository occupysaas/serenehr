# N1: Notifications and email — Implementation Plan

Branch: `n1-notifications` (`Closes #27`).

- [x] **Step 1: Migration (`internal/store/migrations/0015_notifications.sql`).**
  Add `company_settings.reminders`, `notification_preferences` (with `log_change` trigger),
  `notifications`, `notification_deliveries`, and `notification_sent`. Update `internal/audit`
  subject/column maps for `notification_preferences` and `reminders`.
- [x] **Step 2: Core package (`internal/notifications/`).**
  Implement transactional hooks (`OnApprovalStarted`, `OnReplaced`, `OnApprovalCancelled`,
  `OnDecisionStep`, `ScheduleDeadline`), `internal/calendar` business-day calculation, dynamic
  `approvals.People.Deciders` send-time resolution, active-employment filter, `FOR UPDATE SKIP
  LOCKED` multi-server worker with deterministic `mail.Message.ID` and >24h backup-restore guard,
  and HTTP handlers (`/api/serenehr/1/notifications*`, `/notification-preferences`,
  `/notification-settings`).
- [x] **Step 3: Wire T3, E6, server and main.**
  Call the transactional hooks inside `internal/timeoff` and `internal/requests`; register routes
  in `internal/server/server.go`; pass `mail.Sender` and start the worker in `cmd/serenehr/main.go`.
- [x] **Step 4: API contract and locales.**
  Add routes and schemas to `api/own.json`, run `npm run generate` in `api/`, and add all email and
  UI strings to `web/src/locales/{en,de,fr,he,pt-BR}.json`.
- [x] **Step 5: Web UI (`web/src/notifications/`).**
  Add bell icon to `AppIcon.vue`, header bell + unread badge in `App.vue`, `/notifications` route
  and `NotificationsPage.vue` (inbox, mark read / mark all read, email preference, admin reminders
  toggle), and persist language changes from `useLocaleStore`.
- [x] **Step 6: Tests and documents.**
  Write comprehensive Go + Postgres 18 tests (`internal/notifications/notifications_test.go`) and
  Playwright E2E (`web/e2e/notifications.spec.ts`), update `docs/known-gaps.md` and
  `docs/compat/decisions.md`, and run full Go, web, and browser verification gates.
