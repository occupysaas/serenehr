package goals

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Rights are what someone may do with a goal.
type Rights struct {
	See bool `json:"-"`
	// Progress is setting the percentage and ticking milestones.
	Progress bool `json:"canSetProgress"`
	Share    bool `json:"canShare"`
	// Edit includes closing it.
	Edit    bool `json:"canEdit"`
	Reopen  bool `json:"canReopen"`
	Delete  bool `json:"canDelete"`
	Align   bool `json:"canAlign"`
	Comment bool `json:"canComment"`
}

// level is what the viewer may do with all goals of an employee.
func level(v *access.Viewer, employee int64) access.Level { return v.FieldHere(employee, fields.Goals) }

// may decides about one goal. Everything that shows or changes goals asks it.
func may(v *access.Viewer, g *goal) Rights {
	level, own := level(v, g.employee), g.employee == v.Employee
	shared := !own && !v.Away() && v.Employee != 0 && contains(g.shared, v.Employee)
	if level < access.View && !shared {
		return Rights{}
	}
	r := Rights{See: true}
	if v.Away() {
		return r
	}
	edit := level == access.Edit
	// Nobody deletes what someone else set for them.
	r.Delete = edit && (!own || g.createdBy != nil && *g.createdBy == v.User.ID)
	if g.closed {
		r.Reopen = edit
		return r
	}
	r.Comment, r.Edit, r.Align = true, edit, edit && !own
	r.Progress = edit || own
	r.Share = r.Progress
	return r
}

// maySet says whether the viewer may set goals for an employee.
func maySet(v *access.Viewer, employee int64) bool { return level(v, employee) == access.Edit }

// ofEmployee finds the employee in the path, if the viewer may see all their goals.
func (s *Service) ofEmployee(r *http.Request, v *access.Viewer) (int64, error) {
	id, err := v.Find(r.Context(), s.DB, r.PathValue("employeeId"))
	if err == nil && level(v, id) < access.View {
		err = errHidden
	}
	return id, err
}

var (
	errHidden = httpapi.Fail(http.StatusForbidden, "You don't have permission to see this goal.")
	errNone   = httpapi.Fail(http.StatusNotFound, "There is no such goal.")
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// atOnce is for reading a goal with what belongs to it. All of it is of the same moment, so that
// nobody gets a comment that was written after they were taken out.
func (s *Service) atOnce(ctx context.Context, read func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, read)
}

// find reads the goal in the path. With lock, nobody else changes it until the end of db, which
// is a transaction then. Only whoever may see all goals of the employee learns that there is
// no such goal.
func find(r *http.Request, db querier, v *access.Viewer, lock bool) (*goal, Rights, error) {
	ctx := r.Context()
	id, ok := httpapi.ParseID(r.PathValue("goalId"))
	if !ok {
		return nil, Rights{}, errNone
	}
	employee, ok := httpapi.ParseID(r.PathValue("employeeId"))
	if r.PathValue("employeeId") == "0" {
		employee, ok = v.Employee, v.Employee != 0
	}
	if !ok {
		return nil, Rights{}, v.Hidden()
	}
	if lock {
		// Before reading: what belongs to the goal must be as it is after the wait.
		if _, err := db.Exec(ctx, "SELECT FROM goals WHERE id = $1 AND employee_id = $2 FOR UPDATE", id, employee); err != nil {
			return nil, Rights{}, err
		}
	}
	all, err := load(ctx, db, v, "WHERE g.id = $1 AND g.employee_id = $2", id, employee)
	if err != nil {
		return nil, Rights{}, err
	}
	if len(all) == 0 {
		if level(v, employee) >= access.View {
			return nil, Rights{}, errNone
		}
		return nil, Rights{}, errHidden
	}
	return all[0], may(v, all[0]), nil
}
