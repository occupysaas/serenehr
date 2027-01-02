// Package notifications delivers in-app notifications and privacy-safe emails for
// approvals, decisions, reminders, deadlines, and reviews.
package notifications

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
)

// Notification and delivery kinds.
const (
	KindApprovalWaiting  = "approvalWaiting"
	KindApprovalReminder = "approvalReminder"
	KindRequestApproved  = "requestApproved"
	KindRequestRefused   = "requestRefused"
	KindDeadline         = "deadline"
	KindReviewToWrite    = "reviewToWrite"
	KindReviewDue        = "reviewDue"
	KindReviewOpen       = "reviewOpen"
	KindReviewsLate      = "reviewsLate"
	// The next two are for administrators, about records to delete and who waits for an answer.
	KindRecordsDue        = "recordsDue"
	KindRecordsRequestDue = "recordsRequestDue"
)

const (
	maxReminders  = 3
	retryWindow   = 24 * time.Hour
	staleCutoff   = 24 * time.Hour
	claimLease    = 2 * time.Minute
	pollInterval  = 15 * time.Second
	reminderHour  = 9
	firstWaitDays = 3 // business days
	weeklyDays    = 7 // calendar days
	pageSize      = 50
	beforeEvery   = 5 * time.Minute
)

// sourced are the kinds of which a Source knows whether they are still true.
var sourced = []string{KindReviewToWrite, KindReviewDue, KindReviewOpen, KindReviewsLate, KindRecordsDue, KindRecordsRequestDue}

var retryBackoffs = []time.Duration{
	1 * time.Minute,
	2 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
	1 * time.Hour,
}

func retryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return retryBackoffs[0]
	}
	if attempt-1 >= len(retryBackoffs) {
		return retryBackoffs[len(retryBackoffs)-1]
	}
	return retryBackoffs[attempt-1]
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand only fails if the OS CSPRNG is broken.
		panic(err)
	}
	return hex.EncodeToString(b)
}

// safeMailError returns an error summary guaranteed to contain no recipient email address.
func safeMailError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, mail.ErrRefused):
		return "mail refused"
	case errors.Is(err, mail.ErrLater):
		return "mail server busy"
	case errors.Is(err, mail.ErrUnsure):
		return "mail delivery unsure"
	case errors.Is(err, context.DeadlineExceeded):
		return "mail timeout"
	case errors.Is(err, context.Canceled):
		return "mail canceled"
	default:
		return "mail delivery failed"
	}
}

// Service handles notification API routes and background delivery.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
	Mail    *mail.Sender
	Site    string
	// Now returns the current time. Tests inject a deterministic clock.
	Now func() time.Time
	// Sources make messages that depend on the day.
	Sources []Source

	mu    sync.Mutex
	asked time.Time
}

// Source makes messages of some kinds.
type Source interface {
	Kinds() []string
	// Tell makes the messages that are to be sent now. It is asked every few minutes.
	Tell(context.Context) error
	// Still says whether a message is still true. It is asked before the message is shown and
	// before each try of its email.
	Still(context.Context, Message) (bool, error)
}

// Message is one of a Source, for one account. What it is about is only for its link and for
// Still, and never in its words.
type Message struct {
	Kind, User string
	// Round is the round of reviews, or the request for records, and About an employee.
	Round, About int64
	// Due is the date that it is about, and Days how many days before it.
	Due  string
	Days int
	Link string
}

// entityKind is what Message.Round is the number of.
func (m *Message) entityKind() string {
	switch m.Kind {
	case KindRecordsDue:
		return "records"
	case KindRecordsRequestDue:
		return "recordRequest"
	}
	return "reviewRound"
}

// Add writes messages into the outbox, to be sent from a time on. The zero time is now.
func Add(ctx context.Context, tx pgx.Tx, all []Message, from time.Time) error {
	if len(all) == 0 {
		return nil
	}
	var at *time.Time
	if !from.IsZero() {
		at = &from
	}
	batch := &pgx.Batch{}
	for _, m := range all {
		batch.Queue(`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, about_id, user_id, due_at, reminder_num, link, scheduled_for, message_token)
			VALUES ($1, $10, $2, nullif($3::bigint, 0), $4::text::uuid, nullif($5, '')::date, $6, $7, coalesce($8, now()), $9)`, m.Kind, m.Round, m.About, m.User, m.Due, m.Days, m.Link, at, randomHex(16), m.entityKind())
	}
	return tx.SendBatch(ctx, batch).Close()
}

// before asks for new messages, unless it did so just now.
func (s *Service) before(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.now(); now.Sub(s.asked) < beforeEvery {
		return
	} else {
		s.asked = now
	}
	// The other messages don't depend on them.
	for _, source := range s.Sources {
		if err := source.Tell(ctx); err != nil && ctx.Err() == nil {
			slog.Error("messages weren't made", "kinds", source.Kinds(), "error", err)
		}
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) zone() *time.Location {
	if s.Company != nil && s.Company.Zone != nil {
		return s.Company.Zone
	}
	return time.UTC
}

// Routes registers the notification endpoints.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/notifications", as(s.list))
	mux.HandleFunc("POST "+auth.Path+"/notifications/{id}/read", as(s.markRead))
	mux.HandleFunc("POST "+auth.Path+"/notifications/read-all", as(s.markAllRead))
	mux.HandleFunc("GET "+auth.Path+"/notification-preferences", as(s.getPreferences))
	mux.HandleFunc("PUT "+auth.Path+"/notification-preferences", as(s.setPreferences))
	mux.HandleFunc("GET "+auth.Path+"/notification-settings", as(s.getSettings))
	mux.HandleFunc("PUT "+auth.Path+"/notification-settings", as(s.setSettings))
}

