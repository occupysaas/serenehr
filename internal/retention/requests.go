package retention

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// requestShown is somebody's request for a copy of their records, or to delete them.
type requestShown struct {
	ID       string `json:"id"`
	Person   string `json:"person"`
	Name     string `json:"name"`
	Copy     bool   `json:"copy"`
	Deletion bool   `json:"deletion"`
	AskedOn  string `json:"askedOn"`
	// AnswerBy is the last day to answer, and MostUntil the one to which it can be moved.
	AnswerBy   string     `json:"answerBy"`
	MostUntil  string     `json:"mostUntil"`
	ExtendedTo string     `json:"extendedTo"`
	Extension  string     `json:"extension"`
	Closed     *time.Time `json:"closed"`
}

// A month that is too short ends on its last day, which is what an interval does.
const (
	answerBy  = "coalesce(q.extended_to, (q.asked_on + interval '1 month')::date)"
	mostUntil = "(q.asked_on + interval '3 months')::date"
)

func requestsOf(ctx context.Context, db querier, where string, args ...any) ([]requestShown, error) {
	rows, err := db.Query(ctx, "SELECT q.id::text, q.employee_id::text, "+fields.Find("displayName").Select()+`, q.copy, q.deletion, q.asked_on::text, `+answerBy+"::text, "+mostUntil+`::text, coalesce(q.extended_to::text, ''), q.extension, q.closed_at
		FROM record_requests q JOIN employees e ON e.id = q.employee_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]requestShown{}, rows, pgx.RowToStructByPos[requestShown])
}

// isDay says whether a text is a day.
func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)
	return err == nil
}

// addRequest notes that somebody asked.
func (s *Service) addRequest(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[struct {
		Employee string `json:"employeeId"`
		Copy     bool   `json:"copy"`
		Deletion bool   `json:"deletion"`
		AskedOn  string `json:"askedOn"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	employee, ok := httpapi.ParseID(in.Employee)
	if !ok {
		wrong["employeeId"] = "It must be the id of an employee."
	}
	if !in.Copy && !in.Deletion {
		wrong["copy"] = "Say what they asked for."
	}
	if !isDay(in.AskedOn) || in.AskedOn > v.Today || in.AskedOn < "2000-01-01" {
		wrong["askedOn"] = "It must be a day that isn't after today."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	var id int64
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		found, err := lockPeople(r.Context(), tx, []int64{employee})
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return httpapi.Invalid(map[string]string{"employeeId": "There is no employee with this id."})
		}
		if err := tx.QueryRow(r.Context(), "INSERT INTO record_requests (employee_id, copy, deletion, asked_on, created_by) VALUES ($1, $2, $3, $4::text::date, $5) RETURNING id",
			employee, in.Copy, in.Deletion, in.AskedOn, v.User.ID).Scan(&id); err != nil {
			return err
		}
		what := []string{}
		if in.Copy {
			what = append(what, "copy")
		}
		if in.Deletion {
			what = append(what, "deletion")
		}
		return note(r.Context(), tx, "add", "record_requests", "", []int64{employee}, what)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": text(id)})
	return nil
}

// openRequest finds the request that the path names, and locks it.
func openRequest(r *http.Request, tx pgx.Tx) (*requestShown, error) {
	missing := httpapi.Fail(http.StatusNotFound, "There is no request with this id.")
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return nil, missing
	}
	if err := tx.QueryRow(r.Context(), "SELECT id FROM record_requests WHERE id = $1 FOR UPDATE", id).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
		return nil, missing
	} else if err != nil {
		return nil, err
	}
	all, err := requestsOf(r.Context(), tx, "q.id = $1", id)
	if err != nil {
		return nil, err
	}
	if all[0].Closed != nil {
		return nil, errChanged
	}
	return &all[0], nil
}

// extendRequest moves the day by which to answer, once.
func (s *Service) extendRequest(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	in, err := httpapi.ReadKnown[struct {
		Until  string `json:"until"`
		Reason string `json:"reason"`
	}](w, r)
	if err != nil {
		return err
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q, err := openRequest(r, tx)
		if err != nil {
			return err
		}
		if q.ExtendedTo != "" {
			return errChanged
		}
		wrong := map[string]string{}
		reason := words(wrong, "reason", in.Reason, 1000, true)
		if !isDay(in.Until) || in.Until <= q.AnswerBy || in.Until > q.MostUntil {
			wrong["until"] = "It must be a later day, and at most three months after they asked."
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		if _, err := tx.Exec(r.Context(), "UPDATE record_requests SET extended_to = $2::text::date, extension = $3, told_week = false, told_day = false WHERE id = $1::text::bigint", q.ID, in.Until, reason); err != nil {
			return err
		}
		return noteRequest(r.Context(), tx, q, "until")
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// closeRequest says that somebody was answered.
func (s *Service) closeRequest(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		q, err := openRequest(r, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE record_requests SET closed_at = now() WHERE id = $1::text::bigint", q.ID); err != nil {
			return err
		}
		return noteRequest(r.Context(), tx, q, "closed")
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func noteRequest(ctx context.Context, tx pgx.Tx, q *requestShown, what string) error {
	employee, _ := httpapi.ParseID(q.Person)
	return note(ctx, tx, "change", "record_requests", "", []int64{employee}, []string{what})
}

// voluntaryNames are the names of the voluntary fields.
func voluntaryNames() []string {
	var names []string
	for _, f := range fields.All {
		if slices.Contains(guard.VoluntaryColumns, f.Column) {
			names = append(names, f.Name)
		}
	}
	return names
}

// unask takes the voluntary details of somebody out of their requests for changes, so that no
// earlier one says them and none that waits brings them back.
func unask(ctx context.Context, tx pgx.Tx, employee int64) error {
	names := voluntaryNames()
	rows, err := tx.Query(ctx, "SELECT a.id FROM approvals a JOIN change_requests c ON c.approval_id = a.id WHERE c.employee_id = $1 AND a.state = 'pending' AND c.fields ?| $2 ORDER BY a.id", employee, names)
	if err != nil {
		return err
	}
	waiting, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range waiting {
		if err := approvals.Cancel(ctx, tx, id); err != nil {
			return err
		}
		if err := notifications.OnApprovalCancelled(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE change_requests SET fields = fields - $2::text[] WHERE employee_id = $1 AND fields ?| $2", employee, names); err != nil {
		return err
	}
	// A request about nothing else says nothing anymore.
	_, err = tx.Exec(ctx, "DELETE FROM approvals a USING change_requests c WHERE c.approval_id = a.id AND c.employee_id = $1 AND c.fields = '{}'", employee)
	return err
}
