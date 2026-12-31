// Package employees keeps the people of the company, and answers BambooHR's operations on
// them.
package employees

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/history"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on employees.
type Service struct {
	DB      *pgxpool.Pool
	History *history.Service
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/employees", as(s.list))
	mux.HandleFunc("POST /api/v1/employees", as(s.create))
	mux.HandleFunc("GET /api/v1/employees/{id}", as(s.get))
	mux.HandleFunc("POST /api/v1/employees/{id}", as(s.update))
	mux.HandleFunc("GET /api/v1/meta/fields", as(s.fields))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/profile", as(s.profile))
	mux.HandleFunc("PUT "+auth.Path+"/employees/{id}/account", as(s.setAccount))
}

// Record is an employee with the fields that were asked for. A field without a value is
// nil, and so is one that the viewer may not see.
type Record struct {
	ID     int64
	Values map[string]*string
	viewer *access.Viewer
	day    string
}

// Can says what the viewer may do with a field of this record.
func (r *Record) Can(f *fields.Field) access.Level {
	level := r.viewer.Field(r.ID, f)
	if r.day != r.viewer.Today && f.Name == "status" {
		// Only who sees the history learns what it was on another day.
		level = min(level, r.viewer.Field(r.ID, fields.Find("employmentHistoryStatus")))
	}
	return level
}

// Load reads fields of the employees that v may see anything of. ids limits them, nil is
// everyone. Values that v may not see never leave this function.
func Load(ctx context.Context, db *pgxpool.Pool, v *access.Viewer, wanted []*fields.Field, ids []int64) ([]Record, error) {
	return LoadOn(ctx, db, v, v.Today, wanted, ids)
}

