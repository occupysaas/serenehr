// Package access decides who may see and change what about an employee. Everything that
// shows data asks here: the API, lists, search, reports, email and exports.
package access

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
)

// Level is what someone may do with a field.
type Level int

// The levels. Each includes those before it.
const (
	None Level = iota
	View
	Edit
)

// Viewer is a person who asks, with what they may do.
type Viewer struct {
	User auth.User
	// Employee is the person's own employee record, or 0.
	Employee int64
}

// Load finds out what u may do. Ask again for each request, so that a change counts at once.
func Load(ctx context.Context, db *pgxpool.Pool, u auth.User) (*Viewer, error) {
	v := &Viewer{User: u}
	err := db.QueryRow(ctx, "SELECT id FROM employees WHERE user_id = $1", u.ID).Scan(&v.Employee)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return v, nil
}

// Field says what the viewer may do with a field of an employee. For now administrators
// may do everything, and others may see their own record.
func (v *Viewer) Field(employee int64, f *fields.Field) Level {
	level := None
	switch {
	case v.User.Administrator:
		level = Edit
	case employee != 0 && employee == v.Employee:
		level = View
	}
	// What is made of other fields shows them.
	for _, name := range f.Needs {
		level = min(level, v.Field(employee, fields.Find(name)))
	}
	if !f.Writable() {
		level = min(level, View)
	}
	return level
}

// Sees says whether the viewer may see anything of an employee.
func (v *Viewer) Sees(employee int64) bool {
	return v.User.Administrator || employee != 0 && employee == v.Employee
}

// AddEmployees says whether the viewer may add employees.
func (v *Viewer) AddEmployees() bool { return v.User.Administrator }
