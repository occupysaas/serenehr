package goals

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// person is someone around a goal: its owner, whom it is shared with, or who wrote a comment.
// An account without an employee has no employee's id.
type person struct {
	Employee *int64 `json:"employeeId"`
	User     *int64 `json:"userId"`
	First    string `json:"displayFirstName"`
	Last     string `json:"lastName"`
	Photo    string `json:"photoUrl"`

	name string
	here bool
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// named reads the names of employees, or of everyone if ids is nil, in the order of the names.
// Photos are only there for whoever can see them elsewhere too.
func named(ctx context.Context, db querier, v *access.Viewer, ids []int64) ([]person, error) {
	wanted := []*fields.Field{}
	for _, name := range []string{"displayName", "firstName", "lastName", "preferredName", "photoUrl", "status", "hireDate"} {
		wanted = append(wanted, fields.Find(name))
	}
	records, err := employees.LoadAll(ctx, db, v.Today, wanted, ids)
	if err != nil {
		return nil, err
	}
	var photos bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM directory_fields WHERE field = 'photoUrl')").Scan(&photos); err != nil {
		return nil, err
	}
	numbers := map[int64]int64{}
	rows, err := db.Query(ctx, "SELECT e.id, u.number FROM employees e JOIN users u ON u.id = e.user_id WHERE $1::bigint[] IS NULL OR e.id = ANY ($1)", ids)
	if err != nil {
		return nil, err
	}
	var id, number int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &number}, func() error { numbers[id] = number; return nil }); err != nil {
		return nil, err
	}
	all := []person{}
	for _, e := range records {
		p := person{Employee: &e.ID, First: value(e.Values["preferredName"]), Last: value(e.Values["lastName"]), name: value(e.Values["displayName"])}
		if p.First == "" {
			p.First = value(e.Values["firstName"])
		}
		if n, ok := numbers[e.ID]; ok {
			p.User = &n
		}
		p.here = value(e.Values["status"]) == "Active" && value(e.Values["hireDate"]) <= v.Today
		if photos && p.here && v.WorksHere() || v.Field(e.ID, fields.Find("photoUrl")) >= access.View {
			p.Photo = value(e.Values["photoUrl"])
		}
		all = append(all, p)
	}
	slices.SortStableFunc(all, func(a, b person) int { return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return all, nil
}

// around finds everyone around some goals that the viewer may see.
func around(ctx context.Context, db querier, v *access.Viewer, goals []*goal) ([]person, error) {
	ids, employees := []int64{}, []int64{}
	for _, g := range goals {
		ids, employees = append(ids, g.id), append(append(employees, g.employee), g.shared...)
	}
	rows, err := db.Query(ctx, `SELECT DISTINCT u.number, u.name, e.id FROM goal_comments c JOIN users u ON u.id = c.author_id LEFT JOIN employees e ON e.user_id = u.id
		WHERE c.goal_id = ANY ($1) ORDER BY u.name, u.number`, ids)
	if err != nil {
		return nil, err
	}
	accounts := []person{}
	var number int64
	var name string
	var employee *int64
	if _, err := pgx.ForEachRow(rows, []any{&number, &name, &employee}, func() error {
		if employee != nil {
			employees = append(employees, *employee)
		} else {
			user := number
			accounts = append(accounts, person{User: &user, First: name, name: name})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	all, err := named(ctx, db, v, employees)
	return append(all, accounts...), err
}

// offered says whether the viewer can choose someone: who works here and is in the directory
// that the viewer sees.
func offered(v *access.Viewer, p person) bool {
	return p.here && (v.WorksHere() || v.Sees(*p.Employee))
}

func (s *Service) shareOptions(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	if !may(v, &goal{employee: employee}).Share {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to share goals of this employee.")
	}
	q := httpapi.ReadQuery(r)
	search, limit := strings.ToLower(strings.TrimSpace(q.Text("search"))), q.Int("limit", 10, 1, 100)
	if q.Has("search") && search == "" {
		q.Wrong("search", "It is empty.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	all, err := named(r.Context(), s.DB, v, nil)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(p person) bool {
		full := strings.ToLower(p.name + "\n" + p.First + " " + p.Last)
		return *p.Employee == employee || !offered(v, p) || !strings.Contains(full, search)
	})
	httpapi.JSON(w, http.StatusOK, map[string]any{"persons": all[:min(len(all), limit)]})
	return nil
}

// setShares changes whom a goal is shared with. Whoever is added has to be on offer. Those who
// left since can stay, so that the goal can still be saved.
func setShares(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, wanted []int64) error {
	ids, added := []int64{}, []int64{}
	for _, id := range wanted {
		if id == g.employee || contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		if !contains(g.shared, id) {
			added = append(added, id)
		}
	}
	if len(added) > 0 {
		found, err := named(ctx, tx, v, added)
		if err != nil {
			return err
		}
		if len(slices.DeleteFunc(found, func(p person) bool { return !offered(v, p) })) != len(added) {
			return httpapi.Invalid(map[string]string{"sharedWithEmployeeIds": "Goals can only be shared with people who work here."})
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM goal_shares WHERE goal_id = $1 AND shared_with <> ALL ($2)", g.id, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO goal_shares (goal_id, employee_id, shared_with) SELECT $1, $2, unnest($3::bigint[])", g.id, g.employee, added)
	return err
}

func (s *Service) share(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Shared []int64 `json:"sharedWithEmployeeIds"`
	}](w, r)
	if err != nil {
		return err
	}
	return s.change(w, r, v, http.StatusOK, func(may Rights) bool { return may.Share }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		if !contains(body.Shared, g.employee) {
			return httpapi.Invalid(map[string]string{"sharedWithEmployeeIds": ownerMissing})
		}
		if err := setShares(ctx, tx, v, g, body.Shared); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE goals SET changed_at = now() WHERE id = $1", g.id)
		return err
	})
}

// options are the first of the helpful goals. The list is cut only here, so that goals that the
// viewer can't see take no place in it.
func options(ctx context.Context, db querier, v *access.Viewer, employee int64, g *goal) ([]aligned, error) {
	all, err := helpful(ctx, db, v, employee, g)
	if len(all) > 500 {
		all = all[:500]
		if g != nil && g.aligned != nil && !slices.Contains(all, *g.aligned) {
			all = append(all, *g.aligned)
		}
	}
	return all, err
}

// helpful are the goals that one of an employee can help with: those in progress of everyone
// above, as far as the viewer may see them. g is the goal that it is about, or nil for a new one;
// what it is aligned with stays an option.
func helpful(ctx context.Context, db querier, v *access.Viewer, employee int64, g *goal) ([]aligned, error) {
	goals, err := load(ctx, db, v, `WHERE g.employee_id <> $2 AND g.employee_id IN (
			WITH RECURSIVE job AS (SELECT DISTINCT ON (employee_id) employee_id, manager_id FROM job_rows WHERE starts <= $1::text::date ORDER BY employee_id, starts DESC, id DESC),
				above AS (SELECT manager_id FROM job WHERE employee_id = $2 UNION SELECT j.manager_id FROM above a JOIN job j ON j.employee_id = a.manager_id)
			SELECT manager_id FROM above WHERE manager_id IS NOT NULL)
		AND `+stateSQL+` = 'in_progress' ORDER BY g.due, g.id`, v.Today, employee)
	if err != nil {
		return nil, err
	}
	all := []aligned{}
	for _, one := range goals {
		all = append(all, aligned{one.id, one.title})
	}
	if g != nil && g.aligned != nil && !slices.Contains(all, *g.aligned) {
		all = append(all, *g.aligned)
	}
	return all, nil
}

// align sets what a goal helps with. Nothing or 0 ends it. If the viewer may not see the goal
// that it has, they were told that there is none, so sending that back changes nothing.
func align(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, to *int64) error {
	if to != nil && *to == 0 {
		to = nil
	}
	if to == nil && g.hiddenAligned || to != nil && g.aligned != nil && g.aligned.ID == *to {
		return nil
	}
	if to != nil {
		all, err := helpful(ctx, tx, v, g.employee, g)
		if err != nil {
			return err
		}
		// It stays until the end of tx, unless it was deleted meanwhile.
		locked, err := tx.Exec(ctx, "SELECT FROM goals WHERE id = $1 FOR KEY SHARE", *to)
		if err != nil {
			return err
		}
		if locked.RowsAffected() == 0 || !slices.ContainsFunc(all, func(a aligned) bool { return a.ID == *to }) {
			return httpapi.Invalid(map[string]string{"alignsWithOptionId": "It must be a goal in progress of someone above the employee that you can see."})
		}
	}
	_, err := tx.Exec(ctx, "UPDATE goals SET aligns_with = $2, changed_at = now() WHERE id = $1", g.id, to)
	return err
}

func (s *Service) alignmentOptions(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	id := q.Text("goalId")
	if err := q.Err(); err != nil {
		return err
	}
	var g *goal
	var allowed bool
	var employee int64
	var err error
	if q.Has("goalId") {
		r.SetPathValue("goalId", id)
		var rights Rights
		if g, rights, err = find(r, s.DB, v, false); err != nil {
			return err
		}
		employee, allowed = g.employee, rights.Align
	} else {
		if employee, err = s.ofEmployee(r, v); err != nil {
			return err
		}
		allowed = may(v, &goal{employee: employee}).Align
	}
	if !allowed {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to align goals of this employee.")
	}
	all, err := options(r.Context(), s.DB, v, employee, g)
	if err != nil {
		return err
	}
	type option struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	answer := []option{}
	for _, one := range all {
		answer = append(answer, option{text(one.ID), one.Title})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"alignsWithOptions": answer})
	return nil
}
