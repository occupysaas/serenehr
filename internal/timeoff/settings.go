// Package timeoff keeps what time off there is, who has which, and the balances.
package timeoff

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on time off.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
}

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/meta/time_off/types", as(s.types))
	mux.HandleFunc("GET /api/v1/meta/time_off/policies", as(managers(s.policies)))
	mux.HandleFunc("GET /api/v1_1/employees/{employeeId}/time_off/policies", as(s.assigned))
	mux.HandleFunc("PUT /api/v1_1/employees/{employeeId}/time_off/policies", as(s.assign))
	mux.HandleFunc("GET /api/v1/employees/{employeeId}/time_off/calculator", as(s.calculator))
	mux.HandleFunc("PUT /api/v1/employees/{employeeId}/time_off/balance_adjustment", as(s.adjust))

	mux.HandleFunc("PUT /api/v1/employees/{employeeId}/time_off/request", as(s.ask))
	mux.HandleFunc("PUT /api/v1/employees/{employeeId}/time_off/history", as(s.addHistory))
	mux.HandleFunc("PUT /api/v1/time_off/requests/{requestId}/status", as(s.decide))
	mux.HandleFunc("GET /api/v1/time_off/requests", as(s.listRequests))

	mux.HandleFunc("POST "+auth.Path+"/employees/{id}/time-off/preview", as(s.preview))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/time-off/requests", as(s.ownRequests))
	mux.HandleFunc("GET "+auth.Path+"/time-off/waiting", as(s.waiting))
	mux.HandleFunc("GET "+auth.Path+"/time-off/waiting/count", as(s.countWaiting))
	mux.HandleFunc("GET "+auth.Path+"/time-off/types", as(managers(s.settings)))
	mux.HandleFunc("POST "+auth.Path+"/time-off/types", as(managers(s.addType)))
	mux.HandleFunc("PUT "+auth.Path+"/time-off/types/{id}", as(managers(s.changeType)))
	mux.HandleFunc("POST "+auth.Path+"/time-off/types/{id}/policies", as(managers(s.addPolicy)))
	mux.HandleFunc("PUT "+auth.Path+"/time-off/policies/{id}", as(managers(s.changePolicy)))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/time-off", as(s.show))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/time-off/{type}/entries", as(s.entries))
	mux.HandleFunc("DELETE "+auth.Path+"/employees/{id}/time-off/{type}/policy", as(s.unassign))
}

// managers lets in who may change what time off there is.
func managers(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.May(access.ManageTimeOff) {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to manage time off policies.")
		}
		return h(w, r, v)
	}
}

// types lists what isn't archived. Whoever doesn't manage time off gets the types that they
// have a policy for, and so does whoever asks what they can request.
func (s *Service) types(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	own := q.OneOf("mode", "request") == "request" || !v.May(access.ManageTimeOff)
	if err := q.Err(); err != nil {
		return err
	}
	type kind struct {
		ID     string  `json:"id"`
		Name   string  `json:"name"`
		Units  string  `json:"units"`
		Color  *string `json:"color"`
		Icon   *string `json:"icon"`
		Source string  `json:"source"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT t.id::text, t.name, t.units, NULL::text, NULL::text, 'internal' FROM time_off_types t
		WHERE NOT t.archived AND (NOT $1 OR EXISTS (SELECT FROM time_off_assignments a WHERE a.type_id = t.id AND a.employee_id = $2))
		ORDER BY lower(t.name)`, own, v.Employee)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]kind{}, rows, pgx.RowToStructByPos[kind])
	if err != nil {
		return err
	}
	week, err := calendar.CompanyWeek(r.Context(), s.DB)
	if err != nil {
		return err
	}
	type day struct {
		Name   string `json:"name"`
		Amount string `json:"amount"`
	}
	var days []day
	for i, hours := range week {
		days = append(days, day{time.Weekday((i + 1) % 7).String(), strconv.FormatFloat(hours, 'f', -1, 64)})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"timeOffTypes": all, "defaultHours": days})
	return nil
}

func (s *Service) policies(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	type policy struct {
		ID        int64   `json:"id"`
		Type      int64   `json:"timeOffTypeId"`
		Name      string  `json:"name"`
		Effective *string `json:"effectiveDate"`
		Kind      string  `json:"type"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT p.id, p.type_id, p.name, NULL::text, p.kind FROM time_off_policies p
		JOIN time_off_types t ON t.id = p.type_id WHERE NOT p.archived AND NOT t.archived ORDER BY lower(p.name), p.id`)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]policy{}, rows, pgx.RowToStructByPos[policy])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