// OnApprovalStarted enqueues an approvalWaiting notification and email delivery in tx.
func OnApprovalStarted(ctx context.Context, tx pgx.Tx, approvalID int64, entityKind string, entityID int64, link, today string) error {
	var deliveryID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, approval_step, link, message_token)
		 VALUES ($1, $2, $3, $4, 0, $5, $6)
		 RETURNING id`,
		KindApprovalWaiting, entityKind, entityID, approvalID, link, randomHex(16)).Scan(&deliveryID); err != nil {
		return err
	}
	return notifyCurrentDeciders(ctx, tx, deliveryID, approvalID, KindApprovalWaiting, entityKind, entityID, link, today)
}

// OnReplaced handles edit-recreate strictly inside tx (never taking a second connection).
//
// Per-person deduplication via notification_sent solves all three edit cases:
//   - A decider who already decided on oldApprovalID (or was not yet notified) receives an email
//     for newApprovalID.
//   - While oldApprovalID's delivery is still pending or mid-flight, cancelling it clears its
//     claim_token and copies its recipients to newApprovalID, preventing duplicates.
//   - A recipient without sent_at is copied as unsent: the last try failed, or a worker is sending
//     right now. The new delivery waits for that worker's claim to run out. By then
//     sendEmailToUser can tell from the shared message_id whether the email went out.
//   - Reminder count is carried forward on step 0 without copying sent/past reminders, so edits
//     after the third reminder never send a fourth.
func OnReplaced(ctx context.Context, tx pgx.Tx, oldApprovalID, newApprovalID int64, entityKind string, newEntityID int64, link, today string) error {
	var oldStep int
	if err := tx.QueryRow(ctx, `SELECT step FROM approvals WHERE id = $1`, oldApprovalID).Scan(&oldStep); err != nil {
		return err
	}

	var carriedReminders int
	var pendingReminderNum int
	var pendingReminderAt time.Time
	hasPendingReminder := false
	var sendingUntil *time.Time
	if oldStep == 0 {
		// A delivery that was never tried may itself be waiting for a worker (two edits in a row),
		// so its own time counts too. FOR UPDATE keeps a worker from claiming it meanwhile.
		err := tx.QueryRow(ctx,
			`SELECT greatest(claimed_until, CASE WHEN attempts = 0 THEN scheduled_for END)
			 FROM notification_deliveries
			 WHERE approval_id = $1 AND approval_step = 0 AND kind = $2 AND status = 'pending'
			 ORDER BY id DESC LIMIT 1
			 FOR UPDATE`, oldApprovalID, KindApprovalWaiting).Scan(&sendingUntil)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT greatest(
				coalesce((SELECT max(reminder_num) FROM notification_deliveries
				          WHERE approval_id = $1 AND approval_step = 0 AND kind = $2
				            AND (status = 'sent' OR (status = 'skipped' AND last_error = 'no mail server'))), 0),
				coalesce((SELECT max(reminder_num) FROM notification_deliveries
				          WHERE approval_id = $1 AND approval_step = 0 AND kind = $3), 0)
			)`, oldApprovalID, KindApprovalReminder, KindApprovalWaiting).Scan(&carriedReminders); err != nil {
			return err
		}
		err = tx.QueryRow(ctx,
			`SELECT reminder_num, scheduled_for FROM notification_deliveries
			 WHERE approval_id = $1 AND approval_step = 0 AND kind = $2 AND status = 'pending'
			   AND reminder_num > $3 AND reminder_num <= $4
			 ORDER BY id DESC LIMIT 1`,
			oldApprovalID, KindApprovalReminder, carriedReminders, maxReminders).Scan(&pendingReminderNum, &pendingReminderAt)
		if err == nil {
			hasPendingReminder = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE notification_deliveries SET status = 'superseded', claimed_until = NULL, claim_token = NULL
		 WHERE approval_id = $1 AND status = 'pending'`, oldApprovalID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE notifications SET read_at = now()
		 WHERE approval_id = $1 AND read_at IS NULL`, oldApprovalID); err != nil {
		return err
	}

	var newDeliveryID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, reminder_num, approval_step, link, message_token, scheduled_for)
		 VALUES ($1, $2, $3, $4, $5, 0, $6, $7, greatest(now(), $8))
		 RETURNING id`,
		KindApprovalWaiting, entityKind, newEntityID, newApprovalID, carriedReminders, link, randomHex(16), sendingUntil).Scan(&newDeliveryID); err != nil {
		return err
	}

	if oldStep == 0 {
		// Copy recipients who have not yet decided on oldApprovalID so they do not get a duplicate
		// email, while new deciders and anyone who already decided do.
		if _, err := tx.Exec(ctx,
			`INSERT INTO notification_sent (delivery_id, user_id, message_id, sent_at)
			 SELECT DISTINCT ON (ns.user_id) $1, ns.user_id, ns.message_id, ns.sent_at
			 FROM notification_sent ns
			 JOIN notification_deliveries nd ON nd.id = ns.delivery_id
			 WHERE nd.approval_id = $2
			   AND nd.kind = $3
			   AND nd.approval_step = 0
			   AND NOT ns.refused
			   AND NOT EXISTS (
			       SELECT FROM approval_decisions ad
			       WHERE ad.approval_id = $2 AND ad.user_id = ns.user_id
			   )
			 ORDER BY ns.user_id, ns.sent_at DESC NULLS LAST
			 ON CONFLICT (delivery_id, user_id) DO NOTHING`,
			newDeliveryID, oldApprovalID, KindApprovalWaiting); err != nil {
			return err
		}
		if hasPendingReminder {
			if _, err := tx.Exec(ctx,
				`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, reminder_num, approval_step, link, scheduled_for, message_token)
				 VALUES ($1, $2, $3, $4, $5, 0, $6, $7, $8)`,
				KindApprovalReminder, entityKind, newEntityID, newApprovalID, pendingReminderNum, link, pendingReminderAt, randomHex(16)); err != nil {
				return err
			}
		}
	}

	return notifyCurrentDeciders(ctx, tx, newDeliveryID, newApprovalID, KindApprovalWaiting, entityKind, newEntityID, link, today)
}

// OnApprovalCancelled supersedes pending deliveries and marks waiting in-app items read.
func OnApprovalCancelled(ctx context.Context, tx pgx.Tx, approvalID int64) error {
	if _, err := tx.Exec(ctx,
		`UPDATE notification_deliveries SET status = 'superseded', claimed_until = NULL, claim_token = NULL
		 WHERE approval_id = $1 AND status = 'pending'`, approvalID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx,
		`UPDATE notifications SET read_at = now()
		 WHERE approval_id = $1 AND read_at IS NULL`, approvalID)
	return err
}

// OnDecisionStep runs in the same transaction as approvals.Decide.
//   - On Approved or Refused: supersedes pending approval deliveries and notifies the requester
//     (in-app + email, never passing any approver note).
//   - On Pending: if the approval moved to a new step, supersedes previous step deliveries and
//     notifies the new step's deciders.
func OnDecisionStep(ctx context.Context, tx pgx.Tx, approvalID int64, entityKind string, entityID int64, state approvals.State, employeeID int64, requesterLink, approverLink, today string) error {
	if state == approvals.Pending {
		var step int
		if err := tx.QueryRow(ctx, `SELECT step FROM approvals WHERE id = $1`, approvalID).Scan(&step); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT FROM notification_deliveries
				WHERE approval_id = $1 AND kind = $2 AND approval_step = $3
			)`, approvalID, KindApprovalWaiting, step).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`UPDATE notification_deliveries SET status = 'superseded', claimed_until = NULL, claim_token = NULL
			 WHERE approval_id = $1 AND status = 'pending'`, approvalID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE notifications SET read_at = now()
			 WHERE approval_id = $1 AND read_at IS NULL`, approvalID); err != nil {
			return err
		}
		var deliveryID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, approval_step, link, message_token)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 RETURNING id`,
			KindApprovalWaiting, entityKind, entityID, approvalID, step, approverLink, randomHex(16)).Scan(&deliveryID); err != nil {
			return err
		}
		return notifyCurrentDeciders(ctx, tx, deliveryID, approvalID, KindApprovalWaiting, entityKind, entityID, approverLink, today)
	}

	// Final decision: Approved or Refused.
	if err := OnApprovalCancelled(ctx, tx, approvalID); err != nil {
		return err
	}
	kind := KindRequestRefused
	if state == approvals.Approved {
		kind = KindRequestApproved
	}
	recipients, err := requesterAccounts(ctx, tx, approvalID, employeeID)
	if err != nil {
		return err
	}
	for _, uid := range recipients {
		if _, err := tx.Exec(ctx,
			`INSERT INTO notifications (user_id, kind, entity_kind, entity_id, approval_id, link)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			uid, kind, entityKind, entityID, approvalID, requesterLink); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, user_id, link, message_token)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			kind, entityKind, entityID, approvalID, uid, requesterLink, randomHex(16)); err != nil {
			return err
		}
	}
	return nil
}

// ScheduleDeadline schedules deadline reminders (7d before, 2d before, and on dueDate at 09:00
// in zone) for future items such as O1 checklists. Reviews have their own, because their writers change.
func ScheduleDeadline(ctx context.Context, tx pgx.Tx, userID, entityKind string, entityID int64, dueDate, link string, zone *time.Location, now time.Time) error {
	if zone == nil {
		zone = time.UTC
	}
	due, err := time.ParseInLocation(time.DateOnly, dueDate, zone)
	if err != nil {
		return err
	}
	for _, before := range []int{7, 2, 0} {
		at := due.AddDate(0, 0, -before).Add(reminderHour * time.Hour)
		if at.Before(now) {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, user_id, link, due_at, scheduled_for, message_token)
			 VALUES ($1, $2, $3, $4, $5, $6::text::date, $7, $8)`,
			KindDeadline, entityKind, entityID, userID, link, dueDate, at, randomHex(16)); err != nil {
			return err
		}
	}
	return nil
}

