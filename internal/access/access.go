// Package access decides who may see and change what about an employee. Everything that
// shows data asks here: the API, lists, search, reports, email and exports.
package access

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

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
	// Ask is for one's own record: to change it if someone approves.
	Ask
	Edit
)

var levels = map[string]Level{"view": View, "ask": Ask, "edit": Edit}

// Permissions that aren't about a field.
const (
	AddEmployees   = "employees.add"
	ManageLists    = "lists.manage"
	ManageHolidays = "holidays.manage"
	ManageTimeOff  = "timeoff.manage"
	ManageFiles    = "files.manage"
	ManageJobs     = "jobs.manage"
	ManageReviews  = "reviews.manage"
	ViewLog        = "log.view"
)

// Permissions lists them, for the page about roles.
var Permissions = []string{AddEmployees, ManageLists, ManageHolidays, ManageTimeOff, ManageFiles, ManageJobs, ManageReviews, ViewLog}

// FileCategoryPrefix marks a role_access field name that grants access to one file category.
const FileCategoryPrefix = "fileCategory:"

// FileCategoryField is the role_access field key for a file category.
func FileCategoryField(id int64) string { return FileCategoryPrefix + strconv.FormatInt(id, 10) }

// Scopes are the employees that access can be for: oneself, who reports to the person,
// everyone below, the person's department, or everyone.
var Scopes = []string{"self", "reports", "below", "department", "everyone"}

// Viewer is a person who asks, with what they may do.
type Viewer struct {
	User auth.User
	// Employee is the person's own employee record, or 0.
	Employee int64
	// Today is the company's day, which decides what counts now.
	Today string
	// Catalog is the immutable per-request snapshot of standard and custom fields and tables.
	Catalog *fields.Catalog

	active      bool
	started     bool
	permissions []string
	// grants has the levels of fields by scope. * is every field.
	grants map[string]map[string]Level
	// people has who is in the scopes that depend on the job.
	people map[string]map[int64]bool
}

// Load finds out what u may do. Ask again for each request, so that a change counts at once.
func Load(ctx context.Context, db *pgxpool.Pool, u auth.User, today string) (*Viewer, error) {
	cat, err := fields.Load(ctx, db)
	if err != nil {
		return nil, err
	}
	v := &Viewer{User: u, Today: today, Catalog: cat}
	v.active, v.started = true, true
	err = db.QueryRow(ctx, "SELECT e.id, "+fields.Find("status").Select()+" = 'Active', coalesce(e.hire_date <= $1::text::date, true) FROM "+fields.From+" WHERE e.user_id = $2", today, u.ID).Scan(&v.Employee, &v.active, &v.started)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if u.Administrator {
		return v, nil
	}
	if v.Employee != 0 && v.active {
		if err := v.findPeople(ctx, db); err != nil {
			return nil, err
		}
	}
	// Whoever doesn't work here anymore only has what is for all employees about
	// themselves, whatever roles they were given.
	const roles = `FROM roles r WHERE r.kind = 'employees' AND $2 OR r.kind = 'managers' AND $3
		OR $4 AND EXISTS (SELECT FROM role_members m WHERE m.role_id = r.id AND m.user_id = $1)`
	args := []any{u.ID, v.Employee != 0, len(v.people["reports"]) > 0, v.active}
	if err := db.QueryRow(ctx, "SELECT coalesce(array_agg(DISTINCT p), '{}') FROM (SELECT unnest(r.permissions) AS p "+roles+") x", args...).Scan(&v.permissions); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT a.scope, a.field, a.level FROM role_access a WHERE a.role_id IN (SELECT r.id "+roles+")", args...)
	if err != nil {
		return nil, err
	}
	v.grants = map[string]map[string]Level{}
	var scope, field, level string
	_, err = pgx.ForEachRow(rows, []any{&scope, &field, &level}, func() error {
		if !v.active && scope != "self" {
			return nil
		}
		if v.grants[scope] == nil {
			v.grants[scope] = map[string]Level{}
		}
		v.grants[scope][field] = max(v.grants[scope][field], levels[level])
		return nil
	})
	return v, err
}

