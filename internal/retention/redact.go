package retention

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
)

// redacts says whether something of a part stays when names are scrubbed.
func (s *Service) redacts(p Part) bool { return s.action() == Redact && p.Keep }

// clear empties the notes of rows that stay. Each gets what a row without a note has.
func clear(ctx context.Context, tx pgx.Tx, p Part, id int64) error {
	if len(p.Notes) == 0 {
		return nil
	}
	do := "UPDATE " + p.Table + " t SET " + strings.Join(p.Notes, " = DEFAULT, ") + " = DEFAULT WHERE (" + p.Employee + ") = $1 AND (" + notes(p) + ")"
	if p.Where != "" {
		do += " AND " + p.Where
	}
	_, err := tx.Exec(ctx, do, id)
	return err
}

// nameless takes away who somebody was. What is left is a record that says when somebody worked
// here, and that nobody can change anymore.
func nameless(ctx context.Context, tx pgx.Tx, id int64) error {
	batch := &pgx.Batch{}
	// Deleting the record would do this by itself.
	for _, do := range []string{
		"DELETE FROM goal_shares WHERE shared_with = $1",
		"DELETE FROM stand_ins WHERE stand_in_id = $1",
		"DELETE FROM notification_deliveries WHERE about_id = $1",
		"DELETE FROM notifications WHERE about_id = $1",
		"UPDATE job_openings SET lead_id = NULL WHERE lead_id = $1",
		"UPDATE review_people SET writer_id = NULL WHERE writer_id = $1",
		"UPDATE review_people SET kept_for_id = NULL WHERE kept_for_id = $1",
		"UPDATE review_people SET opened_to = NULL WHERE opened_to = $1",
		"UPDATE review_papers SET writer_id = NULL WHERE writer_id = $1",
		"UPDATE review_ended SET writer_id = NULL WHERE writer_id = $1",
	} {
		batch.Queue(do, id)
	}
	batch.Queue("UPDATE employees SET first_name = $2, last_name = '', middle_name = NULL, preferred_name = NULL, employee_number = NULL, redacted_at = now(), changed_at = now() WHERE id = $1", id, fields.Redacted)
	return tx.SendBatch(ctx, batch).Close()
}
