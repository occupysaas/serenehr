// Package jobs has the jobs that a company looks for people for, and the page where anyone
// reads the open ones.
package jobs

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on openings.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
	// Origin is the site's public address.
	Origin func(*http.Request) string
}

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/jobs", as(s.list))
	mux.HandleFunc("POST "+auth.Path+"/jobs", as(s.create))
	mux.HandleFunc("GET "+auth.Path+"/jobs/options", as(s.options))
	mux.HandleFunc("GET "+auth.Path+"/jobs/people", as(s.findPeople))
	mux.HandleFunc("POST "+auth.Path+"/jobs/preview", as(s.preview))
	mux.HandleFunc("GET "+auth.Path+"/jobs/{id}", as(s.details))
	mux.HandleFunc("PATCH "+auth.Path+"/jobs/{id}", as(s.change))
	mux.HandleFunc("DELETE "+auth.Path+"/jobs/{id}", as(s.remove))
	mux.HandleFunc("POST "+auth.Path+"/jobs/{id}/still-hiring", as(s.confirm))
	mux.HandleFunc("POST "+auth.Path+"/jobs/{id}/restore", as(s.restore))
	mux.HandleFunc("GET "+auth.Path+"/careers-settings", as(s.settings))
	mux.HandleFunc("PUT "+auth.Path+"/careers-settings", as(s.setSettings))
	// The public page, for people without an account.
	mux.HandleFunc("GET /careers", httpapi.Handle(s.careersList))
	mux.HandleFunc("GET /careers/{$}", httpapi.Handle(s.careersList))
	mux.HandleFunc("GET /careers/{id}", httpapi.Handle(s.careersJob))
	mux.HandleFunc("GET /careers/style.css", careersStyle)
	mux.HandleFunc("GET /api/v1/applicant_tracking/jobs", as(s.summaries))
	mux.HandleFunc("POST /api/v1/applicant_tracking/job_opening", as(s.createFromForm))
	mux.HandleFunc("GET /api/v1/applicant_tracking/hiring_leads", as(s.hiringLeads))
	mux.HandleFunc("GET /api/v1/applicant_tracking/locations", as(s.locations))
}

const (
	draft    = "Draft"
	open     = "Open"
	onHold   = "On Hold"
	filled   = "Filled"
	canceled = "Canceled"
	deleted  = "Deleted"

	// days is how long an opening stays open without anyone looking after it, and warnDays
	// how many of the last ones have a warning.
	days     = 60
	warnDays = 14
	pageSize = 50
)

var statuses = []string{draft, open, onHold, filled, canceled}

// places are the three kinds by BambooHR's number.
var places = []string{"onSite", "remote", "hybrid"}

// statusNow is the status that counts on the day $1. An open one that nobody looked after is on
// hold, everywhere and without anything that has to run each night.
var statusNow = "CASE WHEN j.deleted_at IS NOT NULL THEN 'Deleted' WHEN j.status = 'Open' AND $1::text::date - j.active_on > " + strconv.Itoa(days) + " THEN 'On Hold' ELSE j.status END"

// visible are the openings that someone sees: $2 is whether they manage all, and $3 the employee.
const visible = `($2::boolean OR j.deleted_at IS NULL AND (j.lead_id = $3::bigint OR EXISTS (SELECT FROM job_teams t WHERE t.opening_id = j.id AND t.employee_id = $3::bigint)))`

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type opening struct {
	id    int64
	title string
	// chosen is the status that someone gave it, and status the one that counts today.
	chosen, status       string
	department, location *string
	departmentID         *int64
	locationID           *int64
	place                int
	employment           string
	experience           string
	compensation         string
	description          string
	code                 string
	lead                 *int64
	team                 []int64
	createdAt, changedAt time.Time
	postedAt             *time.Time
	activeOn             string
	// holdOn is the day on which it goes on hold if nobody looks after it.
	holdOn string
	// left is how many days it stays open, today included.
	left    int
	deleted bool
}

// expired says whether it is on hold only because nobody looked after it.
func (o *opening) expired() bool { return !o.deleted && o.chosen == open && o.status == onHold }

const columns = `j.id, j.title, j.status, d.name, l.name, j.department_id, j.location_id, j.place, j.employment_type, j.experience, j.compensation, j.description,
	j.internal_code, j.lead_id, ARRAY(SELECT t.employee_id FROM job_teams t WHERE t.opening_id = j.id ORDER BY t.employee_id), j.created_at, j.changed_at, j.posted_at,
	j.active_on::text, j.deleted_at IS NOT NULL`

