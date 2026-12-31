package timeoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/notifications"
)

// hiddenRequest is the answer about a request that someone has nothing to do with. Only
// administrators learn that one doesn't exist.
func hiddenRequest(v *access.Viewer) error {
	if v.User.Administrator {
		return httpapi.Fail(http.StatusNotFound, "There is no request with this id.")
	}
	return httpapi.Fail(http.StatusForbidden, "You don't have permission to see this request.")
}

// knows says whether someone may learn anything of a request: it is theirs, they may see the
// employee's time off, it waits for them, or they decided on it.
func knows(ctx context.Context, db approvals.DB, v *access.Viewer, q *Request) (bool, error) {
	if q.Employee == v.Employee || v.Field(q.Employee, fields.TimeOff) >= access.View {
		return true, nil
	}
	if q.Approval == nil {
		return false, nil
	}
	var decided bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM approval_decisions WHERE approval_id = $1 AND user_id = $2)", *q.Approval, v.User.ID).Scan(&decided); err != nil || decided {
		return decided, err
	}
	people, err := approvals.LoadPeople(ctx, db, v.Today)
	if err != nil {
		return false, err
	}
	waiting, err := approvals.Load(ctx, db, []int64{*q.Approval})
	return len(waiting) == 1 && people.CanDecide(waiting[0], v.User.ID), err
}

// decide approves, refuses or cancels a request.
func (s *Service) decide(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, ok := httpapi.ParseID(r.PathValue("requestId"))
	if !ok {
		return hiddenRequest(v)
	}
	// Whose it is never changes, so this needs no lock.
	var employee int64
	if err := s.DB.QueryRow(ctx, "SELECT employee_id FROM time_off_requests WHERE id = $1", id).Scan(&employee); errors.Is(err, pgx.ErrNoRows) {
		return hiddenRequest(v)
	} else if err != nil {
		return err
	}
	// Read it before anything is locked: it can take as long as the sender likes. What is wrong
	// with it is only told to people who may know of the request.
	body, wrongBody := httpapi.ReadKnown[struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}](w, r)
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(ctx, tx, employee); err != nil {
			return err
		}
		all, err := loadRequests(ctx, tx, "WHERE q.id = $1", id)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return hiddenRequest(v)
		}
		q := all[0]
		if known, err := knows(ctx, tx, v, q); err != nil {
			return err
		} else if !known {
			return hiddenRequest(v)
		}
		if wrongBody != nil {
			return wrongBody
		}
		if message := cleanNote(&body.Note); message != "" {
			return httpapi.Invalid(map[string]string{"note": message})
		}
		switch body.Status {
		case "canceled", "cancelled":
			return s.cancel(ctx, tx, v, q, body.Note)
		case "approved":
			return s.answer(ctx, tx, v, q, true, body.Note)
		case "denied", "declined":
			if body.Note == "" {
				return httpapi.Invalid(map[string]string{"note": "Say why it is refused."})
			}
			return s.answer(ctx, tx, v, q, false, body.Note)
		}
		return httpapi.Invalid(map[string]string{"status": "It must be approved, denied, declined, canceled or cancelled."})
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

// answer takes the answer of an approver. The last approval takes the time off the balance.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, v *access.Viewer, q *Request, approve bool, note string) error {
	if q.State != requested || q.Approval == nil {
		return approvals.ErrDone
	}
	people, err := approvals.LoadPeople(ctx, tx, v.Today)
	if err != nil {
		return err
	}
	state, err := approvals.Decide(ctx, tx, people, *q.Approval, v.User.ID, approve, note)
	if err != nil {
		return err
	}
	if err := addAnswer(ctx, tx, q.ID, note); err != nil {
		return err
	}
	switch state {
	case approvals.Refused:
		if err := setState(ctx, tx, q.ID, denied, v.User.ID); err != nil {
			return err
		}
	case approvals.Approved:
		if err := s.check(ctx, tx, approving(q)); err != nil {
			return err
		}
		if err := setState(ctx, tx, q.ID, approved, v.User.ID); err != nil {
			return err
		}
		if err := s.becomeApproved(ctx, tx, q.ID, q.Replaces, v.User.ID); err != nil {
			return err
		}
	}
	return notifications.OnDecisionStep(ctx, tx, *q.Approval, "timeOff", q.ID, state, q.Employee, "/time-off", "/approvals", v.Today)
}

// approving is the plan of a request that waits. Its days keep what they cost, whatever became
// a holiday since.
func approving(q *Request) *plan {
	p := &plan{Employee: q.Employee, Type: q.Type, Units: q.Units, Costs: q.Days, Last: q.End, Skip: []int64{q.ID}, Approving: true}
	if q.Replaces != nil {
		p.Skip = append(p.Skip, *q.Replaces)
	}
	return p
}

// cancel ends a request. Approved time comes back.
func (s *Service) cancel(ctx context.Context, tx pgx.Tx, v *access.Viewer, q *Request, note string) error {
	if q.State != requested && q.State != approved {
		return approvals.ErrDone
	}
	if !canChange(v, q) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to cancel this request.")
	}
	if err := addAnswer(ctx, tx, q.ID, note); err != nil {
		return err
	}
	if q.State == requested {
		return s.end(ctx, tx, q, canceled, v.User.ID)
	}
	if err := s.giveBack(ctx, tx, q.ID, v.User.ID); err != nil {
		return err
	}
	if err := s.settleFor(ctx, tx, q.ID); err != nil {
		return err
	}
	return setState(ctx, tx, q.ID, canceled, v.User.ID)
}

// addAnswer adds a note to those of the approvers before.
func addAnswer(ctx context.Context, tx pgx.Tx, id int64, note string) error {
	if note == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE time_off_requests SET answer = concat_ws(E'\n', nullif(answer, ''), $2::text) WHERE id = $1`, id, note)
	return err
}

// addHistory adjusts a balance. BambooHR also has items here for time that was used. An
// approval writes those by itself here, so there is nothing left to add.
func (s *Service) addHistory(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Date    string      `json:"date"`
		Event   *string     `json:"eventType"`
		Request int64       `json:"timeOffRequestId"`
		Type    int64       `json:"timeOffTypeId"`
		Amount  json.Number `json:"amount"`
		Note    string      `json:"note"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Event != nil && *body.Event == "override" {
		if err := s.addAdjustment(r.Context(), v, id, adjustment{body.Date, body.Type, body.Amount, body.Note}); err != nil {
			return err
		}
		httpapi.JSON(w, http.StatusCreated, struct{}{})
		return nil
	}
	if body.Event != nil && *body.Event != "used" {
		return httpapi.Invalid(map[string]string{"eventType": "It must be used or override."})
	}
	if !fields.ValidDate(body.Date) {
		return httpapi.Invalid(map[string]string{"date": "It must be a date such as 2026-12-31."})
	}
	var isApproved bool
	if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM time_off_requests WHERE id = $1 AND employee_id = $2 AND state = 'approved')", body.Request, id).Scan(&isApproved); err != nil {
		return err
	}
	if !isApproved {
		return httpapi.Invalid(map[string]string{"timeOffRequestId": "It must be the id of an approved request of this employee."})
	}
	return httpapi.Fail(http.StatusConflict, "This request is already in the history.")
}