// CancelForEntity supersedes pending deliveries for an entity (e.g. completed checklist/review).
func CancelForEntity(ctx context.Context, tx pgx.Tx, entityKind string, entityID int64) error {
	_, err := tx.Exec(ctx,
		`UPDATE notification_deliveries SET status = 'superseded', claimed_until = NULL, claim_token = NULL
		 WHERE entity_kind = $1 AND entity_id = $2 AND status = 'pending'`,
		entityKind, entityID)
	return err
}

func requesterAccounts(ctx context.Context, db approvals.DB, approvalID, employeeID int64) ([]string, error) {
	var all []string
	var askedBy, empUser string
	if err := db.QueryRow(ctx,
		`SELECT coalesce(replace(asked_by::text, '-', ''), '') FROM approvals WHERE id = $1`,
		approvalID).Scan(&askedBy); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err := db.QueryRow(ctx,
		`SELECT coalesce(replace(user_id::text, '-', ''), '') FROM employees WHERE id = $1`,
		employeeID).Scan(&empUser); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	for _, uid := range []string{askedBy, empUser} {
		if uid != "" && !slices.Contains(all, uid) {
			all = append(all, uid)
		}
	}
	return all, nil
}

func notifyCurrentDeciders(ctx context.Context, tx pgx.Tx, deliveryID, approvalID int64, kind, entityKind string, entityID int64, link, today string) error {
	reqs, err := approvals.Load(ctx, tx, []int64{approvalID})
	if err != nil || len(reqs) == 0 || reqs[0].State != approvals.Pending {
		return err
	}
	people, err := approvals.LoadPeople(ctx, tx, today)
	if err != nil {
		return err
	}
	for _, uid := range people.Deciders(reqs[0]) {
		if err := insertInApp(ctx, tx, deliveryID, uid, kind, entityKind, entityID, &approvalID, link, nil); err != nil {
			return err
		}
	}
	return nil
}

