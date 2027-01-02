package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/files"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/timeoff"
	"github.com/occupysaas/serenehr/web/src/locales"
)

const (
	mostBytes   = 10 << 20
	mostChoices = 2 << 20
)

// Service answers the steps of an import.
type Service struct {
	DB *pgxpool.Pool
	// Employees adds and changes people.
	Employees *employees.Service
	// TimeOff and Calendar write what comes with time off and holidays.
	TimeOff  *timeoff.Service
	Calendar *calendar.Service
	// Files stores those that BambooHR has.
	Files    *files.Service
	BambooHR *bamboohr.Client
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("POST "+auth.Path+"/imports/columns", as(s.columns))
	mux.HandleFunc("POST "+auth.Path+"/imports/preview", as(s.preview))
	mux.HandleFunc("POST "+auth.Path+"/imports", as(s.create))
	mux.HandleFunc("GET "+auth.Path+"/imports", as(s.list))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/report", as(s.report))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/preview", as(s.previewAccount))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr", as(s.createFromAccount))
	mux.HandleFunc("GET "+auth.Path+"/imports/bamboohr/parts", as(s.parts))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off/report", as(s.reportAway))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off/preview", as(s.previewAway))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/time-off", as(s.createAway))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/files/overview", as(s.overviewFiles))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/files/categories", as(s.matchFiles))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/files/copy", as(s.copyFile))
	mux.HandleFunc("POST "+auth.Path+"/imports/bamboohr/files/done", as(s.doneFiles))
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

// shownName is a name with the preferred one first, as everywhere else.
func shownName(p *someone) string {
	if p.nickname != "" {
		return p.nickname + " " + p.last
	}
	return p.name()
}

// hiddenWords are what our reports write for what the reader may not see, in each language.
var hiddenWords = sync.OnceValue(func() []string {
	var all []string
	for _, l := range locales.Languages() {
		all = append(all, mail.Translate(l.Code, "reports.hidden"))
	}
	return all
})

func hidden(text string) bool { return slices.Contains(hiddenWords(), text) }

func may(v *access.Viewer) error {
	if !v.May(access.AddEmployees) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to import people.")
	}
	return nil
}

var errTooLarge = httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. It can have at most 10 MB.")

// part is a part of a form that is sent.
type part struct {
	name string
	most int64
	// tooLarge is the error if it has more than most.
	tooLarge *httpapi.Error
}

// readParts reads a form with these parts. One that is missing is nil.
func readParts(w http.ResponseWriter, r *http.Request, parts ...part) (map[string][]byte, error) {
	broken := func(err error) error {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			return parts[0].tooLarge
		case errors.Is(err, os.ErrDeadlineExceeded):
			return httpapi.Fail(http.StatusRequestTimeout, "The file arrived too slowly.")
		case r.Context().Err() != nil:
			return r.Context().Err()
		}
		return httpapi.Fail(http.StatusBadRequest, "The file didn't arrive in full.")
	}
	most := int64(64 << 10)
	for _, p := range parts {
		most += p.most
	}
	r.Body = http.MaxBytesReader(w, r.Body, most)
	form, err := httpapi.IsForm(r)
	if err != nil {
		return nil, broken(err)
	}
	if !form {
		return nil, httpapi.Fail(http.StatusBadRequest, "The request must be a form with a file.")
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, broken(err)
	}
	found := map[string][]byte{}
	for {
		one, err := reader.NextPart()
		if err == io.EOF {
			return found, nil
		}
		if err != nil {
			return nil, broken(err)
		}
		at := slices.IndexFunc(parts, func(p part) bool { return p.name == one.FormName() })
		if at < 0 {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(one, parts[at].most+1))
		if err != nil {
			return nil, broken(err)
		}
		if int64(len(data)) > parts[at].most {
			return nil, parts[at].tooLarge
		}
		found[parts[at].name] = data
	}
}

var choicesPart = part{"choices", mostChoices, httpapi.Fail(http.StatusRequestEntityTooLarge, "There are too many choices.")}

// readChoices reads the part with the choices.
func readChoices[T any](data []byte) (*T, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var c T
	if err := decoder.Decode(&c); err != nil {
		return nil, httpapi.Invalid(map[string]string{"choices": "It isn't valid JSON for this operation."})
	}
	return &c, nil
}

// upload reads the file and the choices, which can be missing.
func upload(w http.ResponseWriter, r *http.Request) (*Table, *Choices, error) {
	found, err := readParts(w, r, part{"file", mostBytes, errTooLarge}, choicesPart)
	if err != nil {
		return nil, nil, err
	}
	if found["file"] == nil {
		return nil, nil, httpapi.Invalid(map[string]string{"file": "It is missing."})
	}
	table, err := ReadTable(found["file"])
	if err != nil || found["choices"] == nil {
		return table, nil, err
	}
	c, err := readChoices[Choices](found["choices"])
	if err != nil {
		return nil, nil, err
	}
	return table, c, nil
}

