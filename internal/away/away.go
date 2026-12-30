package away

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
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on who is away.
type Service struct {
	DB       *pgxpool.Pool
	Company  *company.Company
	Accounts *auth.Service
}

// Routes adds the operations. as asks for a person who is signed in, and browser refuses API
// tokens too.
func (s *Service) Routes(mux *http.ServeMux, as, browser func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/away", as(s.show))
	mux.HandleFunc("PUT "+auth.Path+"/away/settings", as(s.setSettings))
	mux.HandleFunc("GET "+auth.Path+"/away/feed", browser(s.feed))
	mux.HandleFunc("POST "+auth.Path+"/away/feed", browser(s.addFeed))
	mux.HandleFunc("DELETE "+auth.Path+"/away/feed", browser(s.endFeed))
	mux.HandleFunc("GET "+auth.Path+"/calendar/{file}", s.readFeed)
	mux.HandleFunc("GET /api/v1/time_off/whos_out", as(s.whosOut))
	mux.HandleFunc("GET /api/v1/whos-out", as(s.whosOutV1))
}

var errNotHere = httpapi.Fail(http.StatusForbidden, "Who is away is for people who work here.")

// Person is someone whom the viewer sees here.
type Person struct {
	ID   int64
	Name string
	// Private is whether the viewer may see their time off, with the reasons and for all time.
	Private  bool
	Absences []Absence

	first, last string
	// What the viewer may not know is missing in these.
	photo, title                   *string
	firstName, lastName            string
	department, division, location int64
}

// On says whether they are away on a day, or on a part of it.
func (p *Person) On(day string) bool {
	return slices.ContainsFunc(p.Absences, func(a Absence) bool { return a.Start <= day && day <= a.End })
}

// Filter narrows who is shown. It never shows more people. Empty lists are for any.
type Filter struct {
	Reports                                      bool
	Employees, Departments, Divisions, Locations []int64
}

func (f *Filter) fits(v *access.Viewer, p *Person) bool {
	in := func(ids []int64, id int64) bool { return len(ids) == 0 || id != 0 && slices.Contains(ids, id) }
	return (!f.Reports || v.Reports(p.ID)) && in(f.Employees, p.ID) && in(f.Departments, p.department) && in(f.Divisions, p.division) && in(f.Locations, p.location)
}

func pick(all []Person, v *access.Viewer, f Filter) []Person {
	return slices.DeleteFunc(slices.Clone(all), func(p Person) bool { return !f.fits(v, &p) })
}

