// Package directory shows everyone who works here to everyone who works here: who they are,
// how to reach them, who reports to whom, and photos.
package directory

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations of the directory.
type Service struct{ DB *pgxpool.Pool }

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/employees/directory", as(s.compatible))
	mux.HandleFunc("GET /api/v1/employees/{employeeId}/photo/{size}", as(s.photo))
	mux.HandleFunc("POST /api/v1/employees/{employeeId}/photo", as(s.upload))
	mux.HandleFunc("DELETE "+auth.Path+"/employees/{employeeId}/photo", as(s.removePhoto))
	mux.HandleFunc("GET "+auth.Path+"/directory", as(s.show))
	mux.HandleFunc("PUT "+auth.Path+"/directory/fields", as(s.setFields))
}

// choices are the fields that a directory can have. Pay and private details can't be shown
// to everyone by mistake here. The name is always there.
var choices = []string{"photoUrl", "pronouns", "jobTitle", "department", "division", "location", "supervisor",
	"workEmail", "workPhone", "workPhoneExtension", "mobilePhone", "linkedinUrl", "hireDate"}

// People is the directory, as far as it was asked for.
type People struct {
	Fields []string
	People []employees.Record
}

func (p *People) has(field string) bool { return slices.Contains(p.Fields, field) }

// read finds the people of the directory. It has its own rule beside the roles: everyone
// who works here sees the chosen fields of everyone who works here, as they are today.
// Without started, only those who have begun are in it.
func (s *Service) read(r *http.Request, v *access.Viewer, ids []int64, started bool) (*People, error) {
	if !v.WorksHere() {
		return nil, httpapi.Fail(http.StatusForbidden, "The directory is for people who work here.")
	}
	rows, err := s.DB.Query(r.Context(), "SELECT field FROM directory_fields")
	if err != nil {
		return nil, err
	}
	chosen, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	p := &People{Fields: []string{}}
	for _, name := range choices {
		if slices.Contains(chosen, name) {
			p.Fields = append(p.Fields, name)
		}
	}
	wanted := []*fields.Field{}
	for _, name := range append([]string{"displayName", "firstName", "lastName", "preferredName", "supervisorEid", "status", "hireDate"}, p.Fields...) {
		if f := fields.Find(name); !slices.Contains(wanted, f) {
			wanted = append(wanted, f)
		}
	}
	p.People, err = employees.LoadAll(r.Context(), s.DB, v.Today, wanted, ids)
	p.People = slices.DeleteFunc(p.People, func(e employees.Record) bool {
		hired := e.Values["hireDate"]
		return *e.Values["status"] != "Active" || started && hired != nil && *hired > v.Today
	})
	// What isn't chosen goes no further.
	for _, e := range p.People {
		for _, name := range []string{"status", "hireDate", "supervisorEid"} {
			if !p.has(name) && (name != "supervisorEid" || !p.has("supervisor")) {
				delete(e.Values, name)
			}
		}
	}
	return p, err
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	list, err := s.read(r, v, nil, true)
	if err != nil {
		return err
	}
	type person struct {
		ID      string             `json:"id"`
		Name    string             `json:"name"`
		Manager *string            `json:"managerId"`
		Profile bool               `json:"profile"`
		Values  map[string]*string `json:"values"`
	}
	answer := struct {
		Fields  []string `json:"fields"`
		Choices []string `json:"choices"`
		People  []person `json:"people"`
	}{Fields: list.Fields, Choices: []string{}, People: []person{}}
	if v.User.Administrator {
		answer.Choices = choices
	}
	for _, e := range list.People {
		one := person{ID: strconv.FormatInt(e.ID, 10), Name: *e.Values["displayName"], Manager: e.Values["supervisorEid"], Profile: v.Sees(e.ID), Values: map[string]*string{}}
		for _, name := range list.Fields {
			one.Values[name] = e.Values[name]
		}
		answer.People = append(answer.People, one)
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// compatible is BambooHR's own form of the directory.
func (s *Service) compatible(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	current := q.OneOf("onlyCurrent", "true", "false")
	if err := q.Err(); err != nil {
		return err
	}
	list, err := s.read(r, v, nil, current != "false")
	if err != nil {
		return err
	}
	if len(list.People) == 0 {
		return httpapi.Fail(http.StatusNotFound, "The directory is empty.")
	}
	type field struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Name string `json:"name"`
	}
	shown := []field{}
	names := append([]string{"displayName", "firstName", "lastName", "preferredName"}, list.Fields...)
	for _, name := range names {
		f := fields.Find(name)
		kind := f.Type
		if kind == fields.Person {
			kind = "employee"
		}
		shown = append(shown, field{name, kind, f.Label})
	}
	shown = append(shown, field{"canUploadPhoto", "bool", "Can Upload Photo"})
	all := []map[string]any{}
	for _, e := range list.People {
		one := map[string]any{"id": strconv.FormatInt(e.ID, 10), "canUploadPhoto": 0}
		if v.Field(e.ID, photo) == access.Edit {
			one["canUploadPhoto"] = 1
		}
		for _, name := range names {
			one[name] = e.Values[name]
		}
		all = append(all, one)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"fields": shown, "employees": all})
	return nil
}

func (s *Service) setFields(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
	}
	body, err := httpapi.ReadKnown[struct{ Fields []string }](w, r)
	if err != nil {
		return err
	}
	for _, name := range body.Fields {
		if !slices.Contains(choices, name) {
			return httpapi.Invalid(map[string]string{"fields": "The directory can't have " + name + "."})
		}
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "DELETE FROM directory_fields WHERE field <> ALL ($1::text[])", append([]string{}, body.Fields...)); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), "INSERT INTO directory_fields SELECT DISTINCT unnest($1::text[]) ON CONFLICT DO NOTHING", append([]string{}, body.Fields...))
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
