// Package access decides who may see and change what about an employee. Everything that
// shows data asks here: the API, lists, search, reports, email and exports.
package access

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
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
	// Today is the company's day, which decides what counts now.
	Today string
}

// Load finds out what u may do. Ask again for each request, so that a change counts at once.
func Load(ctx context.Context, db *pgxpool.Pool, u auth.User, today string) (*Viewer, error) {
	v := &Viewer{User: u, Today: today}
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

// ManageLists says whether the viewer may change the choices of lists, such as job titles.
func (v *Viewer) ManageLists() bool { return v.User.Administrator }

// Handler answers a request of someone who is signed in.
type Handler func(http.ResponseWriter, *http.Request, *Viewer) error

// Hidden is the answer about an employee that the viewer may see nothing of. Only
// administrators learn that someone doesn't exist.
func (v *Viewer) Hidden() error {
	if v.User.Administrator {
		return httpapi.Fail(http.StatusNotFound, "There is no employee with this id.")
	}
	return httpapi.Fail(http.StatusForbidden, "You don't have permission to see this employee.")
}

// Find reads an id from a path and checks that the viewer may see something of the
// employee. 0 is the viewer.
func (v *Viewer) Find(ctx context.Context, db *pgxpool.Pool, text string) (int64, error) {
	id, ok := httpapi.ParseID(text)
	if text == "0" {
		id, ok = v.Employee, true
	}
	if !ok || !v.Sees(id) {
		return 0, v.Hidden()
	}
	var exists bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM employees WHERE id = $1)", id).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, v.Hidden()
	}
	return id, nil
}
