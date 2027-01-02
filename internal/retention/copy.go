package retention

import (
	"archive/zip"
	"compress/flate"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/files"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
)

//go:embed copy.html
var copyPage string

var copyTemplate = template.Must(template.New("copy").Parse(copyPage))

// pair is a value with the name that the company gave its field.
type pair struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// shown is a cell of the copy: in the page, and in the JSON.
type shown struct {
	Text  string
	Pairs []pair
	value any
}

type section struct {
	Title   string
	Columns []string
	Rows    [][]shown

	kind, name string
	names      []string
}

// attached is a file of the copy.
type attached struct {
	path, sql string // sql reads a piece of it: from $2, and $3 long
	id        int64
}

// copied is everything in a copy, except the contents of files.
type copied struct {
	Language, Direction string
	Name, Made          string
	Title, MadeOn       string
	Sections            []section
	files               []attached
}

// copier reads somebody's records as they are at one moment.
type copier struct {
	tx       pgx.Tx
	language string
	zone     string
	catalog  *fields.Catalog
	lookup   *fields.ValueLookup
}

var notInKeys = regexp.MustCompile(`\W`)

func (c *copier) say(key string) string { return mail.Translate(c.language, key) }

// listed translates a value from one of our own lists.
func (c *copier) listed(value string) string {
	if text := c.say("choice." + notInKeys.ReplaceAllString(value, "")); text != "" {
		return text
	}
	return value
}

func (c *copier) label(f *fields.Field) string {
	if !f.Custom {
		if text := c.say("field." + f.Name); text != "" {
			return text
		}
	}
	return f.Label
}