// earlier is what columns were matched with before, by their names.
func (s *Service) earlier(r *http.Request) (map[string]string, error) {
	rows, err := s.DB.Query(r.Context(), "SELECT columns FROM (SELECT id, columns FROM imports ORDER BY id DESC LIMIT 100) i ORDER BY id")
	if err != nil {
		return nil, err
	}
	all := map[string]string{}
	var columns map[string]string
	_, err = pgx.ForEachRow(rows, []any{&columns}, func() error {
		for name, to := range columns {
			all[plain(name)] = to
		}
		columns = nil
		return nil
	})
	return all, err
}

func (s *Service) columns(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := may(v); err != nil {
		return err
	}
	table, _, err := upload(w, r)
	if err != nil {
		return err
	}
	earlier, err := s.earlier(r)
	if err != nil {
		return err
	}
	type column struct {
		Name   string   `json:"name"`
		Values []string `json:"values"`
	}
	answer := struct {
		Columns     []column   `json:"columns"`
		Suggestions []string   `json:"suggestions"`
		Fields      []OurField `json:"fields"`
		People      int        `json:"people"`
		CanAdd      bool       `json:"canAdd"`
	}{Columns: []column{}, People: len(table.Lines), CanAdd: v.May(access.ManageLists)}
	for i, name := range table.Header {
		one := column{Name: name, Values: []string{}}
		for _, line := range table.Lines {
			if text := line.Cells[i]; text != "" && !slices.Contains(one.Values, text) {
				if one.Values = append(one.Values, text); len(one.Values) == 3 {
					break
				}
			}
		}
		answer.Columns = append(answer.Columns, one)
	}
	// What may not be matched isn't suggested either.
	var mine []*fields.Field
	for _, f := range v.Catalog.All() {
		if to := target(f); to != "" && mayMatch(v, to) {
			mine = append(mine, f)
		}
	}
	answer.Suggestions = suggestAmong(mine, table.Header, earlier)

	if answer.Fields, err = s.describe(r.Context(), mine, target); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// OurField is a field that something can be matched with.
type OurField struct {
	Name string `json:"name"`
	// Label is only there for a custom field. The interface has the others.
	Label   string   `json:"label,omitempty"`
	Type    string   `json:"type"`
	Options []string `json:"options"`
	// Own says that the options are the company's, so that one can be added.
	Own bool `json:"own"`
}

// describe tells the page about fields under these names, with the choices that they have.
func (s *Service) describe(ctx context.Context, mine []*fields.Field, name func(*fields.Field) string) ([]OurField, error) {
	options := map[string][]string{}
	rows, err := s.DB.Query(ctx, "SELECT list, name FROM list_options WHERE NOT archived ORDER BY lower(name)")
	if err != nil {
		return nil, err
	}
	var list, option string
	if _, err := pgx.ForEachRow(rows, []any{&list, &option}, func() error {
		options[list] = append(options[list], option)
		return nil
	}); err != nil {
		return nil, err
	}
	all := []OurField{}
	seen := map[string]bool{}
	for _, f := range mine {
		to := name(f)
		if seen[to] {
			continue
		}
		seen[to] = true
		one := OurField{Name: to, Type: f.Type, Options: append([]string{}, f.Options...), Own: f.List}
		if f.Custom {
			one.Label = f.Label
		}
		if f.List {
			one.Options = append(one.Options, options[f.Name]...)
		}
		all = append(all, one)
	}
	return all, nil
}

func (s *Service) preview(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.do(w, r, v, false)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.do(w, r, v, true)
}

func (s *Service) do(w http.ResponseWriter, r *http.Request, v *access.Viewer, keep bool) error {
	if err := may(v); err != nil {
		return err
	}
	table, choices, err := upload(w, r)
	if err != nil {
		return err
	}
	if choices == nil {
		return httpapi.Invalid(map[string]string{"choices": "It is missing."})
	}
	return s.answer(w, r, &running{Service: s, v: v, t: table, c: *choices, keep: keep})
}

// answer does an import and says what it did.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, what *running) error {
	result, err := s.run(r.Context(), what)
	return respond(w, result, err)
}

// respond says what an import did, or why it did nothing.
func respond[T any](w http.ResponseWriter, result *T, err error) error {
	if errors.Is(err, errChanged) {
		type message struct {
			Message string `json:"message"`
		}
		httpapi.JSON(w, http.StatusConflict, struct {
			Error  message `json:"error"`
			Result *T      `json:"result"`
		}{message{"Something changed since the preview. Nothing was imported."}, result})
		return nil
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, result)
	return nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := may(v); err != nil {
		return err
	}
	type one struct {
		ID      string    `json:"id"`
		At      time.Time `json:"at"`
		By      *string   `json:"by"`
		Added   int       `json:"added"`
		Changed int       `json:"changed"`
		Same    int       `json:"same"`
		LeftOut int       `json:"leftOut"`
		// Source is file, bamboohr, timeOff or files.
		Source string `json:"source"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT i.id::text, i.at, coalesce(u.name, $1), i.added, i.changed, i.same, i.left_out, i.source
		FROM imports i LEFT JOIN users u ON u.id = i.user_id ORDER BY i.id DESC LIMIT 100`, fields.Redacted)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]one{}, rows, pgx.RowToStructByPos[one])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"imports": all})
	return nil
}