// settings is what the page about policies shows, with what is archived.
func (s *Service) settings(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	type policy struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Archived bool   `json:"archived"`
		People   int    `json:"people"`
		Below    string `json:"below"`
	}
	type kind struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Units    string   `json:"units"`
		Archived bool     `json:"archived"`
		Fixed    bool     `json:"unitsFixed"`
		Policies []policy `json:"policies"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT t.id::text, t.name, t.units, t.archived, EXISTS (SELECT FROM time_off_entries e WHERE e.type_id = t.id) OR EXISTS (SELECT FROM time_off_requests q WHERE q.type_id = t.id),
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', p.id::text, 'name', p.name, 'kind', p.kind, 'archived', p.archived, 'below', trim_scale(p.below)::text,
					'people', (SELECT count(*) FROM time_off_assignments a WHERE a.policy_id = p.id)) ORDER BY p.archived, lower(p.name))
				FROM time_off_policies p WHERE p.type_id = t.id), '[]')
		FROM time_off_types t ORDER BY t.archived, lower(t.name)`)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]kind{}, rows, pgx.RowToStructByPos[kind])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"types": all})
	return nil
}

// cleanName checks the name of a type or policy.
func cleanName(name *string) error {
	*name = strings.TrimSpace(*name)
	if *name == "" || len([]rune(*name)) > 100 || strings.ContainsFunc(*name, unicode.IsControl) {
		return httpapi.Invalid(map[string]string{"name": "It must be a name of at most 100 characters."})
	}
	return nil
}

func taken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.ConstraintName == "time_off_types_name_key" || pg.ConstraintName == "time_off_policies_name_key") {
		return &httpapi.Error{Status: http.StatusConflict, Message: "This name is taken.", Fields: map[string]string{"name": "Another one has this name."}}
	}
	return err
}

type typeChange struct {
	Name     string
	Units    string
	Archived bool
}

func readType(w http.ResponseWriter, r *http.Request) (typeChange, error) {
	body, err := httpapi.ReadKnown[typeChange](w, r)
	if err != nil {
		return body, err
	}
	if body.Units != "hours" && body.Units != "days" {
		return body, httpapi.Invalid(map[string]string{"units": "It must be hours or days."})
	}
	return body, cleanName(&body.Name)
}

func (s *Service) addType(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := readType(w, r)
	if err != nil {
		return err
	}
	var id string
	if err := s.DB.QueryRow(r.Context(), "INSERT INTO time_off_types (name, units, archived) VALUES ($1, $2, $3) RETURNING id::text", body.Name, body.Units, body.Archived).Scan(&id); err != nil {
		return taken(err)
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": id})
	return nil
}

var errType = httpapi.Fail(http.StatusNotFound, "There is no category with this id.")

func (s *Service) changeType(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := readType(w, r)
	if err != nil {
		return err
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var units string
		// Nobody adds an entry while this decides: see enter.
		if err := tx.QueryRow(r.Context(), "SELECT units FROM time_off_types WHERE id = $1 FOR UPDATE", id).Scan(&units); errors.Is(err, pgx.ErrNoRows) {
			return errType
		} else if err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM time_off_entries WHERE type_id = $1) OR EXISTS (SELECT FROM time_off_requests WHERE type_id = $1)", id).Scan(&used); err != nil {
			return err
		}
		if used && units != body.Units {
			return httpapi.Fail(http.StatusConflict, "The units can't change anymore, because there are entries or requests in them.")
		}
		_, err := tx.Exec(r.Context(), "UPDATE time_off_types SET name = $2, units = $3, archived = $4 WHERE id = $1", id, body.Name, body.Units, body.Archived)
		return taken(err)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// checkBelow checks how far below zero a balance may go. Nothing leaves it as it is.
func checkBelow(below *string) error {
	if below != nil && (!amounts.MatchString(*below) || strings.HasPrefix(*below, "-")) {
		return httpapi.Invalid(map[string]string{"below": "It must be a number from 0 to 99999 with at most 4 decimals."})
	}
	return nil
}

func (s *Service) addPolicy(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name, Kind string
		Below      *string
	}](w, r)
	if err != nil {
		return err
	}
	if body.Kind != "manual" && body.Kind != "discretionary" {
		return httpapi.Invalid(map[string]string{"kind": "It must be manual or discretionary."})
	}
	if err := cleanName(&body.Name); err != nil {
		return err
	}
	if err := checkBelow(body.Below); err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("id"))
	var id string
	err = s.DB.QueryRow(r.Context(), "INSERT INTO time_off_policies (type_id, name, kind, below) SELECT id, $2, $3, coalesce($4::text::numeric, 0) FROM time_off_types WHERE id = $1 RETURNING id::text", kind, body.Name, body.Kind, body.Below).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errType
	}
	if err != nil {
		return taken(err)
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": id})
	return nil
}

// changePolicy doesn't change the kind, which says what the entries of people mean.
func (s *Service) changePolicy(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name     string
		Archived bool
		Below    *string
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
	id, _ := httpapi.ParseID(r.PathValue("id"))
	done, err := s.DB.Exec(r.Context(), "UPDATE time_off_policies SET name = $2, archived = $3, below = coalesce($4::text::numeric, below) WHERE id = $1", id, body.Name, body.Archived, body.Below)
	if err != nil {
		return taken(err)
	}
	if done.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no policy with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