// LoadOn is Load with the values that counted on a day. It must not be after today: what is
// planned isn't for everyone who sees the present.
func LoadOn(ctx context.Context, db *pgxpool.Pool, v *access.Viewer, day string, wanted []*fields.Field, ids []int64) ([]Record, error) {
	if day > v.Today {
		return nil, errors.New("employees can't be loaded for a day after today")
	}
	all, err := LoadAll(ctx, db, day, wanted, ids)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(record Record) bool { return !v.Sees(record.ID) })
	for i := range all {
		all[i].viewer, all[i].day = v, day
		for _, f := range wanted {
			if all[i].Can(f) < access.View {
				delete(all[i].Values, f.Name)
			}
		}
	}
	return all, nil
}

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LoadAll reads fields of employees without asking who may see them. Only code with a rule of
// its own may use it, such as the directory. Everything else uses Load.
func LoadAll(ctx context.Context, db querier, today string, wanted []*fields.Field, ids []int64) ([]Record, error) {
	columns := []string{"e.id"}
	for _, f := range wanted {
		columns = append(columns, f.Select())
	}
	rows, err := db.Query(ctx, "SELECT "+strings.Join(columns, ", ")+" FROM "+fields.From+" WHERE $2::bigint[] IS NULL OR e.id = ANY($2) ORDER BY e.id", today, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Record
	for rows.Next() {
		record := Record{Values: map[string]*string{}}
		values := make([]*string, len(wanted))
		into := []any{&record.ID}
		for i := range values {
			into = append(into, &values[i])
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		for i, f := range wanted {
			record.Values[f.Name] = values[i]
		}
		all = append(all, record)
	}
	return all, rows.Err()
}

// opened notes in the log which sensitive fields of records the viewer gets to see.
func (s *Service) opened(ctx context.Context, v *access.Viewer, records []Record, shown []*fields.Field) error {
	var o access.Opened
	for _, record := range records {
		for _, f := range shown {
			if record.Values[f.Name] != nil {
				o.Add(v, record.ID, f)
			}
		}
	}
	return o.Save(ctx, s.DB, v)
}

// one loads the employee that the path names.
func (s *Service) one(r *http.Request, v *access.Viewer, wanted []*fields.Field) (*Record, error) {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if ok {
		found, err := Load(r.Context(), s.DB, v, wanted, []int64{id})
		if err != nil {
			return nil, err
		}
		if len(found) == 1 {
			return &found[0], nil
		}
	}
	return nil, v.Hidden()
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	names := splitList(q.Text("fields"))
	if len(names) > 400 {
		q.Wrong("fields", "It can have at most 400 names.")
	}
	q.Bool("onlyCurrent")
	if err := q.Err(); err != nil {
		return err
	}
	// 0 is whoever asks.
	if r.PathValue("id") == "0" {
		if v.Employee == 0 {
			httpapi.JSON(w, http.StatusOK, map[string]string{"id": "0"})
			return nil
		}
		r.SetPathValue("id", strconv.FormatInt(v.Employee, 10))
	}
	wanted := map[string]*fields.Field{}
	for _, name := range names {
		// A name that doesn't exist is left out, like one that may not be seen.
		if f := fields.Find(name); f != nil {
			wanted[name] = f
		}
	}
	record, err := s.one(r, v, slices.Collect(maps.Values(wanted)))
	if err != nil {
		return err
	}
	if err := s.opened(r.Context(), v, []Record{*record}, slices.Collect(maps.Values(wanted))); err != nil {
		return err
	}
	answer := map[string]*string{}
	for name, f := range wanted {
		if record.Can(f) >= access.View {
			answer[name] = record.Values[f.Name]
		}
	}
	id := strconv.FormatInt(record.ID, 10)
	answer["id"] = &id
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) fields(w http.ResponseWriter, _ *http.Request, _ *access.Viewer) error {
	type field struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Type  string `json:"type"`
		Alias string `json:"alias"`
	}
	all := []field{}
	for _, f := range fields.All {
		all = append(all, field{f.ID, f.Label, f.Type, f.Name})
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

func splitList(text string) []string {
	var all []string
	for name := range strings.SplitSeq(text, ",") {
		if name = strings.TrimSpace(name); name != "" {
			all = append(all, name)
		}
	}
	return all
}

// change is what a request wants to write: columns with their values.
type change struct {
	columns []string
	values  []any
	// rows are the values for tables with dated rows.
	rows map[*fields.Table]map[string]any
	// statusDate is when a new employment status starts, or empty.
	statusDate string
	hireDate   *string
}

// ignored are names that BambooHR's API ignores here, because a photo has its own operation.
// The last two belong to the rows of the employment status.
var ignored = []string{"photo", "photoUrl", "photoUploaded", "canUploadPhoto", "employmentType", "terminationDate"}

// readChange checks a body against the fields. may says whether a field can be written.
func readChange(body map[string]any, may func(*fields.Field) bool) (change, error) {
	c := change{rows: map[*fields.Table]map[string]any{}}
	unknown, wrong := map[string]string{}, map[string]string{}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(body)) {
		if slices.Contains(ignored, name) {
			continue
		}
		if name == "employeeStatusDate" {
			c.statusDate, _ = body[name].(string)
			if !fields.ValidDate(c.statusDate) {
				wrong[name] = "It must be a date such as 2026-12-31."
			}
			continue
		}
		f := fields.Find(name)
		if f == nil || !f.Writable() {
			unknown[name] = "It can't be set here."
			continue
		}
		if seen[f.Name] {
			unknown[name] = "It was sent twice, under two names."
			continue
		}
		seen[f.Name] = true
		if !may(f) {
			return c, httpapi.Fail(http.StatusForbidden, "You don't have permission to change "+f.Name+".")
		}
		if f.Table != nil {
			if c.rows[f.Table] == nil {
				c.rows[f.Table] = map[string]any{}
			}
			c.rows[f.Table][name] = body[name]
			continue
		}
		value, ok := httpapi.Text(body[name])
		if !ok {
			wrong[name] = "It must be text."
			continue
		}
		clean, problem := f.Clean(value)
		if problem != "" {
			wrong[name] = problem
			continue
		}
		if f.Name == "hireDate" {
			c.hireDate = clean
		}
		c.columns = append(c.columns, f.Column)
		c.values = append(c.values, clean)
	}
	if len(unknown) > 0 {
		return c, httpapi.Invalid(unknown)
	}
	if len(wrong) > 0 {
		return c, conflict(wrong)
	}
	return c, nil
}

// conflict is how BambooHR's API answers a wrong value.
func conflict(problems map[string]string) error {
	return &httpapi.Error{Status: http.StatusConflict, Message: "Some fields need another value.", Fields: problems}
}

// addRows adds the rows that a change asks for. dates has their days, if not today.
func (s *Service) addRows(ctx context.Context, tx pgx.Tx, employee int64, c change, dates map[string]string, today string) error {
	for _, t := range fields.Tables {
		if c.rows[t] == nil {
			continue
		}
		date := today
		if dates[t.Name] != "" {
			date = dates[t.Name]
		}
		if t.Name == "employmentStatus" && c.statusDate != "" {
			date = c.statusDate
		}
		wrong, err := s.History.Append(ctx, tx, employee, t, date, c.rows[t])
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return conflict(wrong)
		}
	}
	return nil
}

// taken turns an error about a value that must be unique into an answer.
func taken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "employees_work_email_key":
			return conflict(map[string]string{"workEmail": "Another employee has this email address."})
		case "employees_employee_number_key":
			return conflict(map[string]string{"employeeNumber": "Another employee has this number."})
		}
	}
	return err
}

