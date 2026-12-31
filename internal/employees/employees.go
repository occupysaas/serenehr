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
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/history"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on employees.
type Service struct {
	DB      *pgxpool.Pool
	History *history.Service
	Company *company.Company
}

func (s *Service) defaultCurrency() string {
	if s.Company != nil {
		return s.Company.Money()
	}
	return "USD"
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
	ID        int64
	Values    map[string]*string
	RawValues map[string]string
	viewer    *access.Viewer
	day       string
}

// Can says what the viewer may do with a field of this record.
func (r *Record) Can(f *fields.Field) access.Level {
	level := r.viewer.Field(r.ID, f)
	if r.day != r.viewer.Today && f.Name == "status" {
		// Only who sees the history learns what it was on another day.
		level = min(level, r.viewer.Field(r.ID, r.viewer.Catalog.Find("employmentHistoryStatus")))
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
				delete(all[i].RawValues, f.Name)
			}
		}
	}
	return all, nil
}

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// LoadAll reads fields of employees without asking who may see them. Only code with a rule of
// its own may use it, such as the directory. Everything else uses Load.
func LoadAll(ctx context.Context, db querier, today string, wanted []*fields.Field, ids []int64) ([]Record, error) {
	var standardFields, customFields []*fields.Field
	for _, f := range wanted {
		if f.Custom {
			if f.Table == nil {
				customFields = append(customFields, f)
			}
			continue
		}
		standardFields = append(standardFields, f)
	}
	columns := []string{"e.id"}
	for _, f := range standardFields {
		columns = append(columns, f.Select())
	}
	rows, err := db.Query(ctx, "SELECT "+strings.Join(columns, ", ")+" FROM "+fields.From+" WHERE $2::bigint[] IS NULL OR e.id = ANY($2) ORDER BY e.id", today, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Record
	for rows.Next() {
		record := Record{Values: map[string]*string{}, RawValues: map[string]string{}}
		values := make([]*string, len(standardFields))
		into := []any{&record.ID}
		for i := range values {
			into = append(into, &values[i])
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		for i, f := range standardFields {
			record.Values[f.Name] = values[i]
		}
		all = append(all, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(customFields) == 0 || len(all) == 0 {
		return all, nil
	}

	empIndex := make(map[int64]int, len(all))
	empIDs := make([]int64, len(all))
	for i := range all {
		empIndex[all[i].ID] = i
		empIDs[i] = all[i].ID
		for _, f := range customFields {
			all[i].Values[f.Name] = nil
		}
	}
	fieldByID := make(map[int]*fields.Field, len(customFields))
	fieldIDs := make([]int, 0, len(customFields))
	needOptions, needEmployees := false, false
	for _, f := range customFields {
		fieldByID[f.ID] = f
		fieldIDs = append(fieldIDs, f.ID)
		if f.IsList() {
			needOptions = true
		}
		if f.IsPerson() {
			needEmployees = true
		}
	}
	lookup, err := fields.LoadValueLookup(ctx, db, needOptions, needEmployees)
	if err != nil {
		return nil, err
	}
	cRows, err := db.Query(ctx, `SELECT employee_id, field_id, value FROM custom_field_values
		WHERE employee_id = ANY($1) AND field_id = ANY($2)`, empIDs, fieldIDs)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()
	for cRows.Next() {
		var empID int64
		var fieldID int
		var raw string
		if err := cRows.Scan(&empID, &fieldID, &raw); err != nil {
			return nil, err
		}
		if idx, ok := empIndex[empID]; ok {
			if f := fieldByID[fieldID]; f != nil {
				all[idx].RawValues[f.Name] = raw
				all[idx].Values[f.Name] = lookup.FormatStored(f, raw)
			}
		}
	}
	return all, cRows.Err()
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
		if f := v.Catalog.Find(name); f != nil && !(f.Custom && f.Table != nil) {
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

func (s *Service) fields(w http.ResponseWriter, _ *http.Request, v *access.Viewer) error {
	type field struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Type  string `json:"type"`
		Alias string `json:"alias"`
	}
	all := []field{}
	for _, f := range v.Catalog.All() {
		if f.Custom && !v.MaySeeAny(f) {
			continue
		}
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
	// custom holds standalone custom field writes keyed by custom_fields.id (nil deletes).
	custom map[int]*string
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
func readChange(ctx context.Context, db querier, v *access.Viewer, defaultCurrency string, employeeID int64, body map[string]any, may func(*fields.Field) bool) (change, error) {
	cat := v.Catalog
	c := change{custom: map[int]*string{}, rows: map[*fields.Table]map[string]any{}}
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
		f := cat.Find(name)
		if f == nil || !f.Writable() || (f.Custom && f.Table != nil) {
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
		if f.Custom {
			var existing *string
			if employeeID > 0 && (f.IsList() || f.IsPerson()) {
				var raw string
				err := db.QueryRow(ctx, "SELECT value FROM custom_field_values WHERE employee_id = $1 AND field_id = $2", employeeID, f.ID).Scan(&raw)
				if err == nil {
					existing = &raw
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return c, err
				}
			}
			clean, problem, err := fields.CleanCustomWrite(ctx, db, f, body[name], existing, defaultCurrency, v.Today, v.CanReference)
			if err != nil {
				return c, err
			}
			if problem != "" {
				wrong[name] = problem
				continue
			}
			c.custom[f.ID] = clean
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

// SetCustom writes standalone custom field values for an employee. A nil value clears the field.
func SetCustom(ctx context.Context, tx pgx.Tx, employee int64, values map[int]*string) error {
	if len(values) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, "UPDATE employees SET changed_at = now() WHERE id = $1", employee); err != nil {
		return err
	}
	for _, fieldID := range slices.Sorted(maps.Keys(values)) {
		val := values[fieldID]
		if val == nil {
			if _, err := tx.Exec(ctx, "DELETE FROM custom_field_values WHERE employee_id = $1 AND field_id = $2", employee, fieldID); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO custom_field_values (employee_id, field_id, value) VALUES ($1, $2, $3)
			ON CONFLICT (employee_id, field_id) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, employee, fieldID, *val); err != nil {
			return err
		}
	}
	return nil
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
	c, err := readChange(r.Context(), s.DB, v, s.defaultCurrency(), 0, body, func(f *fields.Field) bool {
		return f.Required && f.Table == nil && !f.Custom || v.Field(0, f) == access.Edit
	})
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
		if err := SetCustom(r.Context(), tx, id, c.custom); err != nil {
			return err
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
	record, err := s.one(r, v, []*fields.Field{v.Catalog.Find("hireDate")})
	if err != nil {
		return err
	}
	c, err := readChange(r.Context(), s.DB, v, s.defaultCurrency(), record.ID, body, func(f *fields.Field) bool { return record.Can(f) == access.Edit })
	if err != nil {
		return err
	}
	if len(c.columns) == 0 && len(c.rows) == 0 && len(c.custom) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if len(c.columns) > 0 {
			if err := Set(r.Context(), tx, record.ID, c.columns, c.values); err != nil {
				return err
			}
		}
		if err := SetCustom(r.Context(), tx, record.ID, c.custom); err != nil {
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
	allFields := v.Catalog.All()
	record, err := s.one(r, v, allFields)
	if err != nil {
		return err
	}
	if err := s.opened(r.Context(), v, []Record{*record}, allFields); err != nil {
		return err
	}
	listOptions := map[string][]string{}
	needOptions, needMultiLookup := false, false
	for _, f := range allFields {
		if f.Custom && f.List && record.Can(f) >= access.Ask {
			needOptions = true
		}
		if f.Custom && f.Type == fields.MultiList && record.Can(f) >= access.View && record.RawValues[f.Name] != "" {
			needMultiLookup = true
		}
	}
	if needOptions {
		rows, err := s.DB.Query(r.Context(), "SELECT list, name FROM list_options WHERE NOT archived ORDER BY lower(name)")
		if err != nil {
			return err
		}
		var listName, optName string
		if _, err := pgx.ForEachRow(rows, []any{&listName, &optName}, func() error {
			listOptions[listName] = append(listOptions[listName], optName)
			return nil
		}); err != nil {
			return err
		}
	}
	var multiLookup *fields.ValueLookup
	if needMultiLookup {
		if multiLookup, err = fields.LoadValueLookup(r.Context(), s.DB, true, false); err != nil {
			return err
		}
	}
	type field struct {
		Name       string   `json:"name"`
		Label      string   `json:"label,omitempty"`
		Group      string   `json:"group"`
		Type       string   `json:"type"`
		Value      *string  `json:"value"`
		EmployeeID *string  `json:"employeeId,omitempty"`
		Selected   []string `json:"selected,omitempty"`
		Editable   bool     `json:"editable"`
		Asks       bool     `json:"asks"`
		Required   bool     `json:"required"`
		Options    []string `json:"options"`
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
	for _, f := range allFields {
		if level := record.Can(f); level >= access.View {
			opts := append([]string{}, f.Options...)
			if f.Custom && f.List && level >= access.Ask {
				opts = append(opts, listOptions[f.Name]...)
			}
			label := ""
			if f.Custom {
				label = f.Label
			}
			var empID *string
			if f.Custom && f.IsPerson() {
				if raw := record.RawValues[f.Name]; raw != "" {
					empID = &raw
				}
			}
			var selected []string
			if f.Custom && f.Type == fields.MultiList && multiLookup != nil {
				if raw := record.RawValues[f.Name]; raw != "" {
					selected = multiLookup.FormatStoredList(f, raw)
				}
			}
			answer.Fields = append(answer.Fields, field{f.Name, label, f.Group, f.Type, record.Values[f.Name], empID, selected, level == access.Edit, level == access.Ask, f.Required, opts})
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
