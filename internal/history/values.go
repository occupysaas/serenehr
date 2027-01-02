package history

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// rawRow is a row as the database has it: columns with their values as text.
type rawRow map[string]*string

// gone is the column that says that the manager of a row was deleted. In a rawRow it is either
// true or nil.
const gone = "manager_gone"

// place is the SQL for a value of a column.
func place(column, kind string, n int) string {
	text := "$" + strconv.Itoa(n) + "::text::" + kind
	if column == gone {
		text = "coalesce(" + text + ", false)"
	}
	return text
}

// stored are the database's columns of a table, with their types.
func stored(t *fields.Table) map[string]string {
	all := map[string]string{"starts": "date"}
	for _, c := range t.Columns {
		switch {
		case c.Field.List:
			all[c.Field.Column] = "bigint"
		case c.Field.Type == fields.Person:
			all[c.Field.Column], all[gone] = "bigint", "boolean"
		case c.Field.Type == fields.Money:
			all[c.Field.Column] = "numeric"
			all["currency"] = "text"
		default:
			all[c.Field.Column] = "text"
		}
	}
	return all
}

var amount = regexp.MustCompile(`^(\d{1,12})(?:\.(\d{0,4}))?(?:\s*([A-Za-z]{3}))?$`)

// parseMoney reads 52000, "52000.00 USD" or {"value": "52000", "currency": "USD"}. The
// currency is empty if there is none.
func parseMoney(value any) (rate, currency string, ok bool) {
	var given string
	switch value := value.(type) {
	case float64:
		given = strconv.FormatFloat(value, 'f', -1, 64)
	case string:
		given = strings.TrimSpace(value)
	case map[string]any:
		number := value["value"]
		if number == nil {
			number = value["amount"]
		}
		if _, nested := number.(map[string]any); nested {
			return "", "", false
		}
		rate, _, ok = parseMoney(number)
		currency, _ = value["currency"].(string)
		given = rate + " " + currency
		if !ok {
			return "", "", false
		}
	}
	m := amount.FindStringSubmatch(strings.TrimSpace(given))
	if m == nil {
		return "", "", false
	}
	for len(m[2]) < 2 {
		m[2] += "0"
	}
	return m[1] + "." + m[2], strings.ToUpper(m[3]), true
}

// read checks the values for columns of t and puts them into row.
func (s *Service) read(ctx context.Context, tx pgx.Tx, employee int64, t *fields.Table, values map[string]any, row rawRow) (map[string]string, error) {
	wrong := map[string]string{}
	seen := map[*fields.Field]bool{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if name == "date" {
			text, _ := values[name].(string)
			if !fields.ValidDate(text) {
				wrong[name] = "It must be a date such as 2026-12-31."
			}
			row["starts"] = &text
			continue
		}
		c := t.Find(name)
		if c == nil {
			wrong[name] = "This table doesn't have it."
			continue
		}
		f := c.Field
		if seen[f] {
			wrong[name] = "It was sent twice, under two names."
			continue
		}
		seen[f] = true
		if f.Type == fields.Money && values[name] != nil && values[name] != "" {
			rate, currency, ok := parseMoney(values[name])
			if !ok {
				wrong[name] = "It must be an amount such as 52000.00 USD."
				continue
			}
			if currency == "" {
				currency = s.Company.Money()
				if row["currency"] != nil {
					currency = *row["currency"]
				}
			}
			row[f.Column], row["currency"] = &rate, &currency
			continue
		}
		text, ok := httpapi.Text(values[name])
		if !ok {
			wrong[name] = "It must be text."
			continue
		}
		var problem string
		var err error
		switch {
		case f.Type == fields.Person && text != nil && *text == fields.Redacted && row[gone] != nil:
			// Who was deleted stays where they were.
		case text == nil || strings.TrimSpace(*text) == "":
			row[f.Column] = nil
			if f.Type == fields.Person {
				row[gone] = nil
			}
		case f.List:
			row[f.Column], problem, err = option(ctx, tx, f, strings.TrimSpace(*text), row[f.Column])
		case f.Type == fields.Person:
			row[f.Column], problem, err = manager(ctx, tx, employee, strings.TrimSpace(*text))
			row[gone] = nil
		default:
			row[f.Column], problem = f.Clean(text)
		}
		if err != nil {
			return nil, err
		}
		if problem != "" {
			wrong[name] = problem
		}
	}
	if row["starts"] == nil {
		wrong["date"] = "It is missing."
	}
	for _, c := range t.Columns {
		if c.Field.Required && row[c.Field.Column] == nil && wrong[c.Name] == "" && wrong[c.Field.Name] == "" {
			wrong[c.Name] = "It is missing."
		}
	}
	return wrong, nil
}

