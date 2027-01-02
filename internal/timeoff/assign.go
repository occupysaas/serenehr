package timeoff

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

type assignment struct {
	Policy int64
	Type   int64
	Start  *string // only of accruing policies
}

func (s *Service) assignments(ctx context.Context, employee int64) ([]assignment, error) {
	rows, err := s.DB.Query(ctx, "SELECT policy_id, type_id, starts::text FROM time_off_assignments WHERE employee_id = $1 ORDER BY type_id", employee)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[assignment])
}

// answer writes assignments. BambooHR's API has the policy's id as text in one operation and
// as a number in the other. Only accruing policies have a date.
func answer(w http.ResponseWriter, all []assignment, id func(int64) any) {
	out := []map[string]any{}
	for _, a := range all {
		out = append(out, map[string]any{"timeOffPolicyId": id(a.Policy), "timeOffTypeId": a.Type, "accrualStartDate": a.Start})
	}
	httpapi.JSON(w, http.StatusOK, out)
}

func (s *Service) assigned(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.View)
	if err != nil {
		return err
	}
	all, err := s.assignments(r.Context(), id)
	if err != nil {
		return err
	}
	answer(w, all, func(id int64) any { return strconv.FormatInt(id, 10) })
	return nil
}

func (s *Service) assign(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[[]struct {
		Policy *int64  `json:"timeOffPolicyId"`
		Start  *string `json:"accrualStartDate"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body) == 0 || len(body) > 100 {
		return httpapi.Fail(http.StatusBadRequest, "It must be a list of 1 to 100 policies.")
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(r.Context(), tx, id); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for _, one := range body {
			if one.Policy == nil {
				return httpapi.Invalid(map[string]string{"timeOffPolicyId": "It is missing."})
			}
			kind, wrong, err := s.give(r.Context(), tx, id, *one.Policy, one.Start)
			if err != nil {
				return err
			}
			if wrong != "" {
				return httpapi.Invalid(map[string]string{"accrualStartDate": wrong})
			}
			if seen[kind] {
				return httpapi.Invalid(map[string]string{"timeOffPolicyId": "Two of the policies are for the same time off type."})
			}
			seen[kind] = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	all, err := s.assignments(r.Context(), id)
	if err != nil {
		return err
	}
	answer(w, all, func(id int64) any { return id })
	return nil
}

// give gives someone a policy in place of the one of its category, and writes what they earned
// with it until today. The text says what is wrong with the start. The employee must be locked.
func (s *Service) give(ctx context.Context, tx pgx.Tx, employee, policy int64, start *string) (kind int64, wrong string, err error) {
	var word string
	err = tx.QueryRow(ctx, `SELECT p.type_id, p.kind FROM time_off_policies p JOIN time_off_types t ON t.id = p.type_id
		WHERE p.id = $1 AND NOT p.archived AND NOT t.archived`, policy).Scan(&kind, &word)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", httpapi.Invalid(map[string]string{"timeOffPolicyId": "There is no policy with the id " + strconv.FormatInt(policy, 10) + "."})
	}
	if err != nil {
		return 0, "", err
	}
	if start != nil && !fields.ValidDate(*start) {
		return kind, "It must be a date such as 2026-12-31.", nil
	}
	var old assignment
	err = tx.QueryRow(ctx, "SELECT policy_id, type_id, starts::text FROM time_off_assignments WHERE employee_id = $1 AND type_id = $2", employee, kind).Scan(&old.Policy, &old.Type, &old.Start)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return kind, "", err
	}
	if word != "accruing" {
		start = nil
	} else if wrong, err = s.wrongStart(ctx, tx, employee, start); wrong != "" || err != nil {
		return kind, wrong, err
	}
	if old.Policy == policy {
		if start == nil || *start == *old.Start {
			return kind, "", nil
		}
	} else if err := s.finish(ctx, tx, employee, kind); err != nil {
		return kind, "", err
	}
	// What was earned stays, so the next policy goes on after the days that it was earned for.
	// A cut and hours of work count too: from an earlier start, they would happen again.
	var paid *string
	var began bool
	if err := tx.QueryRow(ctx, "SELECT max(to_day)::text, count(*) > 0 FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 AND kind IN ('accrued', 'expired', 'reset')", employee, kind).Scan(&paid, &began); err != nil {
		return kind, "", err
	}
	if start != nil && began {
		if old.Policy == policy {
			return kind, "", httpapi.Fail(http.StatusConflict, "Time was already earned with this policy, so its start can't change anymore. Adjust the balance instead.")
		}
		if *start != s.today() {
			return kind, "Time was already earned in this category, so another policy can only start today.", nil
		}
	}
	// Nothing was cut then, and what the policy does since its start is worked out from the beginning.
	if start != nil && !began {
		if _, err := tx.Exec(ctx, "DELETE FROM time_off_cuts WHERE employee_id = $1 AND type_id = $2 AND ($3 OR day > $4::text::date)", employee, kind, old.Policy == policy, *start); err != nil {
			return kind, "", err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO time_off_assignments (employee_id, type_id, policy_id, starts, paid) VALUES ($1, $2, $3, $4::text::date, CASE WHEN $4 IS NOT NULL THEN $5::text::date END)
		ON CONFLICT (employee_id, type_id) DO UPDATE SET policy_id = excluded.policy_id, starts = excluded.starts, paid = excluded.paid, done = NULL`, employee, kind, policy, start, paid); err != nil {
		return kind, "", err
	}
	return kind, "", s.settle(ctx, tx, employee, kind)
}

func (s *Service) wrongStart(ctx context.Context, tx pgx.Tx, employee int64, start *string) (string, error) {
	if start == nil {
		return "An accruing policy needs the day from which it counts.", nil
	}
	var hired *string
	if err := tx.QueryRow(ctx, "SELECT hire_date::text FROM employees WHERE id = $1", employee).Scan(&hired); err != nil {
		return "", err
	}
	today := s.today()
	switch {
	case hired != nil && *start < *hired:
		return "It must not be before the hire date.", nil
	case *start < dayOf(today).addMonths(-12*60).String() || *start > furthest(today):
		return "It must be a day in the last 60 or the next 5 years.", nil
	}
	return "", nil
}

// finish writes the share of the running period, because the policy ends: yesterday was its
// last day. If the balance is cut today, that still happens.
func (s *Service) finish(ctx context.Context, tx pgx.Tx, employee, kind int64) error {
	r, err := s.rules(ctx, tx, employee, kind)
	if err != nil || r == nil {
		return err
	}
	r.Ends = addDays(s.today(), -1)
	return s.write(ctx, tx, employee, kind, r)
}

var errOnlyLooking = errors.New("only looking")

// startOfPolicy says what someone would have today with a policy. It gives it to them, looks,
// and takes everything back, so it is what giving it does.
func (s *Service) startOfPolicy(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Policy string `json:"policyId"`
		Start  string `json:"start"`
	}](w, r)
	if err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("type"))
	policy, _ := httpapi.ParseID(body.Policy)
	var balance Amount
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(r.Context(), tx, id); err != nil {
			return err
		}
		given, wrong, err := s.give(r.Context(), tx, id, policy, &body.Start)
		if err != nil {
			return err
		}
		if wrong != "" {
			return httpapi.Invalid(map[string]string{"start": wrong})
		}
		all, err := s.balances(r.Context(), tx, id, s.today())
		if err != nil {
			return err
		}
		for _, b := range all {
			if b.Type == kind && given == kind && *b.Kind == "accruing" {
				balance = b.Amount
				return errOnlyLooking
			}
		}
		return httpapi.Invalid(map[string]string{"policyId": "It must be an accruing policy of this category."})
	})
	if !errors.Is(err, errOnlyLooking) {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"balance": balance})
	return nil
}

// unassign ends a policy. The entries stay, and count again with the next policy.
func (s *Service) unassign(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.Edit)
	if err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("type"))
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(r.Context(), tx, id); err != nil {
			return err
		}
		if err := s.finish(r.Context(), tx, id, kind); err != nil {
			return err
		}
		done, err := tx.Exec(r.Context(), "DELETE FROM time_off_assignments WHERE employee_id = $1 AND type_id = $2", id, kind)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		return guard.At(s.Company, v.Today).Allow(r.Context(), tx, id, guard.Made{}, guard.TimeOff)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
