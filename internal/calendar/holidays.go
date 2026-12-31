// Package calendar knows the company's holidays, and when each person works.
package calendar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"golang.org/x/text/language"
)

// Service answers the operations on holidays and working days.
type Service struct{ DB *pgxpool.Pool }

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/holidays", as(managers(s.list)))
	mux.HandleFunc("POST /api/v1/holidays", as(managers(s.create)))
	mux.HandleFunc("GET /api/v1/holidays/{id}", as(managers(s.get)))
	mux.HandleFunc("PATCH /api/v1/holidays/{id}", as(managers(s.update)))
	mux.HandleFunc("DELETE /api/v1/holidays/{id}", as(managers(s.remove)))
	mux.HandleFunc("GET "+auth.Path+"/holidays", as(s.show))
	mux.HandleFunc("PUT "+auth.Path+"/work-week", as(managers(s.setWeek)))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/workdays", as(s.workdays))
}

// managers lets in who may change holidays. The full form of one names people.
func managers(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.May(access.ManageHolidays) {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to manage holidays.")
		}
		return h(w, r, v)
	}
}

// Audience says who has a holiday.
type Audience struct {
	Mode       string  `json:"mode"`
	Lists      []int64 `json:"filterListValueIds"`
	Specific   []int64 `json:"specificEmployeeIds"`
	Additional []int64 `json:"additionalEmployeeIds"`
	Exempt     []int64 `json:"exemptEmployeeIds"`
}

// StatusHours are the paid hours for an employment status.
type StatusHours struct {
	Status int64  `json:"employmentStatusListValueId"`
	Hours  string `json:"hours"`
}

// Pay is kept for programs. Nothing here works with it.
type Pay struct {
	Mode       string        `json:"mode"`
	Hours      *string       `json:"defaultHours"`
	ByStatus   []StatusHours `json:"hoursByEmploymentStatus"`
	Multiplier *string       `json:"multiplier"`
}

// Holiday is one in the form of BambooHR's API.
type Holiday struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Start     string     `json:"startDate"`
	End       *string    `json:"endDate"`
	Public    bool       `json:"isPublic"`
	Countries []string   `json:"countryCodes"`
	Audience  Audience   `json:"audience"`
	Pay       *Pay       `json:"holidayPay"`
	Global    *string    `json:"globalHolidayUuid"`
	Created   time.Time  `json:"createdAt"`
	Updated   time.Time  `json:"updatedAt"`
	Deleted   *time.Time `json:"deletedAt"`
}

// Last is the last day of it.
func (h *Holiday) Last() string {
	if h.End != nil {
		return *h.End
	}
	return h.Start
}

func (h *Holiday) on(day string) bool { return h.Start <= day && day <= h.Last() }

const columns = "id, name, starts::text, ends::text, public, countries, audience, pay, NULL::text, created_at, updated_at, deleted_at"

// load finds the holidays that have a day from first to last, in order.
func load(ctx context.Context, db *pgxpool.Pool, first, last string) ([]Holiday, error) {
	rows, err := db.Query(ctx, "SELECT "+columns+" FROM holidays WHERE deleted_at IS NULL AND starts <= $2::text::date AND coalesce(ends, starts) >= $1::text::date ORDER BY starts, id", first, last)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Holiday])
}

// wrong is how this part of BambooHR's API answers wrong values.
func wrong(problems map[string]string) error {
	return &httpapi.Error{Status: http.StatusUnprocessableEntity, Message: "Some fields need another value.", Fields: problems}
}

var decimal = regexp.MustCompile(`^\d{1,3}(\.\d{1,2})?$`)

// number writes a decimal with two places.
func number(text *string) bool {
	if !decimal.MatchString(*text) {
		return false
	}
	value, err := strconv.ParseFloat(*text, 64)
	*text = strconv.FormatFloat(value, 'f', 2, 64)
	return err == nil
}

