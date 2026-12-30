// Package reports counts people and makes lists of them. Nobody learns more here than from
// opening the profiles one by one: each number has only people whose values the reader may see.
package reports

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/history"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on reports.
type Service struct{ DB *pgxpool.Pool }

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/reports/headcount", as(readers(s.headcount)))
	mux.HandleFunc("GET "+auth.Path+"/reports/joiners", as(readers(s.joiners)))
	mux.HandleFunc("GET "+auth.Path+"/reports/leavers", as(readers(s.leavers)))
	mux.HandleFunc("GET "+auth.Path+"/reports/fields", as(readers(s.choosable)))
	mux.HandleFunc("POST "+auth.Path+"/reports/run", as(readers(s.show)))
	mux.HandleFunc("POST "+auth.Path+"/reports/export", as(readers(s.export)))
	mux.HandleFunc("GET "+auth.Path+"/reports/lists", as(readers(s.saved)))
	mux.HandleFunc("POST "+auth.Path+"/reports/lists", as(readers(s.save)))
	mux.HandleFunc("PUT "+auth.Path+"/reports/lists/{id}", as(readers(s.replace)))
	mux.HandleFunc("DELETE "+auth.Path+"/reports/lists/{id}", as(readers(s.remove)))
}

// readers keeps out whoever sees nobody but themselves.
func readers(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.SeesOthers() {
			return httpapi.Fail(http.StatusForbidden, "Reports are for people who may see the records of others.")
		}
		return h(w, r, v)
	}
}

const pageSize = 100

var (
	hireDate     = fields.Find("hireDate")
	originalDate = fields.Find("originalHireDate")
	displayName  = fields.Find("displayName")
	status       = fields.Find("employmentHistoryStatus")
)

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// statuses has the rows of employment status that v may see, by employee.
func (s *Service) statuses(ctx context.Context, v *access.Viewer) (map[int64][]history.Row, map[string]bool, error) {
	ends := map[string]bool{}
	rows, err := s.DB.Query(ctx, "SELECT name FROM list_options WHERE list = $1 AND ends", status.Name)
	if err != nil {
		return nil, nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		ends[name] = true
	}
	all, err := s.rows(ctx, v, status.Table)
	return all, ends, err
}

func (s *Service) rows(ctx context.Context, v *access.Viewer, t *fields.Table) (map[int64][]history.Row, error) {
	all, err := history.Rows(ctx, s.DB, v, t, nil)
	if err != nil {
		return nil, err
	}
	by := map[int64][]history.Row{}
	for _, row := range all {
		by[row.Employee] = append(by[row.Employee], row)
	}
	return by, nil
}

// worked says when someone worked here. It needs what record says about being hired.
func worked(record *employees.Record, rows []history.Row, ends map[string]bool) []stay {
	var changes []change
	for i, row := range rows {
		if name := row.Values["employmentStatus"]; name != nil {
			changes = append(changes, change{row.Date, ends[*name], i})
		}
	}
	return stays(value(record.Values[hireDate.Name]), value(record.Values[originalDate.Name]), changes)
}

// here says on which days people work here, for those of whom v may know it.
func (s *Service) here(ctx context.Context, v *access.Viewer) (map[int64][]stay, error) {
	people, err := employees.Load(ctx, s.DB, v, []*fields.Field{hireDate, originalDate}, nil)
	if err != nil {
		return nil, err
	}
	rows, ends, err := s.statuses(ctx, v)
	if err != nil {
		return nil, err
	}
	all := map[int64][]stay{}
	for i := range people {
		if p := &people[i]; p.Can(hireDate) >= access.View && p.Can(status) >= access.View {
			all[p.ID] = worked(p, rows[p.ID], ends)
		}
	}
	return all, nil
}

func on(all []stay, day string) bool {
	return slices.ContainsFunc(all, func(s stay) bool { return s.on(day) })
}

// readDay reads a day that isn't after today, which it is without one.
func readDay(q *httpapi.Query, name, today string) string {
	day := q.Text(name)
	switch {
	case !q.Has(name):
		return today
	case !fields.ValidDate(day):
		q.Wrong(name, "It must be a date such as 2026-12-31.")
	case day > today:
		q.Wrong(name, "It can't be after today.")
	}
	return day
}

