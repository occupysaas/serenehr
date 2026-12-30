package approvals

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on rules and stand-ins.
type Service struct{ DB *pgxpool.Pool }

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/approval-rules", as(administrators(s.rules)))
	mux.HandleFunc("PUT "+auth.Path+"/approval-rules/{kind}", as(administrators(s.changeRule)))
	mux.HandleFunc("GET "+auth.Path+"/approvals/waiting/count", as(s.countWaiting))
	mux.HandleFunc("GET "+auth.Path+"/stand-ins", as(s.standIns))
	mux.HandleFunc("POST "+auth.Path+"/stand-ins", as(s.addStandIn))
	mux.HandleFunc("DELETE "+auth.Path+"/stand-ins/{id}", as(s.removeStandIn))
}

// administrators keeps everyone else out: whoever changes a rule could approve anything.
func administrators(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.User.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
		}
		return h(w, r, v)
	}
}

// countWaiting is for the menu. It opens nothing, so nothing goes into the log.
func (s *Service) countWaiting(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	people, err := LoadPeople(r.Context(), s.DB, v.Today)
	if err != nil {
		return err
	}
	all, err := Waiting(r.Context(), s.DB, people, "", v.User.ID)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"count": len(all)})
	return nil
}

type choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// choices are the roles or accounts that can approve.
func (s *Service) choices(ctx context.Context, kind string) ([]choice, error) {
	sql := "SELECT number::text, name || ' (' || email || ')' FROM users WHERE active ORDER BY lower(name), number"
	if kind == "role" {
		// The other roles have no members of their own.
		sql = "SELECT id::text, name FROM roles WHERE kind = 'custom' ORDER BY lower(name)"
	}
	rows, err := s.DB.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]choice{}, rows, pgx.RowToStructByPos[choice])
}

func (s *Service) rules(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	people, err := s.choices(r.Context(), "person")
	if err != nil {
		return err
	}
	roles, err := s.choices(r.Context(), "role")
	if err != nil {
		return err
	}
	type rule struct {
		Kind  string `json:"kind"`
		Steps []Step `json:"steps"`
	}
	rows, err := s.DB.Query(r.Context(), "SELECT kind, steps FROM approval_rules ORDER BY kind")
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]rule{}, rows, pgx.RowToStructByPos[rule])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"rules": all, "people": people, "roles": roles})
	return nil
}

func (s *Service) changeRule(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	kind := r.PathValue("kind")
	if !slices.Contains(Kinds, kind) {
		return httpapi.Fail(http.StatusNotFound, "There are no such requests.")
	}
	change, err := httpapi.ReadKnown[struct{ Steps []Step }](w, r)
	if err != nil {
		return err
	}
	wrong := func(message string) error { return httpapi.Invalid(map[string]string{"steps": message}) }
	if len(change.Steps) < 1 || len(change.Steps) > 5 {
		return wrong("There can be 1 to 5 steps.")
	}
	for _, step := range change.Steps {
		if len(step.Approvers) < 1 || len(step.Approvers) > 10 {
			return wrong("A step can have 1 to 10 approvers.")
		}
		for i, a := range step.Approvers {
			switch a.Kind {
			case "manager", "managersManager":
				if a.ID != "" {
					return wrong("A manager has no id.")
				}
			case "person", "role":
				known, err := s.choices(r.Context(), a.Kind)
				if err != nil {
					return err
				}
				if !slices.ContainsFunc(known, func(c choice) bool { return c.ID == a.ID }) {
					return wrong("One of the approvers doesn't exist.")
				}
			default:
				return wrong("An approver is a manager, managersManager, person or role.")
			}
			if slices.Contains(step.Approvers[:i], a) {
				return wrong("An approver can be in a step once.")
			}
		}
	}
	if _, err := s.DB.Exec(r.Context(), "UPDATE approval_rules SET steps = $2 WHERE kind = $1", kind, change.Steps); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

const pageSize = 100

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type standIn struct {
	ID       int64  `json:"id"`
	Employee person `json:"employee"`
	StandIn  person `json:"standIn"`
	Starts   string `json:"starts"`
	Ends     string `json:"ends"`
}

// notHere is for people without an employee record, or who don't work here anymore.
func notHere(v *access.Viewer) error {
	if !v.WorksHere() {
		return httpapi.Fail(http.StatusForbidden, "Only people who work here can do this.")
	}
	return nil
}

// standIns lists the present and coming ones: all of them for administrators, and for
// others who stands in for them and for whom they do. The names are no secret from them,
// because the directory has them.
func (s *Service) standIns(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := notHere(v); err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	cursor := q.Cursor("ends")
	if err := q.Err(); err != nil {
		return err
	}
	after, day := int64(0), v.Today
	if cursor != nil {
		if _, err := time.Parse(time.DateOnly, cursor.Value); err != nil {
			return httpapi.Invalid(map[string]string{"cursor": "Use the one from the answer before."})
		}
		after, day = cursor.ID, max(cursor.Value, v.Today)
	}
	rows, err := s.DB.Query(r.Context(), `SELECT id, employee_id, stand_in_id, starts::text, ends::text FROM stand_ins
		WHERE (ends > $1::date OR ends = $1::date AND id > $2) AND ($3 OR $4 IN (employee_id, stand_in_id))
		ORDER BY ends, id LIMIT $5`, day, after, v.User.Administrator, v.Employee, pageSize+1)
	if err != nil {
		return err
	}
	var ids []int64
	all, err := pgx.AppendRows([]standIn{}, rows, func(row pgx.CollectableRow) (one standIn, err error) {
		var employee, other int64
		err = row.Scan(&one.ID, &employee, &other, &one.Starts, &one.Ends)
		one.Employee.ID, one.StandIn.ID = strconv.FormatInt(employee, 10), strconv.FormatInt(other, 10)
		ids = append(ids, employee, other)
		return one, err
	})
	if err != nil {
		return err
	}
	names := map[string]string{}
	var id, name string
	rows, err = s.DB.Query(r.Context(), "SELECT e.id::text, "+fields.Find("displayName").Select()+" FROM "+fields.From+" WHERE e.id = ANY($2)", v.Today, ids)
	if err != nil {
		return err
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return err
	}
	for i := range all {
		all[i].Employee.Name, all[i].StandIn.Name = names[all[i].Employee.ID], names[all[i].StandIn.ID]
	}
	links := map[string]string{}
	if len(all) > pageSize {
		all = all[:pageSize]
		last := all[pageSize-1]
		links["next"] = q.Next(w, r, httpapi.Cursor{Sort: "ends", Value: last.Ends, ID: last.ID})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"results": all, "_links": links})
	return nil
}

