package timeoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// horizon is how many years ahead balances are worked out. Without it a single request for a
// day in the far future would keep the server busy.
const horizon = 5

func furthest(today string) string { return dayOf(today).addMonths(12 * horizon).String() }

// planned is a schedule that counts from a later day.
type planned struct {
	From     string    `json:"from"`
	Schedule *Schedule `json:"schedule"`
}

// checkBelow checks how far below zero a balance may go. Nothing leaves it as it is.
func checkBelow(below *string) error {
	if below != nil && (!amounts.MatchString(*below) || strings.HasPrefix(*below, "-")) {
		return httpapi.Invalid(map[string]string{"below": "It must be a number from 0 to 99999 with at most 4 decimals."})
	}
	return nil
}

// checkSchedule names the fields as they are in the request.
func checkSchedule(s *Schedule) error {
	wrong := map[string]string{}
	for field, message := range s.check() {
		wrong["schedule."+field] = message
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	return nil
}

// schedules are in the order in which they count.
func schedules(ctx context.Context, tx pgx.Tx, policy int64) ([]Schedule, error) {
	rows, err := tx.Query(ctx, "SELECT coalesce(starts::text, ''), schedule FROM time_off_schedules WHERE policy_id = $1 ORDER BY starts NULLS FIRST", policy)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Schedule, error) {
		var starts string
		var s Schedule
		err := row.Scan(&starts, &s)
		s.Starts = starts
		return s, err
	})
}

func addSchedule(ctx context.Context, tx pgx.Tx, v *access.Viewer, policy int64, from *string, s *Schedule) error {
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO time_off_schedules (policy_id, starts, schedule, created_by) VALUES ($1, $2::text::date, $3, $4)", policy, from, text, v.User.ID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE time_off_policies SET schedule_changed = clock_timestamp() WHERE id = $1", policy)
	return err
}

func (s *Service) addPolicy(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name, Kind string
		Below      *string
		Schedule   *Schedule
	}](w, r)
	if err != nil {
		return err
	}
	switch body.Kind {
	case "accruing":
		if body.Schedule == nil {
			return httpapi.Invalid(map[string]string{"schedule": "It is missing."})
		}
		if err := checkSchedule(body.Schedule); err != nil {
			return err
		}
	case "manual", "discretionary":
		if body.Schedule != nil {
			return errNoSchedule
		}
	default:
		return httpapi.Invalid(map[string]string{"kind": "It must be accruing, manual or discretionary."})
	}
	if err := cleanName(&body.Name); err != nil {
		return err
	}
	if err := checkBelow(body.Below); err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("id"))
	var id string
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var policy int64
		err := tx.QueryRow(r.Context(), "INSERT INTO time_off_policies (type_id, name, kind, below) SELECT id, $2, $3, coalesce($4::text::numeric, 0) FROM time_off_types WHERE id = $1 RETURNING id, id::text", kind, body.Name, body.Kind, body.Below).Scan(&policy, &id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errType
		}
		if err != nil || body.Schedule == nil {
			return taken(err)
		}
		return addSchedule(r.Context(), tx, v, policy, nil, body.Schedule)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": id})
	return nil
}

var errNoSchedule = httpapi.Invalid(map[string]string{"schedule": "Only accruing policies have one."})

// changePolicy doesn't change the kind, which says what the entries of people mean. A schedule
// counts from a day on, and takes the place of those that were planned after it. What people
// earned before stays.
func (s *Service) changePolicy(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name     string
		Archived bool
		Below    *string
		Schedule *Schedule
		From     *string
	}](w, r)
	if err != nil {
		return err
	}
	if err := cleanName(&body.Name); err != nil {
		return err
	}
	if err := checkBelow(body.Below); err != nil {
		return err
	}
	if body.Schedule != nil {
		if err := checkSchedule(body.Schedule); err != nil {
			return err
		}
		if body.From == nil || !fields.ValidDate(*body.From) || *body.From < v.Today || *body.From > furthest(v.Today) {
			return httpapi.Invalid(map[string]string{"from": "It must be today or a day in the next 5 years."})
		}
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		// It waits for whoever works out balances with the schedules.
		var kind string
		err := tx.QueryRow(r.Context(), "UPDATE time_off_policies SET name = $2, archived = $3, below = coalesce($4::text::numeric, below) WHERE id = $1 RETURNING kind", id, body.Name, body.Archived, body.Below).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no policy with this id.")
		}
		if err != nil || body.Schedule == nil {
			return taken(err)
		}
		if kind != "accruing" {
			return errNoSchedule
		}
		if _, err := tx.Exec(r.Context(), "DELETE FROM time_off_schedules WHERE policy_id = $1 AND starts >= $2::text::date", id, body.From); err != nil {
			return err
		}
		return addSchedule(r.Context(), tx, v, id, body.From, body.Schedule)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// example is what a made-up person earns in their first two years, worked out as for real ones.
func (s *Service) example(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Start    string
		Schedule Schedule
	}](w, r)
	if err != nil {
		return err
	}
	if !fields.ValidDate(body.Start) {
		return httpapi.Invalid(map[string]string{"start": "It must be a date such as 2026-12-31."})
	}
	if err := checkSchedule(&body.Schedule); err != nil {
		return err
	}
	rules := Rules{Versions: []Schedule{body.Schedule}, Start: body.Start, Service: body.Start, Employed: []span{{}}}
	type entry struct {
		Date    string  `json:"date"`
		Kind    string  `json:"kind"`
		Amount  Amount  `json:"amount"`
		Balance Amount  `json:"balance"`
		From    *string `json:"from"`
		To      *string `json:"to"`
	}
	out := []entry{}
	var balance Amount
	all := rules.replay(nil, (dayOf(body.Start).addMonths(24) - 1).String())
	for _, e := range all[:min(len(all), pageSize)] {
		balance += e.Amount
		one := entry{Date: e.Day, Kind: e.Kind, Amount: e.Amount, Balance: balance}
		if e.From != "" {
			one.From, one.To = &e.From, &e.To
		}
		out = append(out, one)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"entries": out, "hasMore": len(all) > pageSize})
	return nil
}