// monthEnds are the last days of the 12 months before the one that day is in, newest first.
func monthEnds(day string) []string {
	at, _ := time.Parse(time.DateOnly, day)
	var all []string
	for i := range 12 {
		all = append(all, time.Date(at.Year(), at.Month()-time.Month(i), 0, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
	}
	return all
}

type group struct {
	// Name is nil for people without a value.
	Name  *string `json:"name"`
	Count int     `json:"count"`
}

type monthCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

func (s *Service) headcount(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	day := readDay(q, "day", v.Today)
	by := fields.Find(q.OneOf("by", "department", "division", "location", "jobTitle", status.Name))
	if err := q.Err(); err != nil {
		return err
	}
	people, err := employees.Load(r.Context(), s.DB, v, nil, nil)
	if err != nil {
		return err
	}
	here, err := s.here(r.Context(), v)
	if err != nil {
		return err
	}
	var rows map[int64][]history.Row
	column := ""
	if by != nil {
		if rows, err = s.rows(r.Context(), v, by.Table); err != nil {
			return err
		}
		column = by.Table.Find(by.Name).Name
	}
	answer := struct {
		Today   string       `json:"today"`
		Day     string       `json:"day"`
		Total   int          `json:"total"`
		LeftOut int          `json:"leftOut"`
		Groups  []group      `json:"groups"`
		Months  []monthCount `json:"months"`
	}{Today: v.Today, Day: day, Groups: []group{}, Months: []monthCount{}}
	for _, end := range monthEnds(day) {
		answer.Months = append(answer.Months, monthCount{Day: end})
	}
	// Without a value it is "", which no option is called.
	counts := map[string]int{}
	for i := range people {
		p := &people[i]
		stays, known := here[p.ID]
		if !known {
			answer.LeftOut++
			continue
		}
		if by != nil && p.Can(by) < access.View {
			if on(stays, day) {
				answer.LeftOut++
			}
			continue
		}
		for j := range answer.Months {
			if on(stays, answer.Months[j].Day) {
				answer.Months[j].Count++
			}
		}
		if !on(stays, day) {
			continue
		}
		answer.Total++
		if by != nil {
			name := ""
			for _, row := range rows[p.ID] {
				if row.Date <= day {
					name = value(row.Values[column])
				}
			}
			counts[name]++
		}
	}
	for name, count := range counts {
		g := group{Count: count}
		if name != "" {
			g.Name = &name
		}
		answer.Groups = append(answer.Groups, g)
	}
	slices.SortFunc(answer.Groups, func(a, b group) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(strings.ToLower(value(a.Name)), strings.ToLower(value(b.Name))))
	})
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// move is someone who joined or left.
type move struct {
	ID   string  `json:"id"`
	Name *string `json:"name"`
	Day  string  `json:"day"`
	// Type and Reason are only for leaving, and nil if the reader may not see them.
	Type   *string `json:"type"`
	Reason *string `json:"reason"`
}

func (s *Service) joiners(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.moves(w, r, v, hireDate, func(_ *employees.Record, stays []stay, _ []history.Row) (all []move) {
		for _, one := range stays {
			all = append(all, move{Day: one.from})
		}
		return all
	})
}

func (s *Service) leavers(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.moves(w, r, v, status, func(_ *employees.Record, stays []stay, rows []history.Row) (all []move) {
		for _, one := range stays {
			if one.to != "" {
				row := rows[one.row]
				all = append(all, move{Day: one.to, Type: row.Values["terminationType"], Reason: row.Values["terminationReason"]})
			}
		}
		return all
	})
}

// moves answers with those of whom v may see the field needed. The database gives rows for
// days to come only to who may change them.
func (s *Service) moves(w http.ResponseWriter, r *http.Request, v *access.Viewer, needed *fields.Field, find func(*employees.Record, []stay, []history.Row) []move) error {
	q := httpapi.ReadQuery(r)
	from, to, page := q.Text("from"), q.Text("to"), q.Int("page", 1, 1, 1_000_000)
	for name, day := range map[string]string{"from": from, "to": to} {
		if !fields.ValidDate(day) {
			q.Wrong(name, "It must be a date such as 2026-12-31.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	start, _ := time.Parse(time.DateOnly, from)
	if to < from || to > start.AddDate(5, 0, 0).Format(time.DateOnly) {
		return httpapi.Invalid(map[string]string{"to": "It must be on or after the first day, and at most 5 years later."})
	}
	people, err := employees.Load(r.Context(), s.DB, v, []*fields.Field{hireDate, originalDate, displayName}, nil)
	if err != nil {
		return err
	}
	rows, ends, err := s.statuses(r.Context(), v)
	if err != nil {
		return err
	}
	leftOut, found := 0, []move{}
	for i := range people {
		p := &people[i]
		if p.Can(needed) < access.View {
			leftOut++
			continue
		}
		for _, one := range find(p, worked(p, rows[p.ID], ends), rows[p.ID]) {
			if from <= one.Day && one.Day <= to {
				one.ID, one.Name = strconv.FormatInt(p.ID, 10), p.Values[displayName.Name]
				found = append(found, one)
			}
		}
	}
	slices.SortStableFunc(found, func(a, b move) int {
		return cmp.Or(strings.Compare(b.Day, a.Day), strings.Compare(strings.ToLower(value(a.Name)), strings.ToLower(value(b.Name))))
	})
	part, more := cut(found, page)
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": part, "count": len(found), "leftOut": leftOut, "hasMore": more})
	return nil
}

// cut returns a page of all, and whether there is another.
func cut[T any](all []T, page int) ([]T, bool) {
	start := min((page-1)*pageSize, len(all))
	end := min(start+pageSize, len(all))
	return all[start:end], end < len(all)
}
