package calendar

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Day is one day of a person: how long they work, and the holiday if it is one.
type Day struct {
	Date    string  `json:"date"`
	Hours   float64 `json:"hours"`
	Holiday *string `json:"holiday"`
}

// from is something that is true from a day on.
type from[T any] struct {
	starts string
	value  T
}

// on finds what is true on a day. The rows are in order.
func on[T any](rows []from[T], day string) (T, bool) {
	for _, row := range slices.Backward(rows) {
		if row.starts <= day {
			return row.value, true
		}
	}
	var none T
	return none, false
}

// person has what decides about someone's holidays and hours.
type person struct {
	id       int64
	country  string
	jobs     []from[[]int64] // options of the lists for job, department and so on
	statuses []from[[]int64]
	weeks    []from[fields.Hours]
}

// DB is a pool, or the transaction of somebody who reads in between.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func loadPerson(ctx context.Context, db DB, id int64) (*person, error) {
	all, err := loadPeople(ctx, db, []int64{id})
	if err != nil {
		return nil, err
	}
	if all[id] == nil {
		return nil, pgx.ErrNoRows
	}
	return all[id], nil
}

func loadPeople(ctx context.Context, db DB, ids []int64) (map[int64]*person, error) {
	all := map[int64]*person{}
	rows, err := db.Query(ctx, "SELECT id, coalesce(country, '') FROM employees WHERE id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var starts, text string
	if _, err := pgx.ForEachRow(rows, []any{&id, &text}, func() error {
		all[id] = &person{id: id, country: text}
		return nil
	}); err != nil {
		return nil, err
	}
	options := func(sql string, add func(*person, from[[]int64])) error {
		rows, err := db.Query(ctx, sql, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var one from[[]int64]
			if err := rows.Scan(&id, &one.starts, &one.value); err != nil {
				rows.Close()
				return err
			}
			if p := all[id]; p != nil {
				add(p, one)
			}
		}
		return rows.Err()
	}
	if err := options(`SELECT employee_id, starts::text, array_remove(ARRAY[job_title_id, department_id, division_id, location_id], NULL)
		FROM job_rows WHERE employee_id = ANY($1) ORDER BY starts, id`, func(p *person, one from[[]int64]) { p.jobs = append(p.jobs, one) }); err != nil {
		return nil, err
	}
	if err := options("SELECT employee_id, starts::text, ARRAY[status_id] FROM status_rows WHERE employee_id = ANY($1) ORDER BY starts, id", func(p *person, one from[[]int64]) { p.statuses = append(p.statuses, one) }); err != nil {
		return nil, err
	}
	if rows, err = db.Query(ctx, "SELECT employee_id, starts::text, hours FROM week_rows WHERE employee_id = ANY($1) ORDER BY starts, id", ids); err != nil {
		return nil, err
	}
	_, err = pgx.ForEachRow(rows, []any{&id, &starts, &text}, func() error {
		if p := all[id]; p != nil {
			week, _ := fields.ParseWeek(text)
			p.weeks = append(p.weeks, from[fields.Hours]{starts, week})
		}
		return nil
	})
	return all, err
}

// CompanyWeek is how long people work who have no week of their own.
func CompanyWeek(ctx context.Context, db DB) (fields.Hours, error) {
	var text string
	err := db.QueryRow(ctx, "SELECT work_week FROM company_settings").Scan(&text)
	week, _ := fields.ParseWeek(text)
	return week, err
}

// inCountry says whether what someone wrote as their country is the one with this code.
func inCountry(text, code string) bool {
	text = strings.TrimSpace(text)
	region, err := language.ParseRegion(code)
	if text == "" || err != nil {
		return false
	}
	if written, err := language.ParseRegion(text); err == nil {
		return written.Canonicalize() == region.Canonicalize()
	}
	return strings.EqualFold(text, display.English.Regions().Name(region))
}

// appliesTo says whether p has the holiday, with the job that they have on day. lists says
// which list an option is in.
func (h *Holiday) appliesTo(p *person, day string, lists map[int64]string) bool {
	a := h.Audience
	if slices.Contains(a.Exempt, p.id) {
		return false
	}
	if slices.Contains(a.Additional, p.id) {
		return true
	}
	if len(h.Countries) > 0 && !slices.ContainsFunc(h.Countries, func(code string) bool { return inCountry(p.country, code) }) {
		return false
	}
	switch a.Mode {
	case "ALL_EMPLOYEES":
		return true
	case "SPECIFIC_EMPLOYEES":
		return slices.Contains(a.Specific, p.id)
	}
	job, _ := on(p.jobs, day)
	status, _ := on(p.statuses, day)
	has := slices.Concat(job, status)
	// One of the chosen locations, and one of the chosen departments, and so on.
	fits := map[string]bool{}
	for _, option := range a.Lists {
		fits[lists[option]] = fits[lists[option]] || slices.Contains(has, option)
	}
	for _, ok := range fits {
		if !ok {
			return false
		}
	}
	return len(fits) > 0
}

// optionLists says which list each option is in.
func optionLists(ctx context.Context, db DB) (map[int64]string, error) {
	rows, err := db.Query(ctx, "SELECT id, list FROM list_options")
	if err != nil {
		return nil, err
	}
	all := map[int64]string{}
	var id int64
	var list string
	_, err = pgx.ForEachRow(rows, []any{&id, &list}, func() error {
		all[id] = list
		return nil
	})
	return all, err
}

// Calendar works out how long people work on a day, one day at a time.
type Calendar struct {
	people   map[int64]*person
	usual    fields.Hours
	lists    map[int64]string
	holidays []Holiday
	known    string
}

// Load reads what decides about the days of employees from first to last. known is the last day
// that counts for the job and week: whoever may not know what is planned gets today. The caller
// asks the access rule.
func Load(ctx context.Context, db DB, employees []int64, first, last, known string) (*Calendar, error) {
	c := &Calendar{known: known}
	var err error
	if c.people, err = loadPeople(ctx, db, employees); err != nil {
		return nil, err
	}
	if c.usual, err = CompanyWeek(ctx, db); err != nil {
		return nil, err
	}
	if c.lists, err = optionLists(ctx, db); err != nil {
		return nil, err
	}
	c.holidays, err = load(ctx, db, first, last)
	return c, err
}

// Day has a day of someone whom Load was asked for.
func (c *Calendar) Day(employee int64, date string) Day {
	day := Day{Date: date}
	p := c.people[employee]
	at, err := time.Parse(time.DateOnly, date)
	if p == nil || err != nil {
		return day
	}
	then := min(date, c.known)
	week, ok := on(p.weeks, then)
	if !ok {
		week = c.usual
	}
	day.Hours = week[(int(at.Weekday())+6)%7]
	for i := range c.holidays {
		if h := &c.holidays[i]; h.on(date) && h.appliesTo(p, then, c.lists) {
			day.Hours, day.Holiday = 0, &h.Name
			break
		}
	}
	return day
}

// Days has each day of an employee from first to last. See Load.
func Days(ctx context.Context, db DB, employee int64, first, last, known string) ([]Day, error) {
	c, err := Load(ctx, db, []int64{employee}, first, last, known)
	if err != nil {
		return nil, err
	}
	if c.people[employee] == nil {
		return nil, pgx.ErrNoRows
	}
	at, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return nil, err
	}
	days := []Day{}
	for ; at.Format(time.DateOnly) <= last; at = at.AddDate(0, 0, 1) {
		days = append(days, c.Day(employee, at.Format(time.DateOnly)))
	}
	return days, nil
}

