package history

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Stored is a row of any table as it is kept: choices and people by our ids, amounts as in
// "52000.00 USD". An empty column isn't in Values, and Date is empty in a table without days.
type Stored struct {
	ID     int64
	Date   string
	Values map[string]string // by the names of columns
}

// Stored reads the rows of an employee, oldest first, as today's row is found.
func (s *Service) Stored(ctx context.Context, tx pgx.Tx, employee int64, t *fields.Table) ([]Stored, error) {
	return stores(ctx, tx, t, "r.employee_id = $1", employee)
}

func stores(ctx context.Context, tx pgx.Tx, t *fields.Table, where string, args ...any) ([]Stored, error) {
	from, values := t.SQL+" r", "r.values"
	if t.Custom {
		from = "custom_table_rows r"
		args = append(args, t.ID)
		where += " AND r.table_id = $" + itoa(len(args))
	} else {
		var pairs []string
		for _, c := range t.Columns {
			column := "r." + c.Field.Column + "::text"
			if c.Field.Type == fields.Money {
				column += " || ' ' || r.currency"
			}
			if c.Field.Type == fields.Person {
				column = "CASE WHEN r.manager_gone THEN '" + fields.Redacted + "' ELSE " + column + " END"
			}
			pairs = append(pairs, "'"+c.Name+"', "+column)
		}
		values = "jsonb_build_object(" + strings.Join(pairs, ", ") + ")"
	}
	rows, err := tx.Query(ctx, "SELECT r.id, coalesce(to_char(r.starts, 'YYYY-MM-DD'), ''), jsonb_strip_nulls("+values+") FROM "+from+
		" WHERE "+where+" ORDER BY r.starts, r.id", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Stored, error) {
		var one Stored
		var text []byte
		if err := row.Scan(&one.ID, &one.Date, &text); err != nil {
			return one, err
		}
		if err := json.Unmarshal(text, &one.Values); err != nil {
			return one, err
		}
		maps.DeleteFunc(one.Values, func(_, value string) bool { return value == "" })
		return one, nil
	})
}

// Put makes a row be exactly as given, for a copy of somebody else's history. row 0 adds one,
// also if it says the same as the row before, and takes nothing from that one. Otherwise it
// corrects that row, where a column that isn't in values stays. nil empties a column.
//
// Values are as in Stored, and choices and people aren't looked up: the caller has our ids, and
// has asked whether v may. Nobody looks at circles of managers here.
func (s *Service) Put(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64, date string, values map[string]*string) (id int64, changed bool, problems map[string]string, err error) {
	before := Stored{}
	if row != 0 {
		found, err := stores(ctx, tx, t, "r.id = $1 AND r.employee_id = $2", row, employee)
		if err != nil {
			return 0, false, nil, err
		}
		if len(found) == 0 {
			return 0, false, nil, pgx.ErrNoRows
		}
		before = found[0]
	}
	after, wrong := s.apply(t, before, date, values)
	if len(wrong) > 0 {
		return 0, false, wrong, nil
	}
	if row != 0 && before.Date == after.Date && maps.Equal(before.Values, after.Values) {
		return row, false, nil, nil
	}
	if err := lock(ctx, tx, employee); err != nil {
		return 0, false, nil, err
	}
	if row != 0 {
		if err := s.keep(ctx, tx, v, employee, t, row, false); err != nil {
			return 0, false, nil, err
		}
	}
	id, err = write(ctx, tx, t, employee, row, after)
	return id, err == nil, nil, err
}

// apply is a row after a change, or what is wrong with it.
func (s *Service) apply(t *fields.Table, before Stored, date string, values map[string]*string) (Stored, map[string]string) {
	after := Stored{Date: date, Values: maps.Clone(before.Values)}
	if after.Values == nil {
		after.Values = map[string]string{}
	}
	wrong := map[string]string{}
	switch {
	case t.IsGrid():
		after.Date = ""
	case date == "":
		wrong["date"] = "It is missing."
	case !fields.ValidDate(date):
		wrong["date"] = "It must be a date such as 2026-12-31."
	}
	for name, value := range values {
		c := t.Find(name)
		if c == nil {
			wrong[name] = "This table doesn't have it."
			continue
		}
		if value == nil || strings.TrimSpace(*value) == "" {
			delete(after.Values, c.Name)
			continue
		}
		f := c.Field
		switch {
		case f.IsMoney():
			amount, ok := fields.CleanMoney(*value, s.Company.Money())
			if !ok {
				wrong[c.Name] = "It must be an amount such as 52000.00 USD."
			}
			after.Values[c.Name] = amount
		case f.List, f.IsPerson():
			after.Values[c.Name] = *value
		default:
			clean, problem := f.Clean(value)
			if problem != "" {
				wrong[c.Name] = problem
			} else if clean != nil {
				after.Values[c.Name] = *clean
			}
		}
	}
	for _, c := range t.Columns {
		if c.Field.Required && after.Values[c.Name] == "" && wrong[c.Name] == "" {
			wrong[c.Name] = "It is missing."
		}
	}
	return after, wrong
}

// Same says whether Put would change nothing in a row that is there.
func (s *Service) Same(t *fields.Table, here Stored, date string, values map[string]*string) bool {
	after, wrong := s.apply(t, here, date, values)
	return len(wrong) == 0 && here.Date == after.Date && maps.Equal(here.Values, after.Values)
}

