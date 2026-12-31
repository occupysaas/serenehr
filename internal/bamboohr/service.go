package bamboohr

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the page while it reads an account. Each request is one to BambooHR, except
// for the first, which takes three.
type Service struct {
	Client Client
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/layout", as(s.layout))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/people", as(s.people))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/table", as(s.table))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/person", as(s.person))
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
}

var (
	// A colon would end the name in the header, and the rest is what a header can have.
	keyPattern    = regexp.MustCompile(`^[!-9;-~]{1,200}$`)
	namePattern   = regexp.MustCompile(`^-?[A-Za-z0-9_.]{1,100}$`)
	tablePattern  = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}$`)
	personPattern = regexp.MustCompile(`^[0-9]{1,18}$`)
)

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
	if in.Key = strings.TrimSpace(in.Key); !keyPattern.MatchString(in.Key) {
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