// option finds a choice by its name. An archived one can only stay where it is.
func option(ctx context.Context, tx pgx.Tx, f *fields.Field, name string, now *string) (*string, string, error) {
	var id string
	var archived bool
	err := tx.QueryRow(ctx, "SELECT id::text, archived FROM list_options WHERE list = $1 AND lower(name) = lower($2)", f.Name, name).Scan(&id, &archived)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && archived && (now == nil || *now != id) {
		return nil, "The list doesn't have this option.", nil
	}
	return &id, "", err
}

// manager finds an employee by id, or by the name if only one has it.
func manager(ctx context.Context, tx pgx.Tx, employee int64, text string) (*string, string, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM employees e WHERE redacted_at IS NULL AND (id::text = $1
		OR lower(coalesce(preferred_name, first_name) || ' ' || last_name) = lower($1) OR lower(first_name || ' ' || last_name) = lower($1)) LIMIT 2`, text)
	if err != nil {
		return nil, "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, "", err
	}
	switch {
	case len(ids) == 0:
		return nil, "There is no employee with this id or name.", nil
	case len(ids) > 1:
		return nil, "More than one employee has this name. Use the id.", nil
	case ids[0] == employee:
		return nil, "Nobody can report to themselves.", nil
	}
	id := strconv.FormatInt(ids[0], 10)
	return &id, "", nil
}

// circular says whether the employee's manager would report to the employee, on the day
// that the row starts or today, whichever is later.
func (s *Service) circular(ctx context.Context, tx pgx.Tx, employee int64, row rawRow) (bool, error) {
	if row["manager_id"] == nil {
		return false, nil
	}
	day := max(*row["starts"], s.Company.Today())
	var found bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE up (id) AS (
			SELECT $1::bigint
			UNION
			SELECT (SELECT r.manager_id FROM job_rows r WHERE r.employee_id = up.id AND r.starts <= $3::date ORDER BY r.starts DESC, r.id DESC LIMIT 1)
			FROM up WHERE up.id <> $2 AND up.id IS NOT NULL)
		SELECT EXISTS (SELECT FROM up WHERE id = $2)`, *row["manager_id"], employee, day).Scan(&found)
	return found, err
}

// rowAt reads a row as the database has it. where is on r.
func rowAt(ctx context.Context, tx pgx.Tx, t *fields.Table, where string, args ...any) (rawRow, int64, error) {
	columns := slices.Sorted(maps.Keys(stored(t)))
	texts := []string{"r.id"}
	for _, c := range columns {
		texts = append(texts, "r."+c+"::text")
	}
	var id int64
	values := make([]*string, len(columns))
	into := []any{&id}
	for i := range values {
		into = append(into, &values[i])
	}
	err := tx.QueryRow(ctx, "SELECT "+strings.Join(texts, ", ")+" FROM "+t.SQL+" r WHERE "+where, args...).Scan(into...)
	row := rawRow{}
	for i, c := range columns {
		row[c] = values[i]
	}
	if row[gone] != nil && *row[gone] == "false" {
		row[gone] = nil
	}
	return row, id, err
}

func same(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

func (r rawRow) equal(other rawRow, but ...string) bool {
	for c, value := range r {
		if !slices.Contains(but, c) && !same(value, other[c]) {
			return false
		}
	}
	return true
}

func insert(ctx context.Context, tx pgx.Tx, t *fields.Table, employee int64, row rawRow) (id int64, err error) {
	names, places, values := []string{"employee_id"}, []string{"$1"}, []any{employee}
	for column, kind := range stored(t) {
		names = append(names, column)
		values = append(values, row[column])
		places = append(places, place(column, kind, len(values)))
	}
	err = tx.QueryRow(ctx, "INSERT INTO "+t.SQL+" ("+strings.Join(names, ", ")+") VALUES ("+strings.Join(places, ", ")+") RETURNING id", values...).Scan(&id)
	return id, err
}

// shown reads what a row says, as people see it.
func shown(ctx context.Context, tx pgx.Tx, t *fields.Table, id int64) (json.RawMessage, error) {
	var text json.RawMessage
	pairs := []string{"'date', to_char(" + t.Alias + ".starts, 'YYYY-MM-DD')"}
	for _, c := range t.Columns {
		pairs = append(pairs, "'"+c.Name+"', "+c.Field.Select())
	}
	err := tx.QueryRow(ctx, "SELECT jsonb_build_object("+strings.Join(pairs, ", ")+") FROM "+t.SQL+" "+t.Alias+" WHERE id = $1", id).Scan(&text)
	return text, err
}