// database is a transaction or the pool.
type database interface {
	approvals.DB
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// insertInApp shows userID the message of one delivery. It does nothing when that delivery has
// already shown it, also if it was read since, so an email that is tried again never brings it back.
func insertInApp(ctx context.Context, db database, deliveryID int64, userID, kind, entityKind string, entityID int64, approvalID *int64, link string, dueAt *string) error {
	// An unread message about the same approval is enough. It now belongs to this delivery.
	if approvalID != nil && (kind == KindApprovalWaiting || kind == KindApprovalReminder) {
		tag, err := db.Exec(ctx,
			`UPDATE notifications SET delivery_id = $4
			 WHERE user_id = $1 AND approval_id = $2 AND kind = $3 AND read_at IS NULL`,
			userID, *approvalID, kind, deliveryID)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
	}
	_, err := db.Exec(ctx,
		`INSERT INTO notifications (delivery_id, user_id, kind, entity_kind, entity_id, approval_id, link, due_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8::text::date)
		 ON CONFLICT (delivery_id, user_id) DO NOTHING`,
		deliveryID, userID, kind, entityKind, entityID, approvalID, link, dueAt)
	return err
}

// Run processes due notifications and email deliveries until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if _, err := s.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("notification worker pass failed", "error", safeMailError(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type delivery struct {
	id             int64
	kind           string
	entityKind     string
	entityID       int64
	approvalID     *int64
	userID         string
	reminderNum    int
	approvalStep   int
	link           string
	dueAt          *string
	aboutID        int64
	messageToken   string
	scheduledFor   time.Time
	firstAttemptAt time.Time
	claimToken     string
	attempts       int
}

type plannedReminder struct {
	approvalID  int64
	entityKind  string
	entityID    int64
	reminderNum int
	step        int
	link        string
	at          time.Time
}

// ProcessOnce claims and processes due deliveries one at a time until none remain due.
// Returns how many deliveries were claimed and handled.
func (s *Service) ProcessOnce(ctx context.Context) (int, error) {
	s.before(ctx)
	handled := 0
	for ctx.Err() == nil {
		now := s.now()
		d, err := s.claimOne(ctx, now)
		if err != nil {
			return handled, err
		}
		if d == nil {
			return handled, nil
		}
		handled++
		if err := s.handleDelivery(ctx, *d, now); err != nil && ctx.Err() == nil {
			slog.Warn("notification delivery error", "delivery_id", d.id, "kind", d.kind, "error", safeMailError(err))
		}
	}
	return handled, ctx.Err()
}

// claimOne claims a single due pending delivery with FOR UPDATE SKIP LOCKED and a unique
// claim_token so slow mail servers cannot cause two workers to send the same email.
func (s *Service) claimOne(ctx context.Context, now time.Time) (*delivery, error) {
	token := randomHex(16)
	var out *delivery
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var d delivery
		var firstAttempt *time.Time
		err := tx.QueryRow(ctx,
			`SELECT id, kind, entity_kind, entity_id, approval_id,
			        coalesce(replace(user_id::text, '-', ''), ''),
			        reminder_num, approval_step, link, due_at::text, coalesce(about_id, 0), message_token,
			        scheduled_for, first_attempt_at, attempts
			 FROM notification_deliveries
			 WHERE status = 'pending'
			   AND scheduled_for <= $1
			   AND (claimed_until IS NULL OR claimed_until <= $1)
			 ORDER BY scheduled_for, id
			 FOR UPDATE SKIP LOCKED
			 LIMIT 1`, now).Scan(
			&d.id, &d.kind, &d.entityKind, &d.entityID, &d.approvalID,
			&d.userID, &d.reminderNum, &d.approvalStep, &d.link, &d.dueAt, &d.aboutID, &d.messageToken,
			&d.scheduledFor, &firstAttempt, &d.attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.messageToken == "" {
			d.messageToken = randomHex(16)
		}
		if firstAttempt == nil {
			d.firstAttemptAt = now
		} else {
			d.firstAttemptAt = *firstAttempt
		}
		d.claimToken = token
		_, err = tx.Exec(ctx,
			`UPDATE notification_deliveries
			 SET claimed_until = $2, claim_token = $3,
			     first_attempt_at = coalesce(first_attempt_at, $4),
			     message_token = CASE WHEN message_token = '' THEN $5 ELSE message_token END
			 WHERE id = $1`,
			d.id, now.Add(claimLease), token, d.firstAttemptAt, d.messageToken)
		if err != nil {
			return err
		}
		out = &d
		return nil
	})
	return out, err
}