// load reads openings. The day is $1 in where.
func load(ctx context.Context, db querier, where, today string, args ...any) ([]*opening, error) {
	return read(ctx, db, columns, where, today, args...)
}

// loadList leaves the descriptions out. Together they can be large.
func loadList(ctx context.Context, db querier, where, today string, args ...any) ([]*opening, error) {
	return read(ctx, db, strings.Replace(columns, "j.description", "''", 1), where, today, args...)
}

func read(ctx context.Context, db querier, columns, where, today string, args ...any) ([]*opening, error) {
	rows, err := db.Query(ctx, "SELECT "+columns+", "+statusNow+", (j.active_on + "+strconv.Itoa(days+1)+")::text, j.active_on + "+strconv.Itoa(days+1)+` - $1::text::date
		FROM job_openings j LEFT JOIN list_options d ON d.id = j.department_id LEFT JOIN list_options l ON l.id = j.location_id `+where, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]*opening{}, rows, func(row pgx.CollectableRow) (*opening, error) {
		o := &opening{}
		return o, row.Scan(&o.id, &o.title, &o.chosen, &o.department, &o.location, &o.departmentID, &o.locationID, &o.place, &o.employment, &o.experience, &o.compensation, &o.description,
			&o.code, &o.lead, &o.team, &o.createdAt, &o.changedAt, &o.postedAt, &o.activeOn, &o.deleted, &o.status, &o.holdOn, &o.left)
	})
}

var errNone = httpapi.Fail(http.StatusNotFound, "There is no opening with this id.")

// find reads the opening in the path. A hidden one is like one that doesn't exist. lock keeps
// others from changing it until the end of the transaction.
func find(r *http.Request, db querier, v *access.Viewer, lock bool) (*opening, Rights, error) {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return nil, Rights{}, errNone
	}
	where := "WHERE j.id = $2"
	if lock {
		where += " FOR UPDATE OF j"
	}
	all, err := load(r.Context(), db, where, v.Today, id)
	if err != nil {
		return nil, Rights{}, err
	}
	if len(all) == 0 || !may(v, all[0]).See {
		return nil, Rights{}, errNone
	}
	return all[0], may(v, all[0]), nil
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	here bool
}

func text(id int64) string { return strconv.FormatInt(id, 10) }

// people finds the names of employees and whether they still work here. nil is everyone.
func people(ctx context.Context, db querier, today string, ids []int64) (map[int64]person, error) {
	all := map[int64]person{}
	if ids != nil && len(ids) == 0 {
		return all, nil
	}
	records, err := employees.LoadAll(ctx, db, today, []*fields.Field{fields.Find("displayName"), fields.Find("status")}, ids)
	for _, e := range records {
		p := person{ID: text(e.ID)}
		if name := e.Values["displayName"]; name != nil {
			p.Name = *name
		}
		p.here = e.Values["status"] != nil && *e.Values["status"] == "Active"
		all[e.ID] = p
	}
	return all, err
}

// line is an opening in our list.
type line struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Status     string  `json:"status"`
	Department *string `json:"department"`
	Place      string  `json:"place"`
	Location   *string `json:"location"`
	Lead       *person `json:"lead"`
	// LeadMissing is true if there is none, or they don't work here anymore.
	LeadMissing bool   `json:"leadMissing"`
	ActiveOn    string `json:"activeOn"`
	// HoldOn is only there in the last days.
	HoldOn  *string `json:"onHoldOn"`
	Expired bool    `json:"expired"`
	Rights  Rights  `json:"rights"`
}