// visible has everyone whose absences v sees, by name. This is the rule: their own, those of
// their team or of everyone if the company wants that, and those whose time off a role shows.
func (s *Service) visible(ctx context.Context, v *access.Viewer) ([]Person, error) {
	if v.NotHere() {
		return nil, errNotHere
	}
	if err := v.LoadTeam(ctx, s.DB); err != nil {
		return nil, err
	}
	var everyone bool
	var directory []string
	if err := s.DB.QueryRow(ctx, "SELECT away_everyone, ARRAY(SELECT field FROM directory_fields) FROM company_settings").Scan(&everyone, &directory); err != nil {
		return nil, err
	}
	everyone = everyone && v.WorksHere()
	// What else is told about someone is only what the viewer can find elsewhere too.
	may := func(id int64, name string) bool {
		return v.WorksHere() && slices.Contains(directory, name) || v.Field(id, fields.Find(name)) >= access.View
	}
	wanted := []*fields.Field{}
	for _, name := range []string{"displayName", "firstName", "lastName", "status", "hireDate", "photoUrl", "jobTitle"} {
		wanted = append(wanted, fields.Find(name))
	}
	records, err := employees.LoadAll(ctx, s.DB, v.Today, wanted, nil)
	if err != nil {
		return nil, err
	}
	jobs := map[int64][3]int64{}
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT ON (employee_id) employee_id, coalesce(department_id, 0), coalesce(division_id, 0), coalesce(location_id, 0)
		FROM job_rows WHERE starts <= $1::text::date ORDER BY employee_id, starts DESC, id DESC`, v.Today)
	if err != nil {
		return nil, err
	}
	var id int64
	var job [3]int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &job[0], &job[1], &job[2]}, func() error {
		jobs[id] = job
		return nil
	}); err != nil {
		return nil, err
	}
	all := []Person{}
	for _, e := range records {
		if hired := e.Values["hireDate"]; *e.Values["status"] != "Active" || hired != nil && *hired > v.Today {
			continue
		}
		p := Person{ID: e.ID, Name: *e.Values["displayName"], Private: v.Field(e.ID, fields.TimeOff) >= access.View}
		p.firstName, p.lastName = value(e.Values["firstName"]), value(e.Values["lastName"])
		if !p.Private && !everyone && e.ID != v.Employee && !v.InTeam(e.ID) {
			continue
		}
		p.first, p.last = Window(v.Today)
		if may(e.ID, "photoUrl") {
			p.photo = e.Values["photoUrl"]
		}
		if may(e.ID, "jobTitle") {
			p.title = e.Values["jobTitle"]
		}
		for i, one := range []struct {
			name string
			into *int64
		}{{"department", &p.department}, {"division", &p.division}, {"location", &p.location}} {
			if may(e.ID, one.name) {
				*one.into = jobs[e.ID][i]
			}
		}
		all = append(all, p)
	}
	slices.SortStableFunc(all, func(a, b Person) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all, nil
}

// Away has everyone whom v sees and who is away on a day from first to last, by name. It has
// all of an absence, as far as v may know it.
func (s *Service) Away(ctx context.Context, v *access.Viewer, f Filter, first, last string) ([]Person, error) {
	all, err := s.visible(ctx, v)
	if err != nil {
		return nil, err
	}
	return s.absent(ctx, pick(all, v, f), first, last)
}

func (s *Service) absent(ctx context.Context, all []Person, first, last string) ([]Person, error) {
	// Absences are joined with days around what was asked for. Whoever may see someone's time off
	// isn't bound to the window, and needs only those. Others may not see beyond the window, and
	// aren't looked at if nothing of it was asked for.
	near, far := addDays(first, -31), addDays(last, 31)
	low, high := near, far
	ids := []int64{}
	all = slices.DeleteFunc(all, func(p Person) bool { return !p.Private && (p.last < first || last < p.first) })
	for i := range all {
		p := &all[i]
		if p.Private {
			p.first, p.last = near, far
		}
		low, high = min(low, p.first), max(high, p.last)
		ids = append(ids, p.ID)
	}
	if len(all) == 0 {
		return all, nil
	}
	rows, err := s.DB.Query(ctx, `SELECT q.employee_id, d.day::text, min(q.id), coalesce(sum(d.amount) FILTER (WHERE t.units = 'days'), 0)::float8, coalesce(sum(d.amount) FILTER (WHERE t.units = 'hours'), 0)::float8
		FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id JOIN time_off_types t ON t.id = q.type_id
		WHERE q.state = 'approved' AND q.employee_id = ANY($1) AND d.day BETWEEN $2::text::date AND $3::text::date GROUP BY 1, 2 ORDER BY 1, 2`, ids, low, high)
	if err != nil {
		return nil, err
	}
	type taken struct {
		Day
		hours float64
	}
	days := map[int64][]taken{}
	var id int64
	var one taken
	if _, err := pgx.ForEachRow(rows, []any{&id, &one.Date, &one.Request, &one.Part, &one.hours}, func() error {
		days[id] = append(days[id], one)
		return nil
	}); err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(p Person) bool { return days[p.ID] == nil })
	ids = ids[:0]
	for _, p := range all {
		ids = append(ids, p.ID)
	}
	plan, err := calendar.Load(ctx, s.DB, ids, low, high, high)
	if err != nil {
		return nil, err
	}
	out := []Person{}
	for _, p := range all {
		// Only the days that matter are worked out, because there can be thousands of people.
		hours := func(day string) float64 { return plan.Day(p.ID, day).Hours }
		var of []Day
		for _, day := range days[p.ID] {
			// A day that became free after someone took it is still theirs.
			if h := hours(day.Date); h > 0 {
				day.Part += day.hours / h
			} else {
				day.Part = 1
			}
			of = append(of, day.Day)
		}
		// Nothing outside of what the viewer may know has a say in what is joined.
		of = slices.DeleteFunc(of, func(day Day) bool { return day.Date < p.first || day.Date > p.last })
		for _, a := range absences(of, func(day string) bool { return hours(day) > 0 }) {
			if a.End >= first && a.Start <= last {
				p.Absences = append(p.Absences, a)
			}
		}
		if len(p.Absences) > 0 {
			out = append(out, p)
		}
	}
	return out, nil
}

const pageSize = 100

type settings struct {
	Everyone bool `json:"everyone"`
	Feeds    bool `json:"feeds"`
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func text(id int64) string { return strconv.FormatInt(id, 10) }

func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	month := q.Text("month")
	if month == "" {
		month = v.Today[:7]
	}
	at, err := time.Parse(time.DateOnly, month+"-01")
	if err != nil || at.Year() < 1900 || at.Year() > 2200 {
		q.Wrong("month", "It must be a month such as 2026-12.")
	}
	who := "all"
	if q.Has("who") {
		who = q.OneOf("who", "all", "reports")
	}
	f := Filter{Reports: who == "reports"}
	for name, into := range map[string]*[]int64{"department": &f.Departments, "location": &f.Locations} {
		if value := q.Text(name); value != "" {
			id, ok := httpapi.ParseID(value)
			if !ok {
				q.Wrong(name, "It must be an id.")
			}
			*into = []int64{id}
		}
	}
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	all, err := s.visible(r.Context(), v)
	if err != nil {
		return err
	}
	begins, ends := month+"-01", at.AddDate(0, 1, -1).Format(time.DateOnly)
	people, err := s.absent(r.Context(), pick(all, v, f), begins, ends)
	if err != nil {
		return err
	}
	holidays, err := calendar.HolidaysOf(r.Context(), s.DB, v.Employee, begins, ends, v.Today)
	if err != nil {
		return err
	}
	type absence struct {
		Start string   `json:"start"`
		End   string   `json:"end"`
		Parts []string `json:"parts"`
	}
	type person struct {
		ID       string    `json:"id"`
		Name     string    `json:"name"`
		Photo    *string   `json:"photo"`
		Absences []absence `json:"absences"`
	}
	type holiday struct {
		Name  string `json:"name"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
	type option struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	answer := struct {
		Today       string    `json:"today"`
		First       string    `json:"first"`
		Last        string    `json:"last"`
		People      []person  `json:"people"`
		More        bool      `json:"hasMore"`
		Holidays    []holiday `json:"holidays"`
		Reports     bool      `json:"reports"`
		Departments []option  `json:"departments"`
		Locations   []option  `json:"locations"`
		Feeds       bool      `json:"feeds"`
		Settings    *settings `json:"settings"`
	}{Today: v.Today, People: []person{}, Holidays: []holiday{}, Reports: v.HasReports(), Departments: []option{}, Locations: []option{}}
	answer.First, answer.Last = Window(v.Today)
	from := min((page-1)*pageSize, len(people))
	to := min(from+pageSize, len(people))
	answer.More = to < len(people)
	for _, p := range people[from:to] {
		one := person{text(p.ID), p.Name, p.photo, []absence{}}
		for _, a := range p.Absences {
			one.Absences = append(one.Absences, absence{a.Start, a.End, a.Parts})
		}
		answer.People = append(answer.People, one)
	}
	for _, h := range holidays {
		answer.Holidays = append(answer.Holidays, holiday{h.Name, h.Start, h.Last()})
	}
	var departments, locations []int64
	for _, p := range all {
		departments, locations = append(departments, p.department), append(locations, p.location)
	}
	rows, err := s.DB.Query(r.Context(), "SELECT id::text, name, id = ANY($1) FROM list_options WHERE id = ANY($1) OR id = ANY($2) ORDER BY lower(name)", departments, locations)
	if err != nil {
		return err
	}
	var o option
	var department bool
	if _, err := pgx.ForEachRow(rows, []any{&o.ID, &o.Name, &department}, func() error {
		if department {
			answer.Departments = append(answer.Departments, o)
		} else {
			answer.Locations = append(answer.Locations, o)
		}
		return nil
	}); err != nil {
		return err
	}
	var set settings
	if err := s.DB.QueryRow(r.Context(), "SELECT away_everyone, away_feeds FROM company_settings").Scan(&set.Everyone, &set.Feeds); err != nil {
		return err
	}
	answer.Feeds = set.Feeds
	if v.User.Administrator {
		answer.Settings = &set
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
	}
	body, err := httpapi.ReadKnown[struct{ Everyone, Feeds *bool }](w, r)
	if err != nil {
		return err
	}
	if body.Everyone == nil || body.Feeds == nil {
		return httpapi.Fail(http.StatusBadRequest, "It must have everyone and feeds.")
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "UPDATE company_settings SET away_everyone = $1, away_feeds = $2", *body.Everyone, *body.Feeds); err != nil {
			return err
		}
		if *body.Feeds {
			return nil
		}
		// The addresses don't come back when feeds are switched on again.
		_, err := tx.Exec(r.Context(), "DELETE FROM away_feeds")
		return err
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