// Set writes columns of an employee. The caller has asked who may, and checked the values.
func Set(ctx context.Context, tx pgx.Tx, employee int64, columns []string, values []any) error {
	sets := []string{"changed_at = now()"}
	for i, column := range columns {
		sets = append(sets, column+" = $"+strconv.Itoa(i+2))
	}
	_, err := tx.Exec(ctx, "UPDATE employees SET "+strings.Join(sets, ", ")+" WHERE id = $1", append([]any{employee}, values...)...)
	return taken(err)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.May(access.AddEmployees) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to add an employee.")
	}
	body, err := httpapi.Read[map[string]any](w, r)
	if err != nil {
		return err
	}
	missing := map[string]string{}
	for _, name := range []string{"firstName", "lastName"} {
		if value, ok := body[name].(string); !ok || strings.TrimSpace(value) == "" {
			missing[name] = "It is missing."
		}
	}
	if len(missing) > 0 {
		return httpapi.Invalid(missing)
	}
	// Nobody has this employee in their department or below them yet, so only access to
	// everyone counts. The name is always needed.
	c, err := readChange(body, func(f *fields.Field) bool { return f.Required && f.Table == nil || v.Field(0, f) == access.Edit })
	if err != nil {
		return err
	}
	places := make([]string, len(c.columns))
	for i := range places {
		places[i] = "$" + strconv.Itoa(i+1)
	}
	var id int64
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), fmt.Sprintf("INSERT INTO employees (%s) VALUES (%s) RETURNING id",
			strings.Join(c.columns, ", "), strings.Join(places, ", ")), c.values...).Scan(&id)
		if err != nil {
			return taken(err)
		}
		dates := map[string]string{}
		if c.hireDate != nil {
			for _, t := range fields.Tables {
				dates[t.Name] = *c.hireDate
			}
		}
		return s.addRows(r.Context(), tx, id, c, dates, v.Today)
	})
	if err != nil {
		return err
	}
	text := strconv.FormatInt(id, 10)
	w.Header().Set("Location", "/api/v1/employees/"+text)
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": text})
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.Read[map[string]any](w, r)
	if err != nil {
		return err
	}
	record, err := s.one(r, v, []*fields.Field{fields.Find("hireDate")})
	if err != nil {
		return err
	}
	c, err := readChange(body, func(f *fields.Field) bool { return record.Can(f) == access.Edit })
	if err != nil {
		return err
	}
	if len(c.columns) == 0 && len(c.rows) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := Set(r.Context(), tx, record.ID, c.columns, c.values); err != nil {
			return err
		}
		dates := map[string]string{}
		// The status starts with the hire date only if that changes too.
		if was := record.Values["hireDate"]; c.hireDate != nil && (was == nil || *was != *c.hireDate) {
			dates["employmentStatus"] = *c.hireDate
		}
		return s.addRows(r.Context(), tx, record.ID, c, dates, v.Today)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]string{"id": strconv.FormatInt(record.ID, 10)})
	return nil
}

