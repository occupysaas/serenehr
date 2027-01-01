package access

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/serenehr/internal/fields"
)

// Opened collects the sensitive fields that an answer shows of other people, for the log.
type Opened struct {
	employees map[int64]bool
	fields    map[string]bool
}

// Add notes that v gets to see f of an employee, if that belongs in the log.
func (o *Opened) Add(v *Viewer, employee int64, f *fields.Field) {
	if !f.Sensitive || employee == v.Employee {
		return
	}
	if o.employees == nil {
		o.employees, o.fields = map[int64]bool{}, map[string]bool{}
	}
	o.employees[employee], o.fields[f.Name] = true, true
}

// Save writes the entry. Without it there must be no answer: call it before. In a transaction it is
// only there if that is committed.
func (o *Opened) Save(ctx context.Context, db interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, v *Viewer) error {
	if len(o.employees) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, "INSERT INTO log (user_id, action, subject, employees, fields) VALUES ($1, 'view', '', $2, $3)",
		v.User.ID, slices.Sorted(maps.Keys(o.employees)), slices.Sorted(maps.Keys(o.fields)))
	return err
}
