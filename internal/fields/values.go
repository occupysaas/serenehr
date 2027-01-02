package fields

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Slug turns a display label into a lowercase ASCII identifier segment suitable for
// custom_<slug> or custom_table_<slug> names. Returns empty string if no ASCII characters exist.
func Slug(label string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevUnderscore = false
		default:
			if b.Len() > 0 && !prevUnderscore {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	s := strings.Trim(b.String(), "_")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "_")
	}
	return s
}

// ParseMoneyAny reads 52000, "52000.00 USD" or {"value": "52000", "currency": "USD"}.
func ParseMoneyAny(value any, defaultCurrency string) (string, bool) {
	switch v := value.(type) {
	case float64:
		return CleanMoney(strconv.FormatFloat(v, 'f', -1, 64), defaultCurrency)
	case int:
		return CleanMoney(strconv.Itoa(v), defaultCurrency)
	case int64:
		return CleanMoney(strconv.FormatInt(v, 10), defaultCurrency)
	case json.Number:
		return CleanMoney(v.String(), defaultCurrency)
	case string:
		return CleanMoney(v, defaultCurrency)
	case map[string]any:
		num := v["value"]
		if num == nil {
			num = v["amount"]
		}
		if num == nil {
			return "", false
		}
		if _, nested := num.(map[string]any); nested {
			return "", false
		}
		cur, _ := v["currency"].(string)
		if cur == "" {
			cur = defaultCurrency
		}
		return ParseMoneyAny(num, cur)
	default:
		return "", false
	}
}

// ParseMultiListInput turns a JSON array of strings/numbers, a JSON-encoded array string, or a
// single non-empty string into trimmed tokens. String values are NOT split on commas so option
// names containing commas (e.g. "Sales, Europe") stay intact.
func ParseMultiListInput(value any) ([]string, bool) {
	switch v := value.(type) {
	case nil:
		return nil, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, true
		}
		if strings.HasPrefix(s, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(s), &arr); err == nil {
				out := []string{}
				for _, item := range arr {
					if item = strings.TrimSpace(item); item != "" {
						out = append(out, item)
					}
				}
				return out, true
			}
		}
		return []string{s}, true
	case []any:
		out := []string{}
		for _, item := range v {
			switch x := item.(type) {
			case string:
				if x = strings.TrimSpace(x); x != "" {
					out = append(out, x)
				}
			case float64:
				out = append(out, strconv.FormatFloat(x, 'f', -1, 64))
			case json.Number:
				out = append(out, x.String())
			default:
				return nil, false
			}
		}
		return out, true
	case []string:
		out := []string{}
		for _, item := range v {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// DBReader is a pool or transaction supporting Query and QueryRow.
type DBReader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// EmployeeChecker says whether the viewer may reference employee id (inDirectory is true when
// that employee is active and has started on or before today).
type EmployeeChecker func(id int64, inDirectory bool) bool

// CleanCustomWrite validates raw (from JSON) for custom field f and returns the canonical
// stored text (nil if empty) or a user-facing validation problem. existing is the currently
// stored canonical value, so an archived list option or a colleague who has left since can stay.
func CleanCustomWrite(ctx context.Context, db DBReader, f *Field, raw any, existing *string, defaultCurrency, today string, canRef EmployeeChecker) (*string, string, error) {
	if raw == nil {
		if f.Required {
			return nil, "It can't be empty.", nil
		}
		return nil, "", nil
	}

	switch f.Type {
	case Checkbox:
		switch v := raw.(type) {
		case bool:
			s := strconv.FormatBool(v)
			return &s, "", nil
		case string:
			clean, problem := f.Clean(&v)
			return clean, problem, nil
		default:
			return nil, "It must be true or false.", nil
		}

	case Dollar, Money:
		if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
			if f.Required {
				return nil, "It can't be empty.", nil
			}
			return nil, "", nil
		}
		clean, ok := ParseMoneyAny(raw, defaultCurrency)
		if !ok {
			return nil, "It must be an amount such as 52000.00 USD.", nil
		}
		return &clean, "", nil

	case List:
		text, ok := rawToText(raw)
		if !ok {
			return nil, "It must be text.", nil
		}
		if text == nil || strings.TrimSpace(*text) == "" {
			if f.Required {
				return nil, "It can't be empty.", nil
			}
			return nil, "", nil
		}
		id, problem, err := resolveOption(ctx, db, f.Name, strings.TrimSpace(*text), existing)
		return id, problem, err

	case MultiList:
		items, ok := ParseMultiListInput(raw)
		if !ok {
			return nil, "It must be a list of options.", nil
		}
		if len(items) == 0 {
			if f.Required {
				return nil, "It can't be empty.", nil
			}
			return nil, "", nil
		}
		var existingIDs []string
		if existing != nil && *existing != "" {
			_ = json.Unmarshal([]byte(*existing), &existingIDs)
		}
		ids := []string{}
		for _, item := range items {
			id, problem, err := resolveOptionFromSet(ctx, db, f.Name, item, existingIDs)
			if err != nil {
				return nil, "", err
			}
			if problem != "" {
				return nil, problem, nil
			}
			if id != nil && !slices.Contains(ids, *id) {
				ids = append(ids, *id)
			}
		}
		b, err := json.Marshal(ids)
		if err != nil {
			return nil, "", err
		}
		s := string(b)
		return &s, "", nil

	case Employee, Person:
		text, ok := rawToText(raw)
		if !ok {
			return nil, "It must be an employee id or name.", nil
		}
		if text == nil || strings.TrimSpace(*text) == "" {
			if f.Required {
				return nil, "It can't be empty.", nil
			}
			return nil, "", nil
		}
		// Who was deleted stays where they were.
		if *text == Redacted && existing != nil && *existing == Redacted {
			return existing, "", nil
		}
		id, problem, err := resolveEmployee(ctx, db, today, strings.TrimSpace(*text), existing, canRef)
		return id, problem, err

	default:
		text, ok := rawToText(raw)
		if !ok {
			return nil, "It must be text.", nil
		}
		clean, problem := f.Clean(text)
		return clean, problem, nil
	}
}