type account struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// profile is what the interface shows of an employee: the fields that the viewer may see.
func (s *Service) profile(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	record, err := s.one(r, v, fields.All)
	if err != nil {
		return err
	}
	if err := s.opened(r.Context(), v, []Record{*record}, fields.All); err != nil {
		return err
	}
	type field struct {
		Name     string   `json:"name"`
		Group    string   `json:"group"`
		Type     string   `json:"type"`
		Value    *string  `json:"value"`
		Editable bool     `json:"editable"`
		Asks     bool     `json:"asks"`
		Required bool     `json:"required"`
		Options  []string `json:"options"`
	}
	canSeeFiles := v.User.Administrator
	if !canSeeFiles {
		rows, err := s.DB.Query(r.Context(), `SELECT c.id, c.is_medical
			FROM employee_file_categories c
			WHERE NOT c.archived OR EXISTS (SELECT FROM employee_files f WHERE f.employee_id = $1 AND f.category_id = c.id)`, record.ID)
		if err != nil {
			return err
		}
		var cid int64
		var isMed bool
		if _, err := pgx.ForEachRow(rows, []any{&cid, &isMed}, func() error {
			if v.FileCategory(record.ID, cid, isMed) >= access.View {
				canSeeFiles = true
			}
			return nil
		}); err != nil {
			return err
		}
		if !canSeeFiles && record.ID == v.Employee && v.Active() {
			if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM employee_files WHERE employee_id = $1 AND share_with_employee)", record.ID).Scan(&canSeeFiles); err != nil {
				return err
			}
		}
	}
	answer := struct {
		ID      string  `json:"id"`
		Own     bool    `json:"own"`
		Fields  []field `json:"fields"`
		TimeOff bool    `json:"canSeeTimeOff"`
		Goals   bool    `json:"canSeeGoals"`
		Files   bool    `json:"canSeeFiles"`
		// Account is only there for administrators, who can change it.
		CanSetAccount bool     `json:"canSetAccount"`
		Account       *account `json:"account"`
	}{ID: strconv.FormatInt(record.ID, 10), Own: record.ID == v.Employee, Fields: []field{}, CanSetAccount: v.User.Administrator, TimeOff: v.Field(record.ID, fields.TimeOff) >= access.View, Goals: v.FieldHere(record.ID, fields.Goals) >= access.View, Files: canSeeFiles}
	for _, f := range fields.All {
		if level := record.Can(f); level >= access.View {
			answer.Fields = append(answer.Fields, field{f.Name, f.Group, f.Type, record.Values[f.Name], level == access.Edit, level == access.Ask, f.Required, append([]string{}, f.Options...)})
		}
	}
	if v.User.Administrator {
		var a account
		err := s.DB.QueryRow(r.Context(), "SELECT u.email, u.name FROM users u JOIN employees e ON e.user_id = u.id WHERE e.id = $1", record.ID).Scan(&a.Email, &a.Name)
		if err == nil {
			answer.Account = &a
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// setAccount says which account belongs to an employee. That gives the account the
// employee's own record, so only administrators can.
func (s *Service) setAccount(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
	}
	body, err := httpapi.Read[struct{ Email *string }](w, r)
	if err != nil {
		return err
	}
	record, err := s.one(r, v, nil)
	if err != nil {
		return err
	}
	var user *string
	if body.Email != nil {
		err := s.DB.QueryRow(r.Context(), "SELECT id::text FROM users WHERE email = lower($1)", strings.TrimSpace(*body.Email)).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Invalid(map[string]string{"email": "No account has this email address."})
		}
		if err != nil {
			return err
		}
	}
	_, err = s.DB.Exec(r.Context(), "UPDATE employees SET user_id = $2 WHERE id = $1", record.ID, user)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "employees_user_id_key" {
		return httpapi.Invalid(map[string]string{"email": "This account belongs to another employee."})
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