// renewClaim extends the lease before sending to a recipient and reports whether this worker
// still owns the pending delivery.
func (s *Service) renewClaim(ctx context.Context, id int64, token string, now time.Time) (bool, error) {
	tag, err := s.DB.Exec(ctx,
		`UPDATE notification_deliveries
		 SET claimed_until = $3
		 WHERE id = $1 AND status = 'pending' AND claim_token = $2`,
		id, token, now.Add(claimLease))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Service) handleDelivery(ctx context.Context, d delivery, now time.Time) error {
	today := now.In(s.zone()).Format(time.DateOnly)

	// Whoever made it says whether the message is still true, however late it is.
	about := slices.Contains(sourced, d.kind)
	if about {
		m := Message{Kind: d.kind, User: d.userID, Round: d.entityID, About: d.aboutID, Days: d.reminderNum, Link: d.link}
		if d.dueAt != nil {
			m.Due = *d.dueAt
		}
		still := false
		for _, source := range s.Sources {
			if slices.Contains(source.Kinds(), d.kind) {
				var err error
				if still, err = source.Still(ctx, m); err != nil {
					return err
				}
			}
		}
		if !still {
			return s.finishDelivery(ctx, d, "superseded", "", nil, nil)
		}
	}

	// Backup-restore guard: skip first-attempt non-reminder emails more than 1 day late.
	// If a stale approvalWaiting belongs to an approval that is STILL open, schedule its
	// next reminder (relative to now) in the same transaction so it is never abandoned.
	if !about && d.kind != KindApprovalReminder && d.attempts == 0 && now.Sub(d.scheduledFor) > staleCutoff {
		var next *plannedReminder
		if d.kind == KindApprovalWaiting && d.approvalID != nil {
			reqs, err := approvals.Load(ctx, s.DB, []int64{*d.approvalID})
			if err != nil {
				return err
			}
			if len(reqs) > 0 && reqs[0].State == approvals.Pending && d.reminderNum+1 <= maxReminders {
				people, err := approvals.LoadPeople(ctx, s.DB, today)
				if err != nil {
					return err
				}
				next, err = s.planNextReminder(ctx, d, reqs[0], people.Deciders(reqs[0]), d.reminderNum+1, now, today)
				if err != nil {
					return err
				}
			}
		}
		return s.finishDelivery(ctx, d, "skipped", "stale", nil, next)
	}

	var recipients []string
	var activeApproval *approvals.Request

	if d.kind == KindApprovalWaiting || d.kind == KindApprovalReminder {
		if d.approvalID == nil {
			return s.finishDelivery(ctx, d, "superseded", "", nil, nil)
		}
		reqs, err := approvals.Load(ctx, s.DB, []int64{*d.approvalID})
		if err != nil {
			return err
		}
		if len(reqs) == 0 || reqs[0].State != approvals.Pending {
			return s.finishDelivery(ctx, d, "superseded", "", nil, nil)
		}
		activeApproval = reqs[0]
		if d.kind == KindApprovalReminder {
			var remindersOn bool
			if err := s.DB.QueryRow(ctx, `SELECT reminders FROM company_settings`).Scan(&remindersOn); err != nil {
				return err
			}
			if !remindersOn {
				return s.finishDelivery(ctx, d, "skipped", "reminders disabled", nil, nil)
			}
		}
		// Resolve recipients dynamically at send time via approvals.People.Deciders!
		people, err := approvals.LoadPeople(ctx, s.DB, today)
		if err != nil {
			return err
		}
		recipients = people.Deciders(activeApproval)
		for _, uid := range recipients {
			// Without it, the delivery is tried again when its claim is over.
			if err := insertInApp(ctx, s.DB, d.id, uid, d.kind, d.entityKind, d.entityID, d.approvalID, d.link, d.dueAt); err != nil {
				return err
			}
		}
	} else {
		if d.userID != "" {
			recipients = []string{d.userID}
		}
		if (d.kind == KindDeadline || about) && d.userID != "" {
			if err := insertInApp(ctx, s.DB, d.id, d.userID, d.kind, d.entityKind, d.entityID, nil, d.link, d.dueAt); err != nil {
				return err
			}
		}
	}

	// Without a mail server, mark skipped (honest) while still planning reminders for in-app items.
	if s.Mail == nil {
		var next *plannedReminder
		if activeApproval != nil && (d.kind == KindApprovalWaiting || d.kind == KindApprovalReminder) && d.reminderNum+1 <= maxReminders {
			var err error
			next, err = s.planNextReminder(ctx, d, activeApproval, recipients, d.reminderNum+1, now, today)
			if err != nil {
				return err
			}
		}
		return s.finishDelivery(ctx, d, "skipped", "no mail server", nil, next)
	}

	var retryableErr, permanentErr error
	sentCount, refusedCount := 0, 0
	for _, uid := range recipients {
		// Renew claim lease before each recipient send; stop immediately if claim was lost
		// or the delivery was superseded while we were working.
		owned, err := s.renewClaim(ctx, d.id, d.claimToken, s.now())
		if err != nil {
			return err
		}
		if !owned {
			return nil
		}
		sent, err := s.sendEmailToUser(ctx, d, uid, today, s.now())
		if err != nil {
			if errors.Is(err, mail.ErrRefused) {
				refusedCount++
				permanentErr = errors.Join(permanentErr, err)
				slog.Warn("notification email refused", "delivery_id", d.id, "kind", d.kind, "error", safeMailError(err))
			} else {
				retryableErr = errors.Join(retryableErr, err)
			}
		} else if sent {
			sentCount++
		}
	}

	attemptNow := s.now()
	if retryableErr != nil {
		attempts := d.attempts + 1
		safeErr := safeMailError(retryableErr)
		slog.Warn("notification email delivery failed", "delivery_id", d.id, "kind", d.kind, "attempts", attempts, "error", safeErr)
		if attemptNow.Sub(d.firstAttemptAt) >= retryWindow {
			slog.Error("notification email delivery gave up after 24h", "delivery_id", d.id, "kind", d.kind, "attempts", attempts, "error", safeErr)
			var next *plannedReminder
			if activeApproval != nil && (d.kind == KindApprovalWaiting || d.kind == KindApprovalReminder) && d.reminderNum+1 <= maxReminders {
				var err error
				next, err = s.planNextReminder(ctx, d, activeApproval, recipients, d.reminderNum+1, attemptNow, today)
				if err != nil {
					return err
				}
			}
			return s.finishDelivery(ctx, d, "failed", safeErr, nil, next)
		}
		nextTry := attemptNow.Add(retryDelay(attempts))
		_, err := s.DB.Exec(ctx,
			`UPDATE notification_deliveries
			 SET attempts = $3, last_error = $4, scheduled_for = $5, claimed_until = NULL, claim_token = NULL
			 WHERE id = $1 AND status = 'pending' AND claim_token = $2`,
			d.id, d.claimToken, attempts, safeErr, nextTry)
		return err
	}

	var next *plannedReminder
	if activeApproval != nil && (d.kind == KindApprovalWaiting || d.kind == KindApprovalReminder) && d.reminderNum+1 <= maxReminders {
		var err error
		next, err = s.planNextReminder(ctx, d, activeApproval, recipients, d.reminderNum+1, attemptNow, today)
		if err != nil {
			return err
		}
	}

	if permanentErr != nil && sentCount == 0 && refusedCount > 0 {
		return s.finishDelivery(ctx, d, "failed", safeMailError(permanentErr), nil, next)
	}
	return s.finishDelivery(ctx, d, "sent", safeMailError(permanentErr), &attemptNow, next)
}