func (h *Holiday) check(ctx context.Context, tx pgx.Tx) error {
	bad := map[string]string{}
	h.Name = strings.TrimSpace(h.Name)
	if h.Name == "" || len([]rune(h.Name)) > 255 || strings.ContainsFunc(h.Name, unicode.IsControl) {
		bad["name"] = "It must be a name of at most 255 characters."
	}
	if !fields.ValidDate(h.Start) {
		bad["startDate"] = "It must be a date such as 2026-12-31."
	}
	if h.End != nil && (!fields.ValidDate(*h.End) || *h.End < h.Start) {
		bad["endDate"] = "It must be a date that isn't before the first."
	}
	if h.Countries == nil {
		h.Countries = []string{}
	}
	for i, code := range h.Countries {
		region, err := language.ParseRegion(code)
		if len(code) != 2 || err != nil || !region.IsCountry() {
			bad["countryCodes"] = "Each must be a country's code with two letters, such as US."
		}
		h.Countries[i] = strings.ToUpper(code)
	}

	a := &h.Audience
	lists, people := []int64{}, []int64{}
	for _, ids := range []*[]int64{&a.Lists, &a.Specific, &a.Additional, &a.Exempt} {
		if *ids == nil {
			*ids = []int64{}
		}
	}
	switch {
	case a.Mode != "ALL_EMPLOYEES" && a.Mode != "FILTERED" && a.Mode != "SPECIFIC_EMPLOYEES":
		bad["audience"] = "The mode must be ALL_EMPLOYEES, FILTERED or SPECIFIC_EMPLOYEES."
	case (a.Mode == "FILTERED") != (len(a.Lists) > 0):
		bad["audience"] = "filterListValueIds belong to the mode FILTERED, which needs at least one."
	case a.Mode != "SPECIFIC_EMPLOYEES" && len(a.Specific) > 0 || a.Mode == "SPECIFIC_EMPLOYEES" && len(a.Specific)+len(a.Additional) == 0:
		bad["audience"] = "specificEmployeeIds belong to the mode SPECIFIC_EMPLOYEES, which needs at least one."
	}
	lists = append(lists, a.Lists...)
	people = slices.Concat(people, a.Specific, a.Additional, a.Exempt)

	statuses := []int64{}
	if p := h.Pay; p != nil {
		if p.ByStatus == nil {
			p.ByStatus = []StatusHours{}
		}
		switch p.Mode {
		case "HOURS_BY_STATUS":
			if p.Multiplier != nil || p.Hours != nil && !number(p.Hours) {
				bad["holidayPay"] = "The hours must be numbers such as 8.00, without a multiplier."
			}
			for i := range p.ByStatus {
				statuses = append(statuses, p.ByStatus[i].Status)
				if !number(&p.ByStatus[i].Hours) {
					bad["holidayPay"] = "The hours must be numbers such as 8.00."
				}
			}
		case "MULTIPLIER":
			if p.Multiplier == nil || !number(p.Multiplier) || p.Hours != nil || len(p.ByStatus) > 0 {
				bad["holidayPay"] = "The multiplier must be a number such as 1.50, without hours."
			}
		default:
			bad["holidayPay"] = "The mode must be HOURS_BY_STATUS or MULTIPLIER."
		}
	}
	var missing [3]bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT unnest($1::bigint[]) EXCEPT SELECT id FROM list_options WHERE list = ANY ('{jobTitle,department,division,location,employmentHistoryStatus}')),
			EXISTS (SELECT unnest($2::bigint[]) EXCEPT SELECT id FROM employees),
			EXISTS (SELECT unnest($3::bigint[]) EXCEPT SELECT id FROM list_options WHERE list = 'employmentHistoryStatus')`,
		lists, people, statuses).Scan(&missing[0], &missing[1], &missing[2]); err != nil {
		return err
	}
	if missing[0] || missing[1] {
		bad["audience"] = "One of the ids doesn't exist."
	}
	if missing[2] {
		bad["holidayPay"] = "One of the employment statuses doesn't exist."
	}
	if len(bad) > 0 {
		return wrong(bad)
	}
	return nil
}

var errHoliday = httpapi.Fail(http.StatusNotFound, "There is no holiday with this id.")

func one(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id int64, more string) (Holiday, error) {
	rows, err := db.Query(ctx, "SELECT "+columns+" FROM holidays WHERE id = $1 AND deleted_at IS NULL"+more, id)
	if err != nil {
		return Holiday{}, err
	}
	h, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Holiday])
	if errors.Is(err, pgx.ErrNoRows) {
		return h, errHoliday
	}
	return h, err
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, _ := httpapi.ParseID(r.PathValue("id"))
	h, err := one(r.Context(), s.DB, id, "")
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, h)
	return nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name      string    `json:"name"`
		Start     string    `json:"startDate"`
		End       *string   `json:"endDate"`
		Public    *bool     `json:"isPublic"`
		Countries []string  `json:"countryCodes"`
		Audience  *Audience `json:"audience"`
		Pay       *Pay      `json:"holidayPay"`
		Global    *string   `json:"globalHolidayUuid"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Global != nil {
		return httpapi.Fail(http.StatusNotFound, "This server has no catalog of holidays.")
	}
	if body.Audience == nil {
		return wrong(map[string]string{"audience": "It is missing."})
	}
	h := Holiday{Name: body.Name, Start: body.Start, End: body.End, Public: body.Public == nil || *body.Public, Countries: body.Countries, Audience: *body.Audience, Pay: body.Pay}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := h.check(r.Context(), tx); err != nil {
			return err
		}
		err := tx.QueryRow(r.Context(), `INSERT INTO holidays (name, starts, ends, public, countries, audience, pay)
			VALUES ($1, $2::text::date, $3::text::date, $4, $5, $6, $7) RETURNING id`, h.Name, h.Start, h.End, h.Public, h.Countries, h.Audience, h.Pay).Scan(&h.ID)
		if err != nil {
			return err
		}
		h, err = one(r.Context(), tx, h.ID, "")
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, h)
	return nil
}

