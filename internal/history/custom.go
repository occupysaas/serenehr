package history

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

func canEditTable(v *access.Viewer, t *fields.Table) bool {
	return !t.Custom || t.AllowEdits || v.User.Administrator
}

func tableSortColumn(t *fields.Table) *fields.Column {
	for i := range t.Columns {
		if t.Columns[i].Field.SortField {
			return &t.Columns[i]
		}
	}
	return nil
}

func compareCustomCell(f *fields.Field, a, b *string, desc bool) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	result := 0
	switch f.Type {
	case fields.Dollar, fields.Money:
		x, curA, _ := strings.Cut(*a, " ")
		y, curB, _ := strings.Cut(*b, " ")
		if result = strings.Compare(curA, curB); result == 0 {
			m, ok1 := new(big.Rat).SetString(x)
			n, ok2 := new(big.Rat).SetString(y)
			if ok1 && ok2 {
				result = m.Cmp(n)
			}
		}
	case fields.Int, fields.Percentage:
		m, ok1 := new(big.Rat).SetString(*a)
		n, ok2 := new(big.Rat).SetString(*b)
		if ok1 && ok2 {
			result = m.Cmp(n)
		} else {
			result = strings.Compare(strings.ToLower(*a), strings.ToLower(*b))
		}
	default:
		result = strings.Compare(strings.ToLower(*a), strings.ToLower(*b))
	}
	if desc {
		return -result
	}
	return result
}