// LoadTeam makes sure that the viewer's team is known. Load leaves it out for
// administrators, who may see everyone without it.
func (v *Viewer) LoadTeam(ctx context.Context, db *pgxpool.Pool) error {
	if v.people != nil || v.Employee == 0 || !v.active {
		return nil
	}
	return v.findPeople(ctx, db)
}

// Reports says whether an employee reports to the viewer.
func (v *Viewer) Reports(employee int64) bool { return v.people["reports"][employee] }

// HasReports says whether anyone reports to the viewer.
func (v *Viewer) HasReports() bool { return len(v.people["reports"]) > 0 }

// InTeam says whether an employee is the viewer's manager, has the same manager, is in the same
// department, or is anywhere below the viewer. It isn't a scope that roles know.
func (v *Viewer) InTeam(employee int64) bool {
	return v.people["below"][employee] || v.people["department"][employee] || v.people["beside"][employee]
}

// NotHere says whether the viewer has a record, but left or hasn't started yet.
func (v *Viewer) NotHere() bool { return v.Employee != 0 && !(v.active && v.started) }

// Away is NotHere, but never for an administrator.
func (v *Viewer) Away() bool { return v.NotHere() && !v.User.Administrator }

// FieldHere is Field for what people who left or haven't started see only of themselves, and
// don't change.
func (v *Viewer) FieldHere(employee int64, f *fields.Field) Level {
	if !v.Away() {
		return v.Field(employee, f)
	}
	if employee != v.Employee {
		return None
	}
	return min(View, v.Field(employee, f))
}

// findPeople finds the people around the viewer today: below, in the same department, and
// beside, which is their manager and who else has that manager.
func (v *Viewer) findPeople(ctx context.Context, db *pgxpool.Pool) error {
	rows, err := db.Query(ctx, `SELECT DISTINCT ON (employee_id) employee_id, coalesce(manager_id, 0), coalesce(department_id, 0)
		FROM job_rows WHERE starts <= $1::date ORDER BY employee_id, starts DESC, id DESC`, v.Today)
	if err != nil {
		return err
	}
	reports, departments := map[int64][]int64{}, map[int64]int64{}
	var employee, manager, department, boss int64
	if _, err := pgx.ForEachRow(rows, []any{&employee, &manager, &department}, func() error {
		reports[manager] = append(reports[manager], employee)
		departments[employee] = department
		if employee == v.Employee {
			boss = manager
		}
		return nil
	}); err != nil {
		return err
	}
	v.people = map[string]map[int64]bool{"reports": {}, "below": {}, "department": {}, "beside": {}}
	for _, id := range reports[v.Employee] {
		v.people["reports"][id] = true
	}
	if boss != 0 {
		v.people["beside"][boss] = true
		for _, id := range reports[boss] {
			v.people["beside"][id] = true
		}
	}
	next := slices.Clone(reports[v.Employee])
	for len(next) > 0 {
		id := next[0]
		next = next[1:]
		// Rows for different days can still make a circle.
		if id != v.Employee && !v.people["below"][id] {
			v.people["below"][id] = true
			next = append(next, reports[id]...)
		}
	}
	if own := departments[v.Employee]; own != 0 {
		for id, department := range departments {
			if department == own && id != v.Employee {
				v.people["department"][id] = true
			}
		}
	}
	return nil
}

// in says whether an employee is in a scope.
func (v *Viewer) in(scope string, employee int64) bool {
	switch scope {
	case "everyone":
		return true
	case "self":
		return employee != 0 && employee == v.Employee
	default:
		return v.people[scope][employee]
	}
}

// Field says what the viewer may do with a field of an employee.
func (v *Viewer) Field(employee int64, f *fields.Field) Level {
	level := None
	switch {
	case v.User.Administrator:
		level = Edit
	case len(f.Needs) > 0:
		// What is made of other fields shows them, so it follows from access to those.
		level = View
		for _, name := range f.Needs {
			level = min(level, v.Field(employee, v.Catalog.Find(name)))
		}
	default:
		for scope, granted := range v.grants {
			if v.in(scope, employee) {
				level = max(level, granted[f.Name], granted["*"])
			}
		}
	}
	if !f.Writable() && !f.Separate || level == Ask && !f.Askable() {
		level = min(level, View)
	}
	return level
}

