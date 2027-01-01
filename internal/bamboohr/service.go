package bamboohr

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the page while it reads an account. Each request is at most three to BambooHR.
type Service struct {
	Client Client
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/layout", as(s.layout))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/people", as(s.people))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/table", as(s.table))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/person", as(s.person))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off/layout", as(s.timeOff))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off/person", as(s.timeOffOf))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off/requests", as(s.requests))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/holidays", as(s.holidays))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/files/list", as(s.listFiles))
}

type request struct {
	Site    string   `json:"site"`
	Key     string   `json:"key"`
	Fields  []string `json:"fields"`
	Tables  []string `json:"tables"`
	Cursor  string   `json:"cursor"`
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Person  string   `json:"person"`
	// Day, Year, Notes and Page are for time off and holidays.
	Day   string `json:"day"`
	Year  int    `json:"year"`
	Notes bool   `json:"notes"`
	Page  int    `json:"page"`
}

var (
	// A colon would end the name in the header, and the rest is what a header can have.
	keyPattern    = regexp.MustCompile(`^[!-9;-~]{1,200}$`)
	namePattern   = regexp.MustCompile(`^-?[A-Za-z0-9_.]{1,100}$`)
	tablePattern  = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}$`)
	personPattern = regexp.MustCompile(`^[0-9]{1,18}$`)
)

// IsKey says whether a text can be an API key.
func IsKey(text string) bool { return keyPattern.MatchString(text) }

// mostFields is what BambooHR takes in one request.
const mostFields = 400

// read checks the request. Whoever may add employees may read an account that they have a key for.
func read(w http.ResponseWriter, r *http.Request, v *access.Viewer) (*request, error) {
	if !v.May(access.AddEmployees) {
		return nil, httpapi.Fail(http.StatusForbidden, "You don't have permission to import people.")
	}
	in, err := httpapi.ReadKnown[request](w, r)
	if err != nil {
		return nil, err
	}
	wrong := map[string]string{}
	site, ok := Site(in.Site)
	if !ok {
		wrong["site"] = "It must be the name in the address, such as acme in acme.bamboohr.com."
	}
	in.Site = site
	if in.Key = strings.TrimSpace(in.Key); !IsKey(in.Key) {
		wrong["key"] = "It isn't an API key."
	}
	for name, all := range map[string][]string{"fields": in.Fields, "columns": in.Columns} {
		if len(all) > mostFields {
			wrong[name] = "There are too many."
		}
		for _, one := range all {
			if !namePattern.MatchString(one) {
				wrong[name] = "One isn't a name of BambooHR's."
			} else if NeverField(one) {
				wrong[name] = "SereneHR doesn't take " + one + "."
			}
		}
	}
	if len(in.Cursor) > 4000 {
		wrong["cursor"] = "It is too long."
	}
	if len(wrong) > 0 {
		return nil, httpapi.Invalid(wrong)
	}
	return &in, nil
}

func (s *Service) layout(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	fields, tables, err := s.Client.layout(r.Context(), in.Site, in.Key)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"site": in.Site, "fields": fields, "tables": tables})
	return nil
}

func (s *Service) people(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	all, next, total, err := s.Client.people(r.Context(), in.Site, in.Key, in.Fields, in.Tables, in.Cursor)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": all, "next": next, "total": total})
	return nil
}

func (s *Service) table(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if !tablePattern.MatchString(in.Table) || NeverTable(in.Table) {
		return httpapi.Invalid(map[string]string{"table": "SereneHR doesn't take this table."})
	}
	rows, more, hidden, err := s.Client.rows(r.Context(), in.Site, in.Key, in.Table, in.Columns)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"rows": rows, "more": more, "hidden": hidden})
	return nil
}

func (s *Service) person(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if !personPattern.MatchString(in.Person) {
		return httpapi.Invalid(map[string]string{"person": "It must be BambooHR's id."})
	}
	values, hidden, err := s.Client.person(r.Context(), in.Site, in.Key, in.Person, in.Fields)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"values": values, "hidden": hidden})
	return nil
}

// Time off and holidays are only read by those who may import them.
var (
	errTimeOff  = httpapi.Fail(http.StatusForbidden, "You don't have permission to change the time off of everyone.")
	errHolidays = httpapi.Fail(http.StatusForbidden, "You don't have permission to change holidays.")
)

func changesTimeOff(v *access.Viewer) bool { return v.Field(0, fields.TimeOff) == access.Edit }

func (s *Service) timeOff(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !changesTimeOff(v) && !v.May(access.ManageHolidays) {
		return errTimeOff
	}
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if !changesTimeOff(v) {
		// Only holidays are left. Their key may not see more, so it is tried with them.
		if _, _, err := s.Client.holidays(r.Context(), in.Site, in.Key, 1); err != nil {
			return err
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"site": in.Site, "types": []AwayType{}, "policies": []AwayPolicy{}})
		return nil
	}
	types, policies, err := s.Client.timeOff(r.Context(), in.Site, in.Key)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"site": in.Site, "types": types, "policies": policies})
	return nil
}

func (s *Service) timeOffOf(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !changesTimeOff(v) {
		return errTimeOff
	}
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if !personPattern.MatchString(in.Person) {
		return httpapi.Invalid(map[string]string{"person": "It must be BambooHR's id."})
	}
	if !fields.ValidDate(in.Day) {
		return httpapi.Invalid(map[string]string{"day": "It must be a date such as 2026-12-31."})
	}
	balances, policies, hidden, err := s.Client.timeOffOf(r.Context(), in.Site, in.Key, in.Person, in.Day)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"balances": balances, "policies": policies, "hidden": hidden})
	return nil
}

func (s *Service) requests(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !changesTimeOff(v) {
		return errTimeOff
	}
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if in.Year < 1950 || in.Year > time.Now().Year()+5 {
		return httpapi.Invalid(map[string]string{"year": "It must be a year from 1950 to the next five."})
	}
	all, err := s.Client.requests(r.Context(), in.Site, in.Key, in.Year, in.Notes)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"requests": all})
	return nil
}

func (s *Service) holidays(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.May(access.ManageHolidays) {
		return errHolidays
	}
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if in.Page < 1 || in.Page > 1000 {
		return httpapi.Invalid(map[string]string{"page": "It must be a number from 1."})
	}
	all, pages, err := s.Client.holidays(r.Context(), in.Site, in.Key, in.Page)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"holidays": all, "pages": pages})
	return nil
}
