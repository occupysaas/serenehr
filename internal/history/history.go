// Package history keeps what changes on a day: job, pay and employment status. A row counts
// from its day until the next one, and what a corrected row said before isn't lost.
package history

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on rows, on lists and on what changed.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
}

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/employees/{id}/tables/{table}", as(s.rows))
	mux.HandleFunc("POST /api/v1/employees/{id}/tables/{table}", as(s.create))
	mux.HandleFunc("POST /api/v1_1/employees/{id}/tables/{table}", as(s.create))
	mux.HandleFunc("POST /api/v1/employees/{id}/tables/{table}/{rowId}", as(s.update))
	mux.HandleFunc("POST /api/v1_1/employees/{id}/tables/{table}/{rowId}", as(s.update))
	mux.HandleFunc("DELETE /api/v1/employees/{id}/tables/{table}/{rowId}", as(s.remove))
	mux.HandleFunc("GET /api/v1/meta/tables", as(s.tables))
	mux.HandleFunc("GET /api/v1/meta/lists", as(s.lists))
	mux.HandleFunc("PUT /api/v1/meta/lists/{listFieldId}", as(s.setList))
	mux.HandleFunc("GET /api/v1/employees/changed", as(s.changed))
	mux.HandleFunc("GET /api/v1/employees/changed/tables/{table}", as(s.changedRows))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/history", as(s.history))
}

var errTable = httpapi.Fail(http.StatusNotFound, "There is no table with this name.")

// wrongValues is how BambooHR's API answers a wrong value in a row.
func wrongValues(problems map[string]string) error {
	return &httpapi.Error{Status: http.StatusNotAcceptable, Message: "Some fields need another value.", Fields: problems}
}

func editsAll(v *access.Viewer, employee int64, t *fields.Table) bool {
	return len(t.Columns) > 0 && !slices.ContainsFunc(t.Columns, func(c fields.Column) bool { return v.Field(employee, c.Field) < access.Edit })
}

func editsAny(v *access.Viewer, employee int64, t *fields.Table) bool {
	return slices.ContainsFunc(t.Columns, func(c fields.Column) bool { return v.Field(employee, c.Field) == access.Edit })
}

// Row is a row with what the reader may see of it.
type Row struct {
	ID       int64
	Employee int64
	Date     string
	Values   map[string]*string
	// Manager is the id behind reportsTo.
	Manager *string
	// EmployeeIDs holds raw employee IDs for custom person columns, keyed by column alias.
	EmployeeIDs map[string]string
	// Selected holds option labels for custom multilist columns, keyed by column alias.
	Selected map[string][]string
}