func customRows(ctx context.Context, db *pgxpool.Pool, v *access.Viewer, t *fields.Table, ids []int64) ([]Row, error) {
	if len(t.Columns) == 0 {
		return []Row{}, nil
	}
	needOptions, needEmployees := false, false
	for _, c := range t.Columns {
		if c.Field.IsList() {
			needOptions = true
		}
		if c.Field.IsPerson() {
			needEmployees = true
		}
	}
	lookup, err := fields.LoadValueLookup(ctx, db, needOptions, needEmployees)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id, employee_id, coalesce(to_char(starts, 'YYYY-MM-DD'), ''), values
		FROM custom_table_rows
		WHERE table_id = $1 AND ($2::bigint[] IS NULL OR employee_id = ANY($2))
		ORDER BY employee_id, starts NULLS LAST, id`, t.ID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var opened access.Opened
	all := []Row{}
	for rows.Next() {
		row := Row{Values: map[string]*string{}}
		var rawJSON []byte
		if err := rows.Scan(&row.ID, &row.Employee, &row.Date, &rawJSON); err != nil {
			return nil, err
		}
		if !v.Sees(row.Employee) {
			continue
		}
		if !t.IsGrid() && row.Date > v.Today && !(canEditTable(v, t) && editsAny(v, row.Employee, t)) {
			continue
		}
		storedVals := map[string]string{}
		if len(rawJSON) > 0 {
			if err := json.Unmarshal(rawJSON, &storedVals); err != nil {
				return nil, err
			}
		}
		for _, c := range t.Columns {
			if v.Field(row.Employee, c.Field) >= access.View {
				if raw, ok := storedVals[c.Name]; ok && raw != "" {
					formatted := lookup.FormatStored(c.Field, raw)
					row.Values[c.Name] = formatted
					if formatted != nil {
						opened.Add(v, row.Employee, c.Field)
					}
					if c.Field.IsPerson() {
						if row.EmployeeIDs == nil {
							row.EmployeeIDs = map[string]string{}
						}
						row.EmployeeIDs[c.Name] = raw
					}
					if c.Field.Type == fields.MultiList {
						if row.Selected == nil {
							row.Selected = map[string][]string{}
						}
						row.Selected[c.Name] = lookup.FormatStoredList(c.Field, raw)
					}
				} else {
					row.Values[c.Name] = nil
				}
			}
		}
		if len(row.Values) > 0 {
			all = append(all, row)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortCol := tableSortColumn(t)
	desc := t.SortDirection == "desc"
	if sortCol != nil || (t.IsGrid() && desc) {
		for start := 0; start < len(all); {
			empID := all[start].Employee
			end := start + 1
			for end < len(all) && all[end].Employee == empID {
				end++
			}
			group := all[start:end]
			if sortCol != nil && v.Field(empID, sortCol.Field) >= access.View {
				slices.SortStableFunc(group, func(a, b Row) int {
					if c := compareCustomCell(sortCol.Field, a.Values[sortCol.Name], b.Values[sortCol.Name], desc); c != 0 {
						return c
					}
					if c := cmp.Compare(a.Date, b.Date); c != 0 {
						return c
					}
					return cmp.Compare(a.ID, b.ID)
				})
			} else if t.IsGrid() && desc {
				slices.Reverse(group)
			}
			start = end
		}
	}
	return all, opened.Save(ctx, db, v)
}

func (s *Service) readCustomRow(ctx context.Context, tx pgx.Tx, v *access.Viewer, t *fields.Table, body map[string]any, starts *string, current map[string]string) (*string, map[string]string, map[string]string, error) {
	wrong := map[string]string{}
	seen := map[*fields.Field]bool{}
	next := maps.Clone(current)
	if next == nil {
		next = map[string]string{}
	}
	defaultCurrency := "USD"
	if s.Company != nil {
		defaultCurrency = s.Company.Money()
	}
	for _, name := range slices.Sorted(maps.Keys(body)) {
		if name == "date" {
			if t.IsGrid() {
				if body[name] != nil && body[name] != "" {
					wrong[name] = "This table doesn't use effective dates."
				}
				continue
			}
			text, _ := body[name].(string)
			if !fields.ValidDate(text) {
				wrong[name] = "It must be a date such as 2026-12-31."
				continue
			}
			starts = &text
			continue
		}
		c := t.Find(name)
		if c == nil {
			wrong[name] = "This table doesn't have it."
			continue
		}
		if seen[c.Field] {
			wrong[name] = "It was sent twice, under two names."
			continue
		}
		seen[c.Field] = true
		var existing *string
		if prev, ok := current[c.Name]; ok && prev != "" {
			existing = &prev
		}
		clean, problem, err := fields.CleanCustomWrite(ctx, tx, c.Field, body[name], existing, defaultCurrency, v.Today, v.CanReference)
		if err != nil {
			return nil, nil, nil, err
		}
		if problem != "" {
			wrong[name] = problem
			continue
		}
		if clean == nil {
			delete(next, c.Name)
		} else {
			next[c.Name] = *clean
		}
	}
	if !t.IsGrid() && starts == nil {
		wrong["date"] = "It is missing."
	}
	for _, c := range t.Columns {
		if c.Field.Required && next[c.Name] == "" && wrong[c.Name] == "" && wrong[c.Field.Name] == "" {
			wrong[c.Name] = "It is missing."
		}
	}
	return starts, next, wrong, nil
}

// formatCustomBefore says what a row held, also in archived columns: deleting it removes those too.
func formatCustomBefore(ctx context.Context, tx pgx.Tx, t *fields.Table, starts *string, storedVals map[string]string) (json.RawMessage, error) {
	needOptions, needEmployees := false, false
	for _, c := range t.AllColumns {
		if c.Field.IsList() {
			needOptions = true
		}
		if c.Field.IsPerson() {
			needEmployees = true
		}
	}
	lookup, err := fields.LoadValueLookup(ctx, tx, needOptions, needEmployees)
	if err != nil {
		return nil, err
	}
	out := map[string]*string{}
	if !t.IsGrid() && starts != nil {
		out["date"] = starts
	}
	for _, c := range t.AllColumns {
		if raw, ok := storedVals[c.Name]; ok && raw != "" {
			out[c.Name] = lookup.FormatStored(c.Field, raw)
		} else if t.Find(c.Name) != nil {
			out[c.Name] = nil
		}
	}
	return json.Marshal(out)
}

func (s *Service) createCustom(w http.ResponseWriter, r *http.Request, v *access.Viewer, t *fields.Table) error {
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
	if !canEditTable(v, t) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to add this.")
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
		var dbKind string
		err := tx.QueryRow(r.Context(), `SELECT kind FROM custom_tables WHERE id = $1 AND NOT archived FOR SHARE`, t.ID).Scan(&dbKind)
		if errors.Is(err, pgx.ErrNoRows) {
			return errTable
		}
		if err != nil {
			return err
		}
		if dbKind != t.Kind {
			return httpapi.Fail(http.StatusConflict, "The table changed while you were adding a row. Try again.")
		}
		starts, vals, wrong, err := s.readCustomRow(r.Context(), tx, v, t, body, nil, nil)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return wrongValues(wrong)
		}
		encoded, err := json.Marshal(vals)
		if err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `INSERT INTO custom_table_rows (table_id, employee_id, starts, values)
			VALUES ($1, $2, $3::text::date, $4::jsonb)`, t.ID, employee, starts, encoded)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

func (s *Service) changeCustom(r *http.Request, v *access.Viewer, t *fields.Table, removed bool, do func(tx pgx.Tx, employee, id int64, starts *string, stored map[string]string) (bool, error)) error {
	ctx := r.Context()
	employee, err := v.Find(ctx, s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	if !canEditTable(v, t) || !editsAny(v, employee, t) || removed && !editsAll(v, employee, t) {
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
		var starts *string
		var rawJSON []byte
		err := tx.QueryRow(ctx, `SELECT to_char(starts, 'YYYY-MM-DD'), values FROM custom_table_rows
			WHERE id = $1 AND table_id = $2 AND employee_id = $3`, id, t.ID, employee).Scan(&starts, &rawJSON)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no row with this id.")
		}
		if err != nil {
			return err
		}
		storedVals := map[string]string{}
		if len(rawJSON) > 0 {
			if err := json.Unmarshal(rawJSON, &storedVals); err != nil {
				return err
			}
		}
		before, err := formatCustomBefore(ctx, tx, t, starts, storedVals)
		if err != nil {
			return err
		}
		changed, err := do(tx, employee, id, starts, storedVals)
		if err != nil || !changed {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO history_changes (employee_id, table_name, row_id, removed, before, user_id) VALUES ($1, $2, $3, $4, $5, $6)",
			employee, t.Name, id, removed, before, v.User.ID)
		return err
	})
}

func (s *Service) updateCustom(w http.ResponseWriter, r *http.Request, v *access.Viewer, t *fields.Table) error {
	body, err := httpapi.Read[map[string]any](w, r)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	err = s.changeCustom(r, v, t, false, func(tx pgx.Tx, employee, id int64, starts *string, storedVals map[string]string) (bool, error) {
		for name := range body {
			if c := t.Find(name); c != nil && v.Field(employee, c.Field) < access.Edit {
				delete(body, name)
			}
		}
		if len(body) == 0 {
			return false, httpapi.Fail(http.StatusForbidden, "You don't have permission to change this.")
		}
		nextStarts, nextVals, wrong, err := s.readCustomRow(r.Context(), tx, v, t, body, starts, storedVals)
		if err != nil {
			return false, err
		}
		if len(wrong) > 0 {
			return false, wrongValues(wrong)
		}
		if same(starts, nextStarts) && maps.Equal(storedVals, nextVals) {
			return false, nil
		}
		encoded, err := json.Marshal(nextVals)
		if err != nil {
			return false, err
		}
		_, err = tx.Exec(r.Context(), `UPDATE custom_table_rows SET starts = $2::text::date, values = $3::jsonb, updated_at = now() WHERE id = $1`,
			id, nextStarts, encoded)
		return err == nil, err
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

func (s *Service) removeCustom(w http.ResponseWriter, r *http.Request, v *access.Viewer, t *fields.Table) error {
	err := s.changeCustom(r, v, t, true, func(tx pgx.Tx, _, id int64, _ *string, _ map[string]string) (bool, error) {
		_, err := tx.Exec(r.Context(), "DELETE FROM custom_table_rows WHERE id = $1", id)
		return true, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]bool{"success": true})
	return nil
}