// addStandIn is for oneself, and administrators can do it for anyone.
func (s *Service) addStandIn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := notHere(v); err != nil {
		return err
	}
	change, err := httpapi.ReadKnown[struct{ EmployeeID, StandInID, Starts, Ends string }](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	employee, ok := v.Employee, true
	if change.EmployeeID != "" {
		employee, ok = httpapi.ParseID(change.EmployeeID)
	}
	if employee != v.Employee && !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "You can only choose who stands in for you.")
	}
	if !ok || employee == 0 {
		wrong["employeeId"] = "Choose who is away."
	}
	other, ok := httpapi.ParseID(change.StandInID)
	if !ok || other == employee {
		wrong["standInId"] = "Choose someone else."
	}
	starts, err := time.Parse(time.DateOnly, change.Starts)
	if err != nil {
		wrong["starts"] = "Enter a date such as 2026-03-01."
	}
	ends, err := time.Parse(time.DateOnly, change.Ends)
	if err != nil || ends.Before(starts) || change.Ends < v.Today {
		wrong["ends"] = "Enter a date such as 2026-03-01, not before the first day or today."
	} else if ends.After(starts.AddDate(1, 0, 0)) {
		wrong["ends"] = "It can be at most a year."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	var id int64
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		p, err := LoadPeople(r.Context(), tx, v.Today)
		if err != nil {
			return err
		}
		if !p.usable[p.account[other]] {
			return httpapi.Invalid(map[string]string{"standInId": "This person can't sign in, so they couldn't decide."})
		}
		// Keeps another one for the same days from being added at the same time.
		if err := tx.QueryRow(r.Context(), "SELECT id FROM employees WHERE id = $1 FOR UPDATE", employee).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Invalid(map[string]string{"employeeId": "There is no employee with this id."})
		} else if err != nil {
			return err
		}
		var from, to string
		err = tx.QueryRow(r.Context(), "SELECT starts::text, ends::text FROM stand_ins WHERE employee_id = $1 AND starts <= $3::date AND ends >= $2::date LIMIT 1",
			employee, change.Starts, change.Ends).Scan(&from, &to)
		if err == nil {
			return httpapi.Fail(http.StatusConflict, fmt.Sprintf("Someone already stands in from %s to %s.", from, to))
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return tx.QueryRow(r.Context(), "INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1, $2, $3, $4) RETURNING id",
			employee, other, change.Starts, change.Ends).Scan(&id)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]int64{"id": id})
	return nil
}

func (s *Service) removeStandIn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := notHere(v); err != nil {
		return err
	}
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	done, err := s.DB.Exec(r.Context(), "DELETE FROM stand_ins WHERE id = $1 AND (employee_id = $2 OR $3)", id, v.Employee, v.User.Administrator)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no such stand-in of yours.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