func asLine(v *access.Viewer, o *opening, names map[int64]person) line {
	l := line{ID: text(o.id), Title: o.title, Status: o.status, Department: o.department, Place: places[o.place], Location: o.location,
		LeadMissing: true, ActiveOn: o.activeOn, Expired: o.expired(), Rights: may(v, o)}
	if o.lead != nil {
		if p, ok := names[*o.lead]; ok {
			l.Lead, l.LeadMissing = &p, !p.here
		}
	}
	if o.status == open && o.left <= warnDays {
		l.HoldOn = &o.holdOn
	}
	return l
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	q := httpapi.ReadQuery(r)
	status := q.OneOf("status", append(slices.Clone(statuses), deleted)...)
	page := q.Int("page", 1, 1, 100000)
	if err := q.Err(); err != nil {
		return err
	}
	all, err := loadList(ctx, s.DB, "WHERE "+visible+" AND CASE WHEN $4 = '' THEN j.deleted_at IS NULL ELSE "+statusNow+" = $4 END ORDER BY j.id DESC LIMIT $5 OFFSET $6",
		v.Today, manages(v), member(v), status, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return err
	}
	counts := map[string]int{deleted: 0}
	for _, one := range statuses {
		counts[one] = 0
	}
	rows, err := s.DB.Query(ctx, "SELECT "+statusNow+", count(*) FROM job_openings j WHERE "+visible+" GROUP BY 1", v.Today, manages(v), member(v))
	if err != nil {
		return err
	}
	var name string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&name, &n}, func() error { counts[name] = n; return nil }); err != nil {
		return err
	}
	shown := all[:min(len(all), pageSize)]
	leads := []int64{}
	for _, o := range shown {
		if o.lead != nil {
			leads = append(leads, *o.lead)
		}
	}
	names, err := people(ctx, s.DB, v.Today, leads)
	if err != nil {
		return err
	}
	lines := []line{}
	for _, o := range shown {
		lines = append(lines, asLine(v, o, names))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"jobs": lines, "hasMore": len(all) > pageSize, "counts": counts, "canCreate": manages(v)})
	return nil
}

func (s *Service) details(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	o, _, err := find(r, s.DB, v, false)
	if err != nil {
		return err
	}
	ids := slices.Clone(o.team)
	if o.lead != nil {
		ids = append(ids, *o.lead)
	}
	names, err := people(r.Context(), s.DB, v.Today, ids)
	if err != nil {
		return err
	}
	answer := struct {
		line
		Employment   string   `json:"employmentType"`
		Experience   string   `json:"experience"`
		Compensation string   `json:"compensation"`
		Description  string   `json:"description"`
		Code         string   `json:"internalCode"`
		Team         []person `json:"team"`
		// Blocks is the description as the public page shows it.
		Blocks []block `json:"blocks"`
		Public *string `json:"publicPath"`
		// Changed tells whether someone else changed it meanwhile.
		Changed time.Time `json:"changedAt"`
	}{asLine(v, o, names), o.employment, o.experience, o.compensation, o.description, o.code, []person{}, blocks(o.description), nil, o.changedAt}
	set, err := readSettings(r.Context(), s.DB)
	if err != nil {
		return err
	}
	if set.On && o.status == open {
		path := "/careers/" + text(o.id)
		answer.Public = &path
	}
	for _, id := range o.team {
		answer.Team = append(answer.Team, names[id])
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// hiring refuses whoever neither manages openings nor is on a team.
func (s *Service) hiring(ctx context.Context, v *access.Viewer) error {
	var allowed bool
	if err := s.DB.QueryRow(ctx, "SELECT $1::boolean OR EXISTS ("+access.OnHiringTeam+")", manages(v), member(v)).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return errForbidden
	}
	return nil
}

// options are the choices of the form. Whoever is on a team may read them, also without the
// permission to manage lists.
func (s *Service) options(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := s.hiring(r.Context(), v); err != nil {
		return err
	}
	all := map[string][]string{"departments": {}, "locations": {}}
	rows, err := s.DB.Query(r.Context(), "SELECT list || 's', name FROM list_options WHERE list IN ('department', 'location') AND NOT archived ORDER BY lower(name)")
	if err != nil {
		return err
	}
	var list, name string
	if _, err := pgx.ForEachRow(rows, []any{&list, &name}, func() error { all[list] = append(all[list], name); return nil }); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

// findPeople finds who can lead an opening or join its team.
func (s *Service) findPeople(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	q := httpapi.ReadQuery(r)
	search := strings.ToLower(strings.TrimSpace(q.Text("search")))
	if err := q.Err(); err != nil {
		return err
	}
	known, err := people(r.Context(), s.DB, v.Today, nil)
	if err != nil {
		return err
	}
	found := []person{}
	for _, p := range known {
		if p.here && strings.Contains(strings.ToLower(p.Name), search) {
			found = append(found, p)
		}
	}
	slices.SortFunc(found, func(a, b person) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	const most = 20
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": found[:min(len(found), most)], "more": len(found) > most})
	return nil
}

// preview shows a description as the public page would.
func (s *Service) preview(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := s.hiring(r.Context(), v); err != nil {
		return err
	}
	body, err := httpapi.Read[struct {
		Description string `json:"description"`
	}](w, r)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"blocks": blocks(body.Description)})
	return nil
}
