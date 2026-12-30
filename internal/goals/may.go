package goals

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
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

// away says whether the viewer left or hasn't started. They only see their own goals.
func away(v *access.Viewer) bool { return v.NotHere() && !v.User.Administrator }

// level is what the viewer may do with all goals of an employee.
func level(v *access.Viewer, employee int64) access.Level {
	if away(v) {
		if employee != v.Employee {
			return access.None
		}
		return min(access.View, v.Field(employee, fields.Goals))
	}
	return v.Field(employee, fields.Goals)
}

// may decides about one goal. Everything that shows or changes goals asks it.
func may(v *access.Viewer, g *goal) Rights {
	level, own := level(v, g.employee), g.employee == v.Employee
	shared := !own && !away(v) && v.Employee != 0 && contains(g.shared, v.Employee)
	if level < access.View && !shared {
		return Rights{}
	}
	r := Rights{See: true}
	if away(v) {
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
}
