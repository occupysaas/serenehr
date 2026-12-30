package timeoff

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// earned is what hours of work add on a day. The text says which field is wrong.
func (r *Rules) earned(day string, hours Amount, entries []Cost) (Amount, string) {
	at := dayOf(day)
	if from, _, here := r.employed(at); !here || from != at || day < r.Start {
		return 0, "The policy doesn't count on this day."
	}
	s, _ := r.version(at)
	if s.Every != hourly {
		return 0, "The policy doesn't count hours on this day."
	}
	level := levelOn(s.reach(dayOf(r.Service)), at)
	if level == nil {
		return 0, ""
	}
	// Both are below 10^9, so the product fits.
	amount := portion(level.Amount*hours, level.PerHours)
	if level.Most != nil {
		amount = max(0, min(amount, *level.Most-sum(entries, addDays(day, -1))))
	}
	return min(amount, largest), ""
}

// addHours enters how long someone worked until a day, and adds what they earned with it.
func (s *Service) addHours(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Day   string `json:"day"`
		Hours string `json:"hours"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	if !fields.ValidDate(body.Day) || body.Day > s.today() {
		wrong["day"] = "It must be a date until today."
	}
	hours, ok := ParseAmount(body.Hours)
	if !ok || hours <= 0 {
		wrong["hours"] = "It must be a number above 0 with at most 4 decimals."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	kind, _ := httpapi.ParseID(r.PathValue("type"))
	var amount Amount
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(r.Context(), tx, id); err != nil {
			return err
		}
		rules, err := s.rules(r.Context(), tx, id, kind)
		if err != nil {
			return err
		}
		if rules == nil {
			return httpapi.Invalid(map[string]string{"hours": "The employee has no policy here that counts hours."})
		}
		entries, _, err := written(r.Context(), tx, id, kind, "")
		if err != nil {
			return err
		}
		var message string
		if amount, message = rules.earned(body.Day, hours, entries); message != "" {
			return httpapi.Invalid(map[string]string{"day": message})
		}
		// An entry of 0 stays too, so that the hours can't be entered twice.
		if _, err := tx.Exec(r.Context(), `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, hours, created_by)
			VALUES ($1, $2, $3::text::date, 'accrued', $4::text::numeric, $5::text::numeric, $6)`, id, kind, body.Day, amount.String(), hours.String(), v.User.ID); err != nil {
			return err
		}
		return s.settle(r.Context(), tx, id, kind)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "time_off_entries_hours_key" {
		return httpapi.Fail(http.StatusConflict, "Hours until this day were already entered. Adjust the balance to correct them.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]any{"amount": amount})
	return nil
}