// finishDelivery atomically transitions the delivery out of pending (only if claim_token still
// matches) and inserts the next reminder in the same transaction so a crash in between can never
// drop reminders or double-schedule after losing a claim.
func (s *Service) finishDelivery(ctx context.Context, d delivery, status, lastErr string, sentAt *time.Time, next *plannedReminder) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE notification_deliveries
			 SET status = $3, sent_at = coalesce($4, sent_at), last_error = $5,
			     claimed_until = NULL, claim_token = NULL
			 WHERE id = $1 AND status = 'pending' AND claim_token = $2`,
			d.id, d.claimToken, status, sentAt, lastErr)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if next == nil {
			return nil
		}
		var pendingExists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT FROM notification_deliveries
				WHERE approval_id = $1 AND kind = $2 AND status = 'pending'
			)`, next.approvalID, KindApprovalReminder).Scan(&pendingExists); err != nil || pendingExists {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, reminder_num, approval_step, link, scheduled_for, message_token)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			KindApprovalReminder, next.entityKind, next.entityID, next.approvalID, next.reminderNum, next.step, next.link, next.at, randomHex(16))
		return err
	})
}

// sendEmailToUser sends one privacy-safe email to uid if eligible (active account, active
// employment if linked to an employee, and email preference enabled).
// Returns (sent, err); permanent ErrRefused marks the recipient refused so retries skip them.
func (s *Service) sendEmailToUser(ctx context.Context, d delivery, uid, today string, now time.Time) (bool, error) {
	info, ok, err := s.eligibleRecipient(ctx, uid, today)
	if err != nil || !ok {
		return false, err
	}

	// Persist random per-delivery Message-ID BEFORE SMTP send so crash retries reuse
	// mail.Message.ID and backup restores never collide with earlier emails. After an edit the
	// replaced delivery has a row with the same Message-ID, and its worker may have sent it.
	msgID := fmt.Sprintf("n1-%s-%s", d.messageToken, uid)
	var alreadySent *time.Time
	var alreadyRefused bool
	if err := s.DB.QueryRow(ctx,
		`INSERT INTO notification_sent (delivery_id, user_id, message_id)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (delivery_id, user_id) DO UPDATE SET message_id = notification_sent.message_id
		 RETURNING message_id,
		           coalesce(sent_at, (SELECT max(s.sent_at) FROM notification_sent s
		                              WHERE s.message_id = notification_sent.message_id)),
		           refused`,
		d.id, uid, msgID).Scan(&msgID, &alreadySent, &alreadyRefused); err != nil {
		return false, err
	}
	if alreadySent != nil {
		return true, nil
	}
	if alreadyRefused {
		return false, nil
	}

	link := ""
	if s.Site != "" {
		link = s.Site + d.link
	}
	// Subject, Title, and Quote are intentionally empty: zero user-supplied words in emails.
	msg := mail.Message{
		To:       info.email,
		Language: info.language,
		Text:     mail.Phrase{Key: phraseKey(d.kind)},
		Link:     link,
		Button:   mail.Phrase{Key: "email.open"},
		ID:       msgID,
	}
	if err := s.Mail.Send(ctx, msg); err != nil {
		if errors.Is(err, mail.ErrRefused) {
			_, _ = s.DB.Exec(ctx,
				`UPDATE notification_sent SET refused = true WHERE delivery_id = $1 AND user_id = $2`,
				d.id, uid)
		}
		return false, err
	}
	_, err = s.DB.Exec(ctx,
		`UPDATE notification_sent SET sent_at = $3 WHERE delivery_id = $1 AND user_id = $2`,
		d.id, uid, now)
	return err == nil, err
}

type recipientInfo struct {
	email    string
	language string
	employee int64
}