// Rows reads the rows of a table, oldest first. ids limits the employees, nil is everyone
// that v may see. Only someone who may change a table sees its rows for days to come:
// otherwise people would learn here that they are about to be dismissed. What v gets to see is
// noted in the log.
func Rows(ctx context.Context, db *pgxpool.Pool, v *access.Viewer, t *fields.Table, ids []int64) ([]Row, error) {
	if t.Custom {
		return customRows(ctx, db, v, t, ids)
	}
	columns := []string{t.Alias + ".id", t.Alias + ".employee_id", "to_char(" + t.Alias + ".starts, 'YYYY-MM-DD')"}
	for _, c := range t.Columns {
		columns = append(columns, c.Field.Select())
	}
	managed := t.Find("reportsTo") != nil
	if managed {
		columns = append(columns, t.Alias+".manager_id::text")
	}
	rows, err := db.Query(ctx, "SELECT "+strings.Join(columns, ", ")+" FROM "+t.SQL+" "+t.Alias+
		" WHERE $1::bigint[] IS NULL OR employee_id = ANY($1) ORDER BY employee_id, starts, id", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var opened access.Opened
	all := []Row{}
	for rows.Next() {
		row := Row{Values: map[string]*string{}}
		values := make([]*string, len(t.Columns))
		into := []any{&row.ID, &row.Employee, &row.Date}
		for i := range values {
			into = append(into, &values[i])
		}
		if managed {
			into = append(into, &row.Manager)
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		if !v.Sees(row.Employee) || row.Date > v.Today && !editsAny(v, row.Employee, t) {
			continue
		}
		for i, c := range t.Columns {
			if v.Field(row.Employee, c.Field) >= access.View {
				row.Values[c.Name] = values[i]
				if values[i] != nil {
					opened.Add(v, row.Employee, c.Field)
				}
			} else if c.Name == "reportsTo" {
				row.Manager = nil
			}
		}
		// A row with nothing to see would still tell its date.
		if len(row.Values) > 0 {
			all = append(all, row)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return all, opened.Save(ctx, db, v)
}

// flat is a row in the form of BambooHR's API.
func (r *Row) flat() map[string]any {
	flat := map[string]any{"id": strconv.FormatInt(r.ID, 10), "employeeId": strconv.FormatInt(r.Employee, 10)}
	if r.Date != "" {
		flat["date"] = r.Date
	}
	for name, value := range r.Values {
		flat[name] = value
	}
	return flat
}

func (s *Service) rows(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	t := v.Catalog.FindTable(r.PathValue("table"))
	if t == nil {
		return errTable
	}
	var ids []int64
	if r.PathValue("id") != "all" {
		id, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
		if err != nil {
			return err
		}
		ids = []int64{id}
	}
	found, err := Rows(r.Context(), s.DB, v, t, ids)
	if err != nil {
		return err
	}
	all := []map[string]any{}
	for i := range found {
		all = append(all, found[i].flat())
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

// lock keeps others from changing the same employee, and says that the employee changed.
func lock(ctx context.Context, tx pgx.Tx, employee int64) error {
	_, err := tx.Exec(ctx, "UPDATE employees SET changed_at = now() WHERE id = $1", employee)
	return err
}

// Append adds a row that has values and otherwise says what the row before it does. If that
// makes no difference it adds nothing. It returns what is wrong with the values.
func (s *Service) Append(ctx context.Context, tx pgx.Tx, employee int64, t *fields.Table, date string, values map[string]any) (map[string]string, error) {
	if err := lock(ctx, tx, employee); err != nil {
		return nil, err
	}
	before, _, err := rowAt(ctx, tx, t, "r.employee_id = $1 AND r.starts <= $2::text::date ORDER BY r.starts DESC, r.id DESC LIMIT 1", employee, date)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	row := rawRow{}
	for column, value := range before {
		row[column] = value
	}
	row["starts"] = &date
	wrong, err := s.read(ctx, tx, employee, t, values, row)
	if err != nil || len(wrong) > 0 {
		return wrong, err
	}
	if exists && row.equal(before, "starts") {
		return nil, nil
	}
	if circular, err := s.circular(ctx, tx, employee, row); err != nil || circular {
		return map[string]string{"reportsTo": "This person already reports to the employee."}, err
	}
	return nil, insert(ctx, tx, t, employee, row)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	t := v.Catalog.FindTable(r.PathValue("table"))
	if t == nil {
		return errTable
	}
	if t.Custom {
		return s.createCustom(w, r, v, t)
	}
	body, err := httpapi.Read[map[string]any](w, r)
	if err != nil {
		return err
	}
	employee, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to add.")
	}
	for name := range body {
		if c := t.Find(name); c != nil && v.Field(employee, c.Field) < access.Edit || !editsAny(v, employee, t) {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to add this.")
		}
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lock(r.Context(), tx, employee); err != nil {
			return err
		}
		row := rawRow{}
		wrong, err := s.read(r.Context(), tx, employee, t, body, row)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return wrongValues(wrong)
		}
		if circular, err := s.circular(r.Context(), tx, employee, row); err != nil {
			return err
		} else if circular {
			return wrongValues(map[string]string{"reportsTo": "This person already reports to the employee."})
		}
		return insert(r.Context(), tx, t, employee, row)
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

// change locks the row that the path names and lets do change it. What the row said before
// is kept.
func (s *Service) change(r *http.Request, v *access.Viewer, removed bool, do func(tx pgx.Tx, t *fields.Table, employee, id int64, row rawRow) (bool, error)) error {
	ctx := r.Context()
	t := v.Catalog.FindTable(r.PathValue("table"))
	if t == nil {
		return errTable
	}
	employee, err := v.Find(ctx, s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	if !editsAny(v, employee, t) || removed && !editsAll(v, employee, t) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to change this.")
	}
	id, ok := httpapi.ParseID(r.PathValue("rowId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no row with this id.")
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, employee); err != nil {
			return err
		}
		row, _, err := rowAt(ctx, tx, t, "r.id = $1 AND r.employee_id = $2", id, employee)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no row with this id.")
		}
		if err != nil {
			return err
		}
		before, err := shown(ctx, tx, t, id)
		if err != nil {
			return err
		}
		changed, err := do(tx, t, employee, id, row)
		if err != nil || !changed {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO history_changes (employee_id, table_name, row_id, removed, before, user_id) VALUES ($1, $2, $3, $4, $5, $6)",
			employee, t.Name, id, removed, before, v.User.ID)
		return err
	})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if t := v.Catalog.FindTable(r.PathValue("table")); t != nil && t.Custom {
		return s.updateCustom(w, r, v, t)
	}
	body, err := httpapi.Read[map[string]any](w, r)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	err = s.change(r, v, false, func(tx pgx.Tx, t *fields.Table, employee, id int64, row rawRow) (bool, error) {
		// What the person may not change is skipped, unless nothing is left.
		for name := range body {
			if c := t.Find(name); c != nil && v.Field(employee, c.Field) < access.Edit {
				delete(body, name)
			}
		}
		if len(body) == 0 {
			return false, httpapi.Fail(http.StatusForbidden, "You don't have permission to change this.")
		}
		before := rawRow{}
		for column, value := range row {
			before[column] = value
		}
		wrong, err := s.read(r.Context(), tx, employee, t, body, row)
		if err != nil {
			return false, err
		}
		if len(wrong) > 0 {
			return false, wrongValues(wrong)
		}
		if row.equal(before) {
			return false, nil
		}
		sets, values := []string{}, []any{id}
		for column, kind := range stored(t) {
			values = append(values, row[column])
			sets = append(sets, column+" = $"+strconv.Itoa(len(values))+"::text::"+kind)
		}
		if _, err := tx.Exec(r.Context(), "UPDATE "+t.SQL+" SET "+strings.Join(sets, ", ")+" WHERE id = $1", values...); err != nil {
			return false, err
		}
		if circular, err := s.circular(r.Context(), tx, employee, row); err != nil {
			return false, err
		} else if circular {
			return false, wrongValues(map[string]string{"reportsTo": "This person already reports to the employee."})
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if t := v.Catalog.FindTable(r.PathValue("table")); t != nil && t.Custom {
		return s.removeCustom(w, r, v, t)
	}
	err := s.change(r, v, true, func(tx pgx.Tx, t *fields.Table, _, id int64, _ rawRow) (bool, error) {
		_, err := tx.Exec(r.Context(), "DELETE FROM "+t.SQL+" WHERE id = $1", id)
		return true, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]bool{"success": true})
	return nil
}

// history is what the interface shows: every table with its rows, and what they said before.
func (s *Service) history(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	type column struct {
		Name     string   `json:"name"`
		Label    string   `json:"label,omitempty"`
		Field    string   `json:"field"`
		Type     string   `json:"type"`
		Required bool     `json:"required"`
		Editable bool     `json:"editable"`
		Options  []string `json:"options"`
	}
	type row struct {
		ID          string              `json:"id"`
		Date        string              `json:"date"`
		State       string              `json:"state"`
		Manager     *string             `json:"managerId"`
		EmployeeIDs map[string]string   `json:"employeeIds,omitempty"`
		Selected    map[string][]string `json:"selected,omitempty"`
		Values      map[string]*string  `json:"values"`
	}
	type change struct {
		Row     string             `json:"rowId"`
		Removed bool               `json:"removed"`
		By      *string            `json:"by"`
		At      time.Time          `json:"at"`
		Before  map[string]*string `json:"before"`
	}
	type table struct {
		Name    string   `json:"name"`
		Label   string   `json:"label,omitempty"`
		Kind    string   `json:"kind"`
		CanAdd  bool     `json:"canAdd"`
		Columns []column `json:"columns"`
		Rows    []row    `json:"rows"`
		Changes []change `json:"changes"`
	}
	options := map[string][]string{}
	rows, err := s.DB.Query(r.Context(), "SELECT list, name FROM list_options WHERE NOT archived ORDER BY lower(name)")
	if err != nil {
		return err
	}
	var list, name string
	if _, err = pgx.ForEachRow(rows, []any{&list, &name}, func() error {
		options[list] = append(options[list], name)
		return nil
	}); err != nil {
		return err
	}
	all := []table{}
	for _, t := range v.Catalog.Tables() {
		kind := t.Kind
		if kind == "" {
			kind = fields.HistoryTable
		}
		label := ""
		if t.Custom {
			label = t.Label
		}
		canEdit := canEditTable(v, t)
		one := table{Name: t.Name, Label: label, Kind: kind, CanAdd: canEdit && editsAll(v, employee, t), Columns: []column{}, Rows: []row{}, Changes: []change{}}
		for _, c := range t.Columns {
			level := v.Field(employee, c.Field)
			if level < access.View {
				continue
			}
			colLabel := ""
			if c.Field.Custom {
				colLabel = c.Field.Label
			}
			editable := canEdit && level == access.Edit
			shown := column{c.Name, colLabel, c.Field.Name, c.Field.Type, c.Field.Required, editable, append([]string{}, c.Field.Options...)}
			if c.Field.List && editable {
				shown.Options = append(shown.Options, options[c.Field.Name]...)
			}
			one.Columns = append(one.Columns, shown)
		}
		if len(one.Columns) == 0 {
			continue
		}
		found, err := Rows(r.Context(), s.DB, v, t, []int64{employee})
		if err != nil {
			return err
		}
		if t.IsGrid() {
			for _, f := range found {
				one.Rows = append(one.Rows, row{strconv.FormatInt(f.ID, 10), "", "", f.Manager, f.EmployeeIDs, f.Selected, f.Values})
			}
		} else {
			// Find the effective "current" row (latest date <= today, tie-break by id).
			var currentID int64
			currentDate := ""
			for _, f := range found {
				if f.Date <= v.Today && (f.Date > currentDate || (f.Date == currentDate && f.ID > currentID)) {
					currentDate = f.Date
					currentID = f.ID
				}
			}
			rowState := func(f Row) string {
				if f.Date > v.Today {
					return "future"
				}
				if f.ID == currentID {
					return "current"
				}
				return "past"
			}
			if t.Custom && tableSortColumn(t) != nil {
				for _, f := range found {
					one.Rows = append(one.Rows, row{strconv.FormatInt(f.ID, 10), f.Date, rowState(f), f.Manager, f.EmployeeIDs, f.Selected, f.Values})
				}
			} else {
				// Newest first.
				for _, f := range slices.Backward(found) {
					one.Rows = append(one.Rows, row{strconv.FormatInt(f.ID, 10), f.Date, rowState(f), f.Manager, f.EmployeeIDs, f.Selected, f.Values})
				}
			}
		}
		// Whoever can correct rows sees what they said before.
		if canEdit && editsAll(v, employee, t) {
			rows, err := s.DB.Query(r.Context(), `SELECT c.row_id::text, c.removed, u.name, c.changed_at, c.before FROM history_changes c
				LEFT JOIN users u ON u.id = c.user_id WHERE c.employee_id = $1 AND c.table_name = $2 ORDER BY c.id DESC LIMIT 100`, employee, t.Name)
			if err != nil {
				return err
			}
			var allowedBefore map[string]*fields.Field
			if t.Custom {
				allowedBefore = map[string]*fields.Field{}
				for _, col := range t.AllColumns {
					if v.Field(employee, col.Field) >= access.View {
						allowedBefore[col.Name] = col.Field
					}
				}
			}
			var beforeOpened access.Opened
			if one.Changes, err = pgx.AppendRows(one.Changes, rows, func(rows pgx.CollectableRow) (change, error) {
				var c change
				var before json.RawMessage
				err := rows.Scan(&c.Row, &c.Removed, &c.By, &c.At, &before)
				if err != nil {
					return c, err
				}
				var raw map[string]*string
				if err := json.Unmarshal(before, &raw); err != nil {
					return c, err
				}
				if t.Custom {
					filtered := map[string]*string{}
					for k, val := range raw {
						if k == "date" && !t.IsGrid() {
							filtered[k] = val
							continue
						}
						if colField := allowedBefore[k]; colField != nil {
							filtered[k] = val
							if val != nil {
								beforeOpened.Add(v, employee, colField)
							}
						}
					}
					c.Before = filtered
				} else {
					c.Before = raw
				}
				return c, nil
			}); err != nil {
				return err
			}
			// The rows can all be gone while this still shows them; archived sensitive columns
			// exposed in before are also noted in the log.
			if len(one.Changes) > 0 && len(found) == 0 {
				for _, c := range t.Columns {
					beforeOpened.Add(v, employee, c.Field)
				}
			}
			if err := beforeOpened.Save(r.Context(), s.DB, v); err != nil {
				return err
			}
		}
		all = append(all, one)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"tables": all})
	return nil
}

// SetManager says who an employee reports to from a day on. row is a row of that day that the
// same transaction added, or 0: it gets the manager, so that there aren't two rows for one day.
// It does nothing and returns false if the manager reports to the employee.
func (s *Service) SetManager(ctx context.Context, tx pgx.Tx, employee int64, date string, row, manager int64) (bool, error) {
	id := strconv.FormatInt(manager, 10)
	if row == 0 {
		wrong, err := s.Append(ctx, tx, employee, fields.FindTable("jobInfo"), date, map[string]any{"reportsTo": id})
		return len(wrong) == 0, err
	}
	if circular, err := s.circular(ctx, tx, employee, rawRow{"starts": &date, "manager_id": &id}); err != nil || circular {
		return false, err
	}
	_, err := tx.Exec(ctx, "UPDATE job_rows SET manager_id = $1 WHERE id = $2 AND employee_id = $3", manager, row, employee)
	return err == nil, err
}