func rawToText(v any) (*string, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case string:
		return &x, true
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		return &s, true
	case int:
		s := strconv.Itoa(x)
		return &s, true
	case int64:
		s := strconv.FormatInt(x, 10)
		return &s, true
	case json.Number:
		s := x.String()
		return &s, true
	case bool:
		s := strconv.FormatBool(x)
		return &s, true
	default:
		return nil, false
	}
}

func resolveOption(ctx context.Context, db DBReader, listName, token string, existing *string) (*string, string, error) {
	var existingSet []string
	if existing != nil && *existing != "" {
		existingSet = []string{*existing}
	}
	return resolveOptionFromSet(ctx, db, listName, token, existingSet)
}

func resolveOptionFromSet(ctx context.Context, db DBReader, listName, token string, existing []string) (*string, string, error) {
	var id string
	var archived bool
	err := db.QueryRow(ctx, `SELECT id::text, archived FROM list_options
		WHERE list = $1 AND (lower(name) = lower($2) OR id::text = $2)
		ORDER BY lower(name) = lower($2) DESC LIMIT 1`, listName, token).Scan(&id, &archived)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && archived && !slices.Contains(existing, id)) {
		return nil, "The list doesn't have this option.", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &id, "", nil
}

func resolveEmployee(ctx context.Context, db DBReader, today, token string, existing *string, canRef EmployeeChecker) (*string, string, error) {
	rows, err := db.Query(ctx, `SELECT e.id,
			(`+Find("status").Select()+` = 'Active' AND coalesce(e.hire_date <= $1::text::date, true)) AS in_directory
		FROM `+From+`
		WHERE e.redacted_at IS NULL AND (e.id::text = $2
			OR lower(coalesce(e.preferred_name, e.first_name) || ' ' || e.last_name) = lower($2)
			OR lower(e.first_name || ' ' || e.last_name) = lower($2))`, today, token)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		var inDir bool
		if err := rows.Scan(&id, &inDir); err != nil {
			return nil, "", err
		}
		stays := existing != nil && *existing == strconv.FormatInt(id, 10)
		if canRef == nil || stays || canRef(id, inDir) {
			ids = append(ids, id)
			if len(ids) > 1 {
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	switch {
	case len(ids) == 0:
		return nil, "There is no employee with this id or name.", nil
	case len(ids) > 1:
		return nil, "More than one employee has this name. Use the id.", nil
	}
	id := strconv.FormatInt(ids[0], 10)
	return &id, "", nil
}

// ValueLookup caches option names and employee display names for formatting stored custom values
// into human-readable text in bulk without N+1 queries.
type ValueLookup struct {
	Options   map[string]string // list_options.id::text -> name
	Employees map[string]string // employees.id::text -> display name
}

// LoadValueLookup loads all option names (for custom list/multilist fields) and employee names
// needed to format a batch of custom values.
func LoadValueLookup(ctx context.Context, db DBReader, needOptions, needEmployees bool) (*ValueLookup, error) {
	lk := &ValueLookup{Options: map[string]string{}, Employees: map[string]string{}}
	if needOptions {
		rows, err := db.Query(ctx, `SELECT id::text, name FROM list_options`)
		if err != nil {
			return nil, err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			lk.Options[id] = name
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if needEmployees {
		rows, err := db.Query(ctx, `SELECT id::text, coalesce(preferred_name, first_name) || ' ' || last_name FROM employees`)
		if err != nil {
			return nil, err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			lk.Employees[id] = name
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return lk, nil
}

// FormatStoredList returns the individual option display names for a stored multilist JSON
// array without comma-splitting, preserving option names that contain commas.
func (lk *ValueLookup) FormatStoredList(f *Field, stored string) []string {
	if stored == "" || f.Type != MultiList {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(stored), &ids); err != nil {
		return []string{stored}
	}
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		if name, ok := lk.Options[id]; ok {
			names = append(names, name)
		} else {
			names = append(names, id)
		}
	}
	return names
}

// FormatStored turns a stored canonical value for custom field f into its display text.
func (lk *ValueLookup) FormatStored(f *Field, stored string) *string {
	if stored == "" {
		return nil
	}
	switch f.Type {
	case List:
		if name, ok := lk.Options[stored]; ok {
			return &name
		}
		return &stored
	case MultiList:
		var ids []string
		if err := json.Unmarshal([]byte(stored), &ids); err != nil {
			return &stored
		}
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			if name, ok := lk.Options[id]; ok {
				names = append(names, name)
			} else {
				names = append(names, id)
			}
		}
		if len(names) == 0 {
			return nil
		}
		joined := strings.Join(names, ", ")
		return &joined
	case Employee, Person:
		if name, ok := lk.Employees[stored]; ok {
			return &name
		}
		return &stored
	default:
		out := fmt.Sprint(stored)
		return &out
	}
}