// pairs reads the JSON of a cell that is made of fields.
func (c *copier) pairs(show, text string) ([]pair, error) {
	stored := func(f *fields.Field, name, value string) pair {
		p := pair{Name: name, Label: name, Value: value}
		if f != nil {
			p.Label = c.label(f)
			if f.Custom && show != earlier {
				if text := c.lookup.FormatStored(f, value); text != nil {
					p.Value = *text
				}
			} else if f.Type == fields.List {
				p.Value = c.listed(value)
			}
		}
		return p
	}
	if show == custom {
		var in struct {
			Field int    `json:"field"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal([]byte(text), &in); err != nil {
			return nil, err
		}
		f := c.catalog.FindID(in.Field)
		if f == nil {
			for _, one := range c.catalog.AllIncludingArchived() {
				if one.ID == in.Field {
					f = one
				}
			}
		}
		name := strconv.Itoa(in.Field)
		if f != nil {
			name = f.Name
		}
		return []pair{stored(f, name, in.Value)}, nil
	}
	values := map[string]*string{}
	find := c.catalog.FindAny
	if show == asked {
		if err := json.Unmarshal([]byte(text), &values); err != nil {
			return nil, err
		}
	} else {
		var in struct {
			Table  any                `json:"table"`
			Values map[string]*string `json:"values"`
		}
		if err := json.Unmarshal([]byte(text), &in); err != nil {
			return nil, err
		}
		values = in.Values
		at := slices.IndexFunc(c.catalog.AllTables(), func(t *fields.Table) bool { return t.Name == in.Table || float64(t.ID) == in.Table })
		find = func(name string) *fields.Field {
			if name == "date" {
				return &fields.Field{Name: "date"}
			}
			if at < 0 {
				return nil
			}
			t := c.catalog.AllTables()[at]
			columns := t.Columns
			if t.Custom {
				columns = t.AllColumns
			}
			for _, column := range columns {
				if column.Name == name {
					return column.Field
				}
			}
			return nil
		}
	}
	all := []pair{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		value := values[name]
		if value == nil {
			if show == asked {
				// They asked to empty it.
				p := stored(find(name), name, "")
				p.Value = ""
				all = append(all, p)
			}
			continue
		}
		if *value != "" {
			all = append(all, stored(find(name), name, *value))
		}
	}
	return all, nil
}

func (c *copier) show(cell *cell, text *string) (shown, error) {
	if text == nil || *text == "" {
		return shown{}, nil
	}
	one := shown{Text: *text, value: *text}
	switch cell.show {
	case yes:
		one.value = *text == "true"
		one.Text = c.say("filesImport.no")
		if one.value == true {
			one.Text = c.say("filesImport.yes")
		}
	case choice:
		one.Text = c.listed(*text)
	case worded:
		key := cell.words + *text
		if cell.keys != nil {
			key = cell.keys[*text]
		}
		if text := c.say(key); text != "" {
			one.Text = text
		}
	case earlier, asked, custom, row:
		pairs, err := c.pairs(cell.show, *text)
		return shown{Pairs: pairs, value: pairs}, err
	}
	return one, nil
}

// query reads a sheet: each cell as text.
func (s *sheet) query() string {
	var all []string
	for _, c := range s.cells {
		sql := c.sql
		if sql == "" {
			column, _, _ := strings.Cut(c.from, " ")
			sql = "t." + column
		}
		switch c.show {
		case day:
			sql = "to_char(" + sql + ", 'YYYY-MM-DD')"
		case moment:
			sql = "to_char(" + sql + " AT TIME ZONE $2, 'YYYY-MM-DD HH24:MI')"
		default:
			sql = "(" + sql + ")::text"
		}
		all = append(all, sql)
	}
	source, where, order := s.source, s.where, s.order
	if source == "" {
		source = s.table + " t"
	}
	if where == "" {
		where = own + " = $1"
	}
	if order == "" {
		order = "1"
	}
	return "SELECT " + strings.Join(all, ", ") + " FROM " + source + " WHERE $2::text <> '' AND " + where + " ORDER BY " + order
}

func (c *copier) read(ctx context.Context, s *sheet, employee int64) (*section, error) {
	rows, err := c.tx.Query(ctx, s.query(), employee, c.zone)
	if err != nil {
		return nil, fmt.Errorf("%s of %s: %w", s.name, s.kind, err)
	}
	// Names are looked up after all are read: one connection does one thing at a time.
	read, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]*string, error) {
		values := make([]*string, len(s.cells))
		into := make([]any, len(values))
		for i := range values {
			into[i] = &values[i]
		}
		return values, row.Scan(into...)
	})
	if err != nil {
		return nil, fmt.Errorf("%s of %s: %w", s.name, s.kind, err)
	}
	full := section{Title: c.say(s.title), kind: s.kind, name: s.name}
	for range read {
		full.Rows = append(full.Rows, nil)
	}
	// A column that is empty in every row isn't shown.
	for i := range s.cells {
		column, any := make([]shown, len(read)), false
		for n, values := range read {
			if column[n], err = c.show(&s.cells[i], values[i]); err != nil {
				return nil, fmt.Errorf("%s of %s: %w", s.name, s.kind, err)
			}
			any = any || column[n].value != nil
		}
		if !any {
			continue
		}
		full.Columns, full.names = append(full.Columns, c.say(s.cells[i].label)), append(full.names, s.cells[i].name)
		for n := range read {
			full.Rows[n] = append(full.Rows[n], column[n])
		}
	}
	return &full, nil
}

// attach lists the photo and the files that the person may see.
func (c *copier) attach(ctx context.Context, to *copied, employee int64) error {
	var photo bool
	if err := c.tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM photos WHERE employee_id = $1 AND size = 'original')", employee).Scan(&photo); err != nil {
		return err
	}
	text := func(s string) shown { return shown{Text: s, value: s} }
	path := c.say("copy.file")
	if photo {
		to.files = append(to.files, attached{"photo.jpg", "SELECT substring(data FROM $2 FOR $3) FROM photos WHERE employee_id = $1 AND size = 'original'", employee})
		to.Sections = append(to.Sections, section{Title: c.say("field.photoUrl"), Columns: []string{path}, Rows: [][]shown{{text("photo.jpg")}}, kind: Voluntary, name: "photo", names: []string{"path"}})
	}
	rows, err := c.tx.Query(ctx, `SELECT f.id, g.name, f.name, f.size_bytes::text, to_char(f.created_at AT TIME ZONE $2, 'YYYY-MM-DD HH24:MI')
		FROM employee_files f JOIN employee_file_categories g ON g.id = f.category_id WHERE f.employee_id = $1 AND f.share_with_employee ORDER BY g.position, g.id, f.id`, employee, c.zone)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	list := section{Title: c.say("copy.files"), Columns: []string{c.say("account.name"), c.say("log.field.category"), c.say("copy.size"), c.say("copy.recordedAt"), path}, kind: File, name: "files", names: []string{"name", "category", "bytes", "recordedAt", "path"}}
	var id int64
	var category, name, size, at string
	if _, err := pgx.ForEachRow(rows, []any{&id, &category, &name, &size, &at}, func() error {
		file := attached{inZip(used, category, name), "SELECT substring(data FROM $2 FOR $3) FROM employee_file_blobs WHERE file_id = $1", id}
		to.files = append(to.files, file)
		list.Rows = append(list.Rows, []shown{text(name), text(category), text(size), text(at), text(file.path)})
		return nil
	}); err != nil {
		return err
	}
	if len(list.Rows) > 0 {
		to.Sections = append(to.Sections, list)
	}
	return nil
}

var (
	// Windows has no files with these.
	notInNames = regexp.MustCompile(`[<>:"|?*]`)
	// mostBytes is how long a name can be. Many systems allow 255 bytes.
	mostBytes = 180
)

// inZip is the path of a file in the copy: one that stays in its folder on every system, and
// that no other file has.
func inZip(used map[string]bool, category, name string) string {
	plain := func(name string) string {
		name = strings.TrimRight(notInNames.ReplaceAllString(files.CleanFileName(name), "_"), ". ")
		if name == "" {
			return "file"
		}
		return name
	}
	name = plain(name)
	end := path.Ext(name)
	if len(end) > 20 {
		end = ""
	}
	start := strings.TrimSuffix(name, end)
	for len(start)+len(end) > mostBytes {
		_, size := utf8.DecodeLastRuneInString(start)
		start = start[:len(start)-size]
	}
	full := "files/" + plain(category) + "/"
	for n := 1; ; n++ {
		one := full + start + end
		if n > 1 {
			one = full + start + " (" + strconv.Itoa(n) + ")" + end
		}
		// Windows and macOS don't tell capital letters apart.
		if key := strings.ToLower(one); !used[key] {
			used[key] = true
			return one
		}
	}
}

// json is the copy for programs. Its names never change with the language.
func (c *copied) json() ([]byte, error) {
	all := map[string]map[string][]map[string]any{}
	for _, s := range c.Sections {
		if all[s.kind] == nil {
			all[s.kind] = map[string][]map[string]any{}
		}
		rows := []map[string]any{}
		for _, values := range s.Rows {
			one := map[string]any{}
			for i, v := range values {
				if v.value != nil {
					one[s.names[i]] = v.value
				}
			}
			rows = append(rows, one)
		}
		all[s.kind][s.name] = rows
	}
	return json.MarshalIndent(map[string]any{"person": c.Name, "made": c.Made, "records": all}, "", "  ")
}

// gather reads everything for a copy except the contents of files.
func (s *Service) gather(ctx context.Context, v *access.Viewer, employee int64, language string) (*copied, error) {
	all := &copied{Language: language, Direction: mail.Direction(language), Made: v.Today}
	return all, s.atOnce(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT "+fields.Find("displayName").Select()+" FROM employees e WHERE e.id = $1", employee).Scan(&all.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNobody
		}
		if err != nil {
			return err
		}
		c := &copier{tx: tx, language: language, zone: s.Company.ZoneName(), catalog: v.Catalog}
		all.Title, all.MadeOn = c.say("copy.title"), c.say("copy.madeOn")
		if c.lookup, err = fields.LoadValueLookup(ctx, tx, true, true); err != nil {
			return err
		}
		for i := range sheets {
			one, err := c.read(ctx, &sheets[i], employee)
			if err != nil {
				return err
			}
			if len(one.Columns) > 0 {
				all.Sections = append(all.Sections, *one)
			}
		}
		return c.attach(ctx, all, employee)
	})
}

// copy sends everything about a person that they have a right to, as a zip.
func (s *Service) copy(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errNobody
	}
	language := r.URL.Query().Get("language")
	if !mail.Known(language) {
		return httpapi.Invalid(map[string]string{"language": "It must be a language of the interface, such as en."})
	}
	release, err := s.Transfer(w, r, v)
	if err != nil {
		return err
	}
	defer release()
	all, err := s.gather(r.Context(), v, employee, language)
	if err != nil {
		return err
	}
	data, err := all.json()
	if err != nil {
		return err
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		return note(r.Context(), tx, "export", "records", "", []int64{employee}, nil)
	}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="records-`+text(employee)+`.zip"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if err := s.pack(r.Context(), w, all, data); err != nil {
		if r.Context().Err() == nil {
			slog.Error("a copy of records ended early", "employee", employee, "error", err)
		}
		// Ending the connection here is what tells the browser that the file isn't whole.
		panic(http.ErrAbortHandler)
	}
	return nil
}

