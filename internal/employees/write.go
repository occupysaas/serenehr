package employees

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Add adds an employee and returns the id. The caller has asked whether v may. body has fields
// as a request does, and dates the day for tables by their names. Without one, a table's row
// starts with the hire date.
func (s *Service) Add(ctx context.Context, tx pgx.Tx, v *access.Viewer, body map[string]any, dates map[string]string) (int64, error) {
	missing := map[string]string{}
	for _, name := range []string{"firstName", "lastName"} {
		if value, ok := body[name].(string); !ok || strings.TrimSpace(value) == "" {
			missing[name] = "It is missing."
		}
	}
	if len(missing) > 0 {
		return 0, httpapi.Invalid(missing)
	}
	// Nobody has this employee in their department or below them yet, so only access to
	// everyone counts. The name is always needed.
	c, err := readChange(ctx, tx, v, s.defaultCurrency(), 0, body, func(f *fields.Field) bool {
		return f.Required && f.Table == nil && !f.Custom || v.Field(0, f) == access.Edit
	})
	if err != nil {
		return 0, err
	}
	places := make([]string, len(c.columns))
	for i := range places {
		places[i] = "$" + strconv.Itoa(i+1)
	}
	var id int64
	if err := tx.QueryRow(ctx, fmt.Sprintf("INSERT INTO employees (%s) VALUES (%s) RETURNING id",
		strings.Join(c.columns, ", "), strings.Join(places, ", ")), c.values...).Scan(&id); err != nil {
		return 0, taken(err)
	}
	if err := SetCustom(ctx, tx, guard.At(s.Company, v.Today), id, c.custom); err != nil {
		return 0, err
	}
	days := map[string]string{}
	if c.hireDate != nil {
		for _, t := range fields.Tables {
			days[t.Name] = *c.hireDate
		}
	}
	maps.Copy(days, dates)
	return id, s.addRows(ctx, tx, id, c, days, v.Today)
}

// Change changes fields of an employee. dates has the day for tables by their names. Without
// one, a table's row starts today, or a status with a new hire date.
func (s *Service) Change(ctx context.Context, tx pgx.Tx, v *access.Viewer, id int64, body map[string]any, dates map[string]string) error {
	c, err := readChange(ctx, tx, v, s.defaultCurrency(), id, body, func(f *fields.Field) bool { return v.Field(id, f) == access.Edit })
	if err != nil {
		return err
	}
	if len(c.columns) == 0 && len(c.rows) == 0 && len(c.custom) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	days := map[string]string{}
	if c.hireDate != nil {
		// The status starts with the hire date only if that changes too.
		var was *string
		if err := tx.QueryRow(ctx, "SELECT to_char(hire_date, 'YYYY-MM-DD') FROM employees WHERE id = $1", id).Scan(&was); err != nil {
			return err
		}
		if was == nil || *was != *c.hireDate {
			days["employmentStatus"] = *c.hireDate
		}
	}
	maps.Copy(days, dates)
	if len(c.columns) > 0 {
		if err := Set(ctx, tx, guard.At(s.Company, v.Today), id, c.columns, c.values); err != nil {
			return err
		}
	}
	if err := SetCustom(ctx, tx, guard.At(s.Company, v.Today), id, c.custom); err != nil {
		return err
	}
	return s.addRows(ctx, tx, id, c, days, v.Today)
}