// eligibleRecipient checks that uid is active, opted into email, and — if linked to an employee —
// currently employed (status == 'Active'). Terminated employees receive zero emails.
func (s *Service) eligibleRecipient(ctx context.Context, uid, today string) (recipientInfo, bool, error) {
	var info recipientInfo
	var active, emailPref bool
	err := s.DB.QueryRow(ctx,
		`SELECT u.email, u.active,
		        coalesce(p.email, true),
		        coalesce(p.language, 'en')
		 FROM users u
		 LEFT JOIN notification_preferences p ON p.user_id = u.id
		 WHERE u.id = $1`, uid).Scan(&info.email, &active, &emailPref, &info.language)
	if errors.Is(err, pgx.ErrNoRows) {
		return info, false, nil
	}
	if err != nil {
		return info, false, err
	}
	if !active || !emailPref || info.email == "" {
		return info, false, nil
	}
	// Check active employment if the account belongs to an employee.
	var empID int64
	var working bool
	err = s.DB.QueryRow(ctx,
		"SELECT e.id, "+fields.Find("status").Select()+" = 'Active' FROM "+fields.From+" WHERE e.user_id = $2",
		today, uid).Scan(&empID, &working)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return info, false, err
	}
	if err == nil {
		info.employee = empID
		if !working {
			return info, false, nil
		}
	}
	if !mail.Known(info.language) {
		info.language = "en"
	}
	return info, true, nil
}

func phraseKey(kind string) string {
	switch kind {
	case KindApprovalWaiting:
		return "email.approvalWaiting"
	case KindApprovalReminder:
		return "email.approvalReminder"
	case KindRequestApproved:
		return "email.requestApproved"
	case KindRequestRefused:
		return "email.requestRefused"
	case KindDeadline:
		return "email.deadline"
	case KindReviewToWrite:
		return "email.reviewToWrite"
	case KindReviewDue:
		return "email.reviewDue"
	case KindReviewOpen:
		return "email.reviewOpen"
	case KindReviewsLate:
		return "email.reviewsLate"
	case KindRecordsDue:
		return "email.recordsDue"
	case KindRecordsRequestDue:
		return "email.recordsRequestDue"
	default:
		return "email.approvalWaiting"
	}
}

func (s *Service) planNextReminder(ctx context.Context, d delivery, req *approvals.Request, recipients []string, nextNum int, now time.Time, today string) (*plannedReminder, error) {
	if nextNum > maxReminders {
		return nil, nil
	}
	var remindersOn bool
	if err := s.DB.QueryRow(ctx, `SELECT reminders FROM company_settings`).Scan(&remindersOn); err != nil {
		return nil, err
	}
	if !remindersOn {
		return nil, nil
	}
	var pendingExists bool
	if err := s.DB.QueryRow(ctx,
		`SELECT EXISTS (
			SELECT FROM notification_deliveries
			WHERE approval_id = $1 AND kind = $2 AND status = 'pending' AND id <> $3
		)`, req.ID, KindApprovalReminder, d.id).Scan(&pendingExists); err != nil || pendingExists {
		return nil, err
	}

	var at time.Time
	if nextNum == 1 {
		nextDay, err := addBusinessDaysForUsers(ctx, s.DB, recipients, today, firstWaitDays)
		if err != nil {
			return nil, err
		}
		parsed, err := time.ParseInLocation(time.DateOnly, nextDay, s.zone())
		if err != nil {
			return nil, err
		}
		at = parsed.Add(reminderHour * time.Hour)
	} else {
		base := now.In(s.zone())
		at = time.Date(base.Year(), base.Month(), base.Day()+weeklyDays, reminderHour, 0, 0, 0, s.zone())
	}

	return &plannedReminder{
		approvalID:  req.ID,
		entityKind:  d.entityKind,
		entityID:    d.entityID,
		reminderNum: nextNum,
		step:        req.Step,
		link:        d.link,
		at:          at,
	}, nil
}

// addBusinessDaysForUsers computes the nth business day after fromDate using internal/calendar
// with each recipient's own work week and holidays (earliest among recipients).
func addBusinessDaysForUsers(ctx context.Context, db *pgxpool.Pool, userIDs []string, fromDate string, n int) (string, error) {
	if len(userIDs) == 0 {
		return AddBusinessDays(ctx, db, 0, fromDate, n, fromDate)
	}
	rows, err := db.Query(ctx,
		`SELECT replace(u.id::text, '-', ''), coalesce(e.id, 0)
		 FROM users u LEFT JOIN employees e ON e.user_id = u.id
		 WHERE u.id = ANY($1::text[]::uuid[])`, userIDs)
	if err != nil {
		return "", err
	}
	empByUser := map[string]int64{}
	var u string
	var emp int64
	if _, err := pgx.ForEachRow(rows, []any{&u, &emp}, func() error {
		empByUser[u] = emp
		return nil
	}); err != nil {
		return "", err
	}
	best := ""
	for _, uid := range userIDs {
		day, err := AddBusinessDays(ctx, db, empByUser[uid], fromDate, n, fromDate)
		if err != nil {
			return "", err
		}
		if best == "" || day < best {
			best = day
		}
	}
	return best, nil
}