// Sees says whether the viewer may see anything of an employee.
func (v *Viewer) Sees(employee int64) bool {
	if v.User.Administrator {
		return true
	}
	for scope, granted := range v.grants {
		if len(granted) > 0 && v.in(scope, employee) {
			return true
		}
	}
	return false
}

// SeesOthers says whether the viewer may see anything of anyone else. Reports are for them.
func (v *Viewer) SeesOthers() bool {
	if v.User.Administrator {
		return true
	}
	for scope, granted := range v.grants {
		if len(granted) > 0 && (scope == "everyone" || len(v.people[scope]) > 0) {
			return true
		}
	}
	return false
}

// Active says whether the viewer is currently employed (or has no employee record).
func (v *Viewer) Active() bool { return v.active }

// WorksHere says whether the viewer is one of the people that the directory is for.
func (v *Viewer) WorksHere() bool { return v.User.Administrator || v.Employee != 0 && v.active }

// FileCategory says what the viewer may do with an employee's files in one category.
// Medical categories are excluded from wildcard '*' grants and require an explicit
// grant for that category (or administrator status). People who left or haven't started
// yet follow the same Away() rule as FieldHere: they see only their own, and change nothing.
func (v *Viewer) FileCategory(employee, categoryID int64, isMedical bool) Level {
	if v.User.Administrator {
		return Edit
	}
	if v.Away() && employee != v.Employee {
		return None
	}
	key := FileCategoryField(categoryID)
	level := None
	for scope, granted := range v.grants {
		if !v.in(scope, employee) {
			continue
		}
		level = max(level, granted[key])
		if !isMedical {
			level = max(level, granted["*"])
		}
	}
	if level == Ask {
		level = View
	}
	if v.Away() {
		level = min(View, level)
	}
	return level
}

// HasExplicitFileCategory says whether the viewer has any active role grant naming categoryID directly.
func (v *Viewer) HasExplicitFileCategory(categoryID int64) bool {
	if v.User.Administrator {
		return true
	}
	key := FileCategoryField(categoryID)
	if v.Away() {
		return v.grants["self"][key] >= View
	}
	for _, granted := range v.grants {
		if granted[key] >= View {
			return true
		}
	}
	return false
}

// MedicalCategoryAccess reports which employees' log entries for a medical category the viewer
// may see: everyone=true allows all employees; otherwise only employees in allowed.
func (v *Viewer) MedicalCategoryAccess(categoryID int64) (everyone bool, allowed []int64) {
	if v.User.Administrator {
		return true, nil
	}
	key := FileCategoryField(categoryID)
	if v.Away() {
		if v.Employee != 0 && v.FileCategory(v.Employee, categoryID, true) >= View {
			return false, []int64{v.Employee}
		}
		return false, nil
	}
	if v.grants["everyone"][key] >= View {
		return true, nil
	}
	seen := map[int64]bool{}
	for scope, granted := range v.grants {
		if granted[key] < View {
			continue
		}
		if scope == "self" {
			if v.Employee != 0 {
				seen[v.Employee] = true
			}
			continue
		}
		for id := range v.people[scope] {
			seen[id] = true
		}
	}
	if len(seen) == 0 {
		return false, nil
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return false, ids
}

// CanReference says whether the viewer may reference employee id in an employee-picker field:
// either the viewer has role visibility of id, or both the viewer and id are active in the directory.
func (v *Viewer) CanReference(id int64, inDirectory bool) bool {
	return v.Sees(id) || v.WorksHere() && !v.NotHere() && inDirectory
}

// May says whether the viewer has a permission that isn't about a field.
func (v *Viewer) May(permission string) bool {
	return v.User.Administrator || slices.Contains(v.permissions, permission)
}

// MaySeeAny says whether the viewer has at least view access to f in any scope.
func (v *Viewer) MaySeeAny(f *fields.Field) bool {
	if f == nil {
		return false
	}
	if v.User.Administrator {
		return true
	}
	if len(f.Needs) > 0 {
		for _, name := range f.Needs {
			if !v.MaySeeAny(v.Catalog.Find(name)) {
				return false
			}
		}
		return true
	}
	for _, granted := range v.grants {
		if granted[f.Name] >= View || granted["*"] >= View {
			return true
		}
	}
	return false
}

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