const mostDays = 366

func (s *Service) workdays(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	first, last := q.Text("start"), q.Text("end")
	for name, day := range map[string]string{"start": first, "end": last} {
		if !fields.ValidDate(day) {
			q.Wrong(name, "It must be a date such as 2026-12-31.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	a, _ := time.Parse(time.DateOnly, first)
	b, _ := time.Parse(time.DateOnly, last)
	if b.Before(a) || b.Sub(a) > (mostDays-1)*24*time.Hour {
		return httpapi.Invalid(map[string]string{"end": "It must be at most a year after the start."})
	}
	id, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	level := v.Field(id, fields.Find("workWeek"))
	if level < access.View {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to see when this employee works.")
	}
	known := v.Today
	if level == access.Edit {
		known = last
	}
	days, err := Days(r.Context(), s.DB, id, first, last, known)
	if err != nil {
		return err
	}
	total := 0.0
	for _, day := range days {
		total += day.Hours
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"days": days, "hours": math.Round(total*100) / 100})
	return nil
}

// HolidaysOf has the holidays with a day from first to last that an employee has, with the job
// of today for what is later. For 0 it has all of them.
func HolidaysOf(ctx context.Context, db DB, employee int64, first, last, today string) ([]Holiday, error) {
	all, err := load(ctx, db, first, last)
	if err != nil || employee == 0 {
		return all, err
	}
	p, err := loadPerson(ctx, db, employee)
	if err != nil {
		return nil, err
	}
	lists, err := optionLists(ctx, db)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(h Holiday) bool { return !h.appliesTo(p, min(h.Start, today), lists) }), nil
}