// AddBusinessDays returns the date that is n working days after fromDate for employeeID,
// respecting their own work week and applicable holidays via internal/calendar.
// If employeeID == 0, uses the company default week and all-employee holidays.
func AddBusinessDays(ctx context.Context, db *pgxpool.Pool, employeeID int64, fromDate string, n int, today string) (string, error) {
	start, err := time.Parse(time.DateOnly, fromDate)
	if err != nil {
		return "", err
	}
	if n <= 0 {
		return fromDate, nil
	}
	const window = 45
	first := start.AddDate(0, 0, 1).Format(time.DateOnly)
	last := start.AddDate(0, 0, window).Format(time.DateOnly)

	if employeeID != 0 {
		days, err := calendar.Days(ctx, db, employeeID, first, last, today)
		if err != nil {
			return "", err
		}
		count := 0
		for _, day := range days {
			if day.Hours > 0 {
				count++
				if count == n {
					return day.Date, nil
				}
			}
		}
		return start.AddDate(0, 0, n).Format(time.DateOnly), nil
	}

	week, err := calendar.CompanyWeek(ctx, db)
	if err != nil {
		return "", err
	}
	holidays, err := calendar.HolidaysOf(ctx, db, 0, first, last, today)
	if err != nil {
		return "", err
	}
	isHoliday := func(d string) bool {
		for _, h := range holidays {
			end := h.Start
			if h.End != nil {
				end = *h.End
			}
			if h.Audience.Mode == "ALL_EMPLOYEES" && len(h.Countries) == 0 && d >= h.Start && d <= end {
				return true
			}
		}
		return false
	}
	count := 0
	for i := 1; i <= window; i++ {
		at := start.AddDate(0, 0, i)
		ds := at.Format(time.DateOnly)
		hours := week[(int(at.Weekday())+6)%7]
		if hours > 0 && !isHoliday(ds) {
			count++
			if count == n {
				return ds, nil
			}
		}
	}
	return start.AddDate(0, 0, n).Format(time.DateOnly), nil
}

// ── HTTP Handlers ─────────────────────────────────────────────────────────

type shownItem struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	EntityKind string    `json:"entityKind"`
	Link       string    `json:"link"`
	DueAt      *string   `json:"dueAt"`
	Read       bool      `json:"read"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	q := httpapi.ReadQuery(r)
	cursor := q.Cursor("id")
	if err := q.Err(); err != nil {
		return err
	}
	var before *int64
	if cursor != nil {
		before = &cursor.ID
	}
	rows, err := s.DB.Query(ctx,
		`SELECT id, kind, entity_kind, link, due_at::text, read_at IS NOT NULL, created_at
		 FROM notifications
		 WHERE user_id = $1 AND ($2::bigint IS NULL OR id < $2)
		 ORDER BY id DESC
		 LIMIT $3`, v.User.ID, before, pageSize+1)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (shownItem, error) {
		var id int64
		var item shownItem
		err := row.Scan(&id, &item.Kind, &item.EntityKind, &item.Link, &item.DueAt, &item.Read, &item.CreatedAt)
		item.ID = strconv.FormatInt(id, 10)
		return item, err
	})
	if err != nil {
		return err
	}
	links := map[string]string{}
	if len(items) > pageSize {
		items = items[:pageSize]
		lastID, _ := strconv.ParseInt(items[len(items)-1].ID, 10, 64)
		links["next"] = q.Next(w, r, httpapi.Cursor{Sort: "id", ID: lastID})
	}
	var unread int
	if err := s.DB.QueryRow(ctx,
		`SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`,
		v.User.ID).Scan(&unread); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"results": items,
		"unread":  unread,
		"_links":  links,
	})
	return nil
}

func (s *Service) markRead(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no notification with this id.")
	}
	tag, err := s.DB.Exec(r.Context(),
		`UPDATE notifications SET read_at = coalesce(read_at, now())
		 WHERE id = $1 AND user_id = $2`, id, v.User.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no notification with this id.")
	}
	httpapi.JSON(w, http.StatusOK, struct{}{})
	return nil
}

func (s *Service) markAllRead(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if _, err := s.DB.Exec(r.Context(),
		`UPDATE notifications SET read_at = now() WHERE user_id = $1 AND read_at IS NULL`,
		v.User.ID); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, struct{}{})
	return nil
}

func (s *Service) getPreferences(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	email := true
	var lang *string
	err := s.DB.QueryRow(r.Context(),
		`SELECT email, language FROM notification_preferences WHERE user_id = $1`,
		v.User.ID).Scan(&email, &lang)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"email": email, "language": lang})
	return nil
}

// setPreferences atomically updates only the fields that were sent.
func (s *Service) setPreferences(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Email    *bool   `json:"email"`
		Language *string `json:"language"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Email == nil && body.Language == nil {
		return httpapi.Invalid(map[string]string{"email": "Send email or language."})
	}
	if body.Language != nil && !mail.Known(*body.Language) {
		return httpapi.Invalid(map[string]string{"language": "Choose a language that SereneHR knows."})
	}
	var email bool
	var lang *string
	if err := s.DB.QueryRow(r.Context(),
		`INSERT INTO notification_preferences (user_id, email, language)
		 VALUES ($1, coalesce($2, true), $3)
		 ON CONFLICT (user_id) DO UPDATE SET
		     email = coalesce($2, notification_preferences.email),
		     language = coalesce($3, notification_preferences.language)
		 RETURNING email, language`,
		v.User.ID, body.Email, body.Language).Scan(&email, &lang); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"email": email, "language": lang})
	return nil
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can change notification settings.")
	}
	var reminders bool
	if err := s.DB.QueryRow(r.Context(), `SELECT reminders FROM company_settings`).Scan(&reminders); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"reminders": reminders})
	return nil
}

func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can change notification settings.")
	}
	body, err := httpapi.ReadKnown[struct {
		Reminders *bool `json:"reminders"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Reminders == nil {
		return httpapi.Invalid(map[string]string{"reminders": "Choose whether to send reminders."})
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE company_settings SET reminders = $1`, *body.Reminders); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"reminders": *body.Reminders})
	return nil
}