// Become makes a row say exactly this, also in columns that are archived. What it said is kept,
// unless the row was only just added.
func (s *Service) Become(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64, to Stored, keep bool) error {
	if err := lock(ctx, tx, employee); err != nil {
		return err
	}
	if keep {
		if err := s.keep(ctx, tx, v, employee, t, row, false); err != nil {
			return err
		}
	}
	_, err := write(ctx, tx, t, employee, row, to)
	return err
}

// mayGo asks whether a row can be deleted now.
func (s *Service) mayGo(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64) error {
	table, kind := t.SQL, guard.Job
	switch {
	case t.Custom:
		table, kind = "custom_table_rows", guard.Custom
	case t.Name == "compensation":
		kind = guard.Pay
	}
	return guard.At(s.Company, v.Today).Allow(ctx, tx, employee, guard.Made{SQL: "(SELECT coalesce({made_at}, starts) FROM " + table + " WHERE id = $1)", Args: []any{row}}, kind)
}

// Take removes a row and keeps what it said. It doesn't ask whether the row has to be kept,
// because that isn't so if another one has the same: see MayTake.
func (s *Service) Take(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64) error {
	if err := lock(ctx, tx, employee); err != nil {
		return err
	}
	if err := s.keep(ctx, tx, v, employee, t, row, true); err != nil {
		return err
	}
	table := t.SQL
	if t.Custom {
		table = "custom_table_rows"
	}
	_, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE id = $1 AND employee_id = $2", row, employee)
	return err
}

// MayTake says whether the rules for keeping records let a row go.
func (s *Service) MayTake(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64) (bool, error) {
	err := s.mayGo(ctx, tx, v, employee, t, row)
	if guard.Refused(err) {
		return false, nil
	}
	return err == nil, err
}

// keep notes what a row says before it is corrected or removed.
func (s *Service) keep(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64, removed bool) error {
	var before json.RawMessage
	found, err := stores(ctx, tx, t, "r.id = $1", row)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return pgx.ErrNoRows
	}
	if t.Custom {
		before, err = formatCustomBefore(ctx, tx, t, &found[0].Date, found[0].Values)
		if err != nil {
			return err
		}
	} else if before, err = shown(ctx, tx, t, row); err != nil {
		return err
	}
	return noteChange(ctx, tx, v, employee, t, row, removed, before, peopleIn(t, found[0].Values))
}

// peopleIn are the numbers of the people in a row, by the names of columns.
func peopleIn(t *fields.Table, values map[string]string) map[string]string {
	all := map[string]string{}
	columns := t.Columns
	if t.Custom {
		columns = t.AllColumns
	}
	for _, c := range columns {
		if id := values[c.Name]; c.Field.IsPerson() && id != "" && id != fields.Redacted {
			all[c.Name] = id
		}
	}
	return all
}

// noteChange keeps what a row said. It has names as people saw them then. people are their
// numbers, so that the right name can go if somebody is deleted.
func noteChange(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, t *fields.Table, row int64, removed bool, before json.RawMessage, people map[string]string) error {
	_, err := tx.Exec(ctx, "INSERT INTO history_changes (employee_id, table_name, row_id, removed, before, user_id, people) VALUES ($1, $2, $3, $4, $5, $6, $7)",
		employee, t.Name, row, removed, before, v.User.ID, people)
	return err
}

// write adds a row, or replaces it if row isn't 0.
func write(ctx context.Context, tx pgx.Tx, t *fields.Table, employee, row int64, to Stored) (id int64, err error) {
	if t.Custom {
		var starts *string
		if to.Date != "" {
			starts = &to.Date
		}
		values, err := json.Marshal(to.Values)
		if err != nil {
			return 0, err
		}
		if row == 0 {
			err = tx.QueryRow(ctx, "INSERT INTO custom_table_rows (table_id, employee_id, starts, values) VALUES ($1, $2, $3::text::date, $4::jsonb) RETURNING id",
				t.ID, employee, starts, values).Scan(&id)
			return id, err
		}
		_, err = tx.Exec(ctx, "UPDATE custom_table_rows SET starts = $2::text::date, values = $3::jsonb, updated_at = now() WHERE id = $1", row, starts, values)
		return row, err
	}
	raw := rawRow{"starts": &to.Date}
	for _, c := range t.Columns {
		value, ok := to.Values[c.Name]
		if !ok {
			continue
		}
		if c.Field.Type == fields.Money {
			amount, currency, _ := strings.Cut(value, " ")
			raw[c.Field.Column], raw["currency"] = &amount, &currency
			continue
		}
		if c.Field.Type == fields.Person && value == fields.Redacted {
			yes := "true"
			raw[gone] = &yes
			continue
		}
		raw[c.Field.Column] = &value
	}
	if row == 0 {
		return insert(ctx, tx, t, employee, raw)
	}
	return row, replace(ctx, tx, t, row, raw)
}

func itoa(n int) string { return strconv.Itoa(n) }

// replace writes every column of a row.
func replace(ctx context.Context, tx pgx.Tx, t *fields.Table, id int64, row rawRow) error {
	sets, values := []string{}, []any{id}
	kinds := stored(t)
	for _, column := range slices.Sorted(maps.Keys(kinds)) {
		values = append(values, row[column])
		sets = append(sets, column+" = "+place(column, kinds[column], len(values)))
	}
	_, err := tx.Exec(ctx, "UPDATE "+t.SQL+" SET "+strings.Join(sets, ", ")+" WHERE id = $1", values...)
	return err
}