// piece is how much of a file is in memory at a time.
const piece = 1 << 20

func (s *Service) pack(ctx context.Context, w io.Writer, all *copied, data []byte) error {
	to := zip.NewWriter(w)
	to.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	now := s.Company.Time()
	add := func(name string, method uint16) (io.Writer, error) {
		return to.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now.Truncate(time.Second)})
	}
	page, err := add("records.html", zip.Deflate)
	if err != nil {
		return err
	}
	if err := copyTemplate.Execute(page, all); err != nil {
		return err
	}
	programs, err := add("records.json", zip.Deflate)
	if err != nil {
		return err
	}
	if _, err := programs.Write(data); err != nil {
		return err
	}
	for _, f := range all.files {
		// Most files are compressed already.
		file, err := add(f.path, zip.Store)
		if err != nil {
			return err
		}
		// No database connection is kept while a piece is on its way.
		for from := 1; ; from += piece {
			var data []byte
			if err := s.DB.QueryRow(ctx, f.sql, f.id, from, piece).Scan(&data); err != nil {
				return err
			}
			if _, err := file.Write(data); err != nil {
				return err
			}
			if len(data) < piece {
				break
			}
		}
	}
	return to.Close()
}

// leftOut says what a copy doesn't have, for the administrator who sends it. Nothing in the copy
// says so: that somebody is on hold isn't for them.
func (s *Service) leftOut(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	employee, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errNobody
	}
	type left struct {
		Reason string `json:"reason"`
		Count  *int   `json:"count"`
	}
	counted := []string{"managerNotes", "closedReviews", "privateFiles", "goalShares", "holds"}
	counts := make([]int, len(counted))
	err := s.DB.QueryRow(r.Context(), `SELECT
		(SELECT count(*) FROM review_papers t WHERE t.employee_id = e.id AND t.kind = 'note'),
		(SELECT count(*) FROM review_papers t WHERE t.employee_id = e.id AND t.kind <> 'note' AND NOT `+openPaper+`),
		(SELECT count(*) FROM employee_files t WHERE t.employee_id = e.id AND NOT t.share_with_employee),
		(SELECT count(*) FROM goal_shares t WHERE t.employee_id = e.id),
		(SELECT count(*) FROM kept_versions t WHERE t.employee_id = e.id) + on_hold(e.id)::int
		FROM employees e WHERE e.id = $1`, employee).Scan(&counts[0], &counts[1], &counts[2], &counts[3], &counts[4])
	if errors.Is(err, pgx.ErrNoRows) {
		return errNobody
	}
	if err != nil {
		return err
	}
	all := []left{}
	for i, reason := range counted {
		if counts[i] > 0 {
			all = append(all, left{reason, &counts[i]})
		}
	}
	for _, always := range []string{"enteredBy", "log", "signIn"} {
		all = append(all, left{Reason: always})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"leftOut": all})
	return nil
}