// patch changes what a JSON Merge Patch names.
func (h *Holiday) patch(changes map[string]json.RawMessage) error {
	into := map[string]any{"name": &h.Name, "startDate": &h.Start, "isPublic": &h.Public, "countryCodes": &h.Countries}
	bad := map[string]string{}
	for name, value := range changes {
		null := string(value) == "null"
		var err error
		switch {
		case name == "endDate":
			h.End = nil
			err = json.Unmarshal(value, &h.End)
		case name == "holidayPay":
			h.Pay = nil
			err = json.Unmarshal(value, &h.Pay)
		case name == "audience" && !null:
			h.Audience = Audience{}
			err = json.Unmarshal(value, &h.Audience)
		case into[name] == nil || null:
			err = errors.ErrUnsupported
		default:
			if name == "countryCodes" {
				h.Countries = nil
			}
			err = json.Unmarshal(value, into[name])
		}
		if err != nil {
			bad[name] = "It can't be changed to this."
		}
	}
	if len(bad) > 0 {
		return wrong(bad)
	}
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/merge-patch+json" {
		return httpapi.Fail(http.StatusUnsupportedMediaType, "The content type must be application/merge-patch+json.")
	}
	body, err := httpapi.Read[map[string]json.RawMessage](w, r)
	if err != nil {
		return err
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	var h Holiday
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if h, err = one(r.Context(), tx, id, " FOR UPDATE"); err != nil {
			return err
		}
		if err := h.patch(body); err != nil {
			return err
		}
		if err := h.check(r.Context(), tx); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE holidays SET name = $2, starts = $3::text::date, ends = $4::text::date, public = $5, countries = $6, audience = $7, pay = $8,
			updated_at = now() WHERE id = $1`, id, h.Name, h.Start, h.End, h.Public, h.Countries, h.Audience, h.Pay); err != nil {
			return err
		}
		h, err = one(r.Context(), tx, id, "")
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, h)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	if id, ok := httpapi.ParseID(r.PathValue("id")); ok {
		if _, err := s.DB.Exec(r.Context(), "UPDATE holidays SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL", id); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// sortable are the values that a list can be filtered and sorted by, as text that compares
// in the right order.
var sortable = map[string]func(*Holiday) string{
	"id":        func(h *Holiday) string { return fmt.Sprintf("%020d", h.ID) },
	"name":      func(h *Holiday) string { return strings.ToLower(h.Name) },
	"startDate": func(h *Holiday) string { return h.Start },
	"endDate": func(h *Holiday) string {
		if h.End == nil {
			return ""
		}
		return *h.End
	},
	"isPublic":  func(h *Holiday) string { return strconv.FormatBool(h.Public) },
	"createdAt": func(h *Holiday) string { return h.Created.UTC().Format("2006-01-02T15:04:05.000000Z") },
	"updatedAt": func(h *Holiday) string { return h.Updated.UTC().Format("2006-01-02T15:04:05.000000Z") },
}

var condition = regexp.MustCompile(`^\s*(\w+)\s+(eq|ne|gt|ge|lt|le)\s+('(?:[^']|'')*'|[^\s']+)\s*(?:$|and\s+)`)

// readFilter reads conditions such as: startDate ge 2026-01-01 and isPublic eq true.
func readFilter(text string) (func(*Holiday) bool, bool) {
	all := []func(*Holiday) bool{}
	for strings.TrimSpace(text) != "" {
		m := condition.FindStringSubmatch(text)
		if m == nil || sortable[m[1]] == nil {
			return nil, false
		}
		text = text[len(m[0]):]
		if text == "" && strings.HasSuffix(strings.TrimRight(m[0], " "), " and") {
			return nil, false
		}
		value := m[3]
		if quoted, ok := strings.CutPrefix(value, "'"); ok {
			value = strings.ReplaceAll(strings.TrimSuffix(quoted, "'"), "''", "'")
		}
		switch m[1] {
		case "id":
			id, err := strconv.ParseInt(value, 10, 64)
			if err != nil || id < 0 {
				return nil, false
			}
			value = fmt.Sprintf("%020d", id)
		case "name":
			value = strings.ToLower(value)
		case "endDate":
			if m[3] == "null" {
				value = ""
			}
		}
		read, op := sortable[m[1]], m[2]
		all = append(all, func(h *Holiday) bool {
			c := cmp.Compare(read(h), value)
			return map[string]bool{"eq": c == 0, "ne": c != 0, "gt": c > 0, "ge": c >= 0, "lt": c < 0, "le": c <= 0}[op]
		})
	}
	return func(h *Holiday) bool {
		return !slices.ContainsFunc(all, func(f func(*Holiday) bool) bool { return !f(h) })
	}, true
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page, size := q.Int("page", 1, 1, 1_000_000), q.Int("pageSize", 20, 1, 100)
	fits, ok := readFilter(q.Text("filter"))
	if !ok {
		q.Wrong("filter", "It must be conditions such as: startDate ge 2026-01-01 and isPublic eq true.")
	}
	order := q.Text("orderBy")
	if order == "" {
		order = "startDate asc"
	}
	type by struct {
		read func(*Holiday) string
		down bool
	}
	var sort []by
	for part := range strings.SplitSeq(order, ",") {
		words := strings.Fields(part)
		if len(words) == 0 || len(words) > 2 || sortable[words[0]] == nil || len(words) == 2 && words[1] != "asc" && words[1] != "desc" {
			q.Wrong("orderBy", "It must be names such as: startDate desc, name.")
			continue
		}
		sort = append(sort, by{sortable[words[0]], len(words) == 2 && words[1] == "desc"})
	}
	known := []string{"id", "name", "startDate", "endDate", "isPublic", "countryCodes", "audience", "holidayPay", "globalHolidayUuid", "createdAt", "updatedAt", "deletedAt"}
	var chosen []string
	if text := q.Text("select"); text != "" {
		for name := range strings.SplitSeq(text, ",") {
			chosen = append(chosen, strings.TrimSpace(name))
			if !slices.Contains(known, strings.TrimSpace(name)) {
				q.Wrong("select", "There is nothing called "+name+".")
			}
		}
	}
	if err := q.Err(); err != nil {
		var problem *httpapi.Error
		if errors.As(err, &problem) {
			problem.Status = http.StatusUnprocessableEntity
		}
		return err
	}
	all, err := load(r.Context(), s.DB, "0001-01-01", "9999-12-31")
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(h Holiday) bool { return !fits(&h) })
	slices.SortStableFunc(all, func(a, b Holiday) int {
		for _, by := range sort {
			c := cmp.Compare(by.read(&a), by.read(&b))
			if by.down {
				c = -c
			}
			if c != 0 {
				return c
			}
		}
		return cmp.Compare(a.ID, b.ID)
	})
	pages := (len(all) + size - 1) / size
	first := min((page-1)*size, len(all))
	data := []any{}
	for _, h := range all[first:min(first+size, len(all))] {
		if chosen == nil {
			data = append(data, h)
			continue
		}
		text, err := json.Marshal(h)
		if err != nil {
			return err
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(text, &values); err != nil {
			return err
		}
		some := map[string]json.RawMessage{}
		for _, name := range chosen {
			some[name] = values[name]
		}
		data = append(data, some)
	}
	link := func(to int) any {
		if to < 1 || to > pages {
			return nil
		}
		values := r.URL.Query()
		values.Set("page", strconv.Itoa(to))
		return map[string]string{"href": r.URL.EscapedPath() + "?" + values.Encode()}
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"data": data, "meta": map[string]int{"page": page, "pageSize": size, "totalPages": pages, "totalItems": len(all)},
		"_links": map[string]any{"prev": link(page - 1), "next": link(page + 1)}})
	return nil
}

// show is for everyone who works here: the holidays of a year, and whether they have them.
func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	manages := v.May(access.ManageHolidays)
	if !manages && !v.WorksHere() {
		return httpapi.Fail(http.StatusForbidden, "The holidays are for people who work here.")
	}
	today, err := strconv.Atoi(v.Today[:4])
	if err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	year := q.Int("year", today, 1900, 2200)
	if err := q.Err(); err != nil {
		return err
	}
	all, err := load(r.Context(), s.DB, fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year))
	if err != nil {
		return err
	}
	var p *person
	if v.Employee != 0 {
		if p, err = loadPerson(r.Context(), s.DB, v.Employee); err != nil {
			return err
		}
	}
	lists, err := optionLists(r.Context(), s.DB)
	if err != nil {
		return err
	}
	type holiday struct {
		ID      string  `json:"id"`
		Name    string  `json:"name"`
		Start   string  `json:"startDate"`
		End     *string `json:"endDate"`
		Public  bool    `json:"isPublic"`
		Applies *bool   `json:"applies"`
	}
	type option struct {
		ID   int64  `json:"id"`
		List string `json:"list"`
		Name string `json:"name"`
	}
	week, err := CompanyWeek(r.Context(), s.DB)
	if err != nil {
		return err
	}
	answer := struct {
		Year     int       `json:"year"`
		Manage   bool      `json:"canManage"`
		Week     string    `json:"workWeek"`
		Holidays []holiday `json:"holidays"`
		Options  []option  `json:"options"`
	}{year, manages, week.String(), []holiday{}, []option{}}
	for _, h := range all {
		one := holiday{ID: strconv.FormatInt(h.ID, 10), Name: h.Name, Start: h.Start, End: h.End, Public: h.Public}
		if p != nil {
			// What is planned for the person's job isn't told here.
			applies := h.appliesTo(p, min(h.Start, v.Today), lists)
			one.Applies = &applies
		}
		if manages || h.Public || one.Applies != nil && *one.Applies {
			answer.Holidays = append(answer.Holidays, one)
		}
	}
	if manages {
		rows, err := s.DB.Query(r.Context(), `SELECT id, list, name FROM list_options
			WHERE list = ANY ('{jobTitle,department,division,location,employmentHistoryStatus}') ORDER BY list, lower(name)`)
		if err != nil {
			return err
		}
		if answer.Options, err = pgx.AppendRows(answer.Options, rows, pgx.RowToStructByPos[option]); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// setWeek changes the hours of everyone who has none of their own.
func (s *Service) setWeek(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct{ Hours string }](w, r)
	if err != nil {
		return err
	}
	week, ok := fields.ParseWeek(body.Hours)
	if !ok {
		return httpapi.Invalid(map[string]string{"hours": "It must be hours from Monday to Sunday, such as 8,8,8,8,8,0,0."})
	}
	if _, err := s.DB.Exec(r.Context(), "UPDATE company_settings SET work_week = $1", week.String()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
