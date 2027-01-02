// Package requests lets people change their own details: some at once, and others after someone
// approved them.
package requests

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// kind is what the approvals call these requests.
const kind = "details"

// Service answers the operations.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
}

func (s *Service) defaultCurrency() string {
	if s.Company != nil {
		return s.Company.Money()
	}
	return "USD"
}

// Routes adds them. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("POST "+auth.Path+"/employees/{id}/details", as(s.change))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/details", as(s.latest))
	mux.HandleFunc("GET "+auth.Path+"/change-requests/waiting", as(s.waiting))
	mux.HandleFunc("PUT "+auth.Path+"/change-requests/{id}", as(s.decide))
}

// request is what someone asked for. The approval has the same id.
type request struct {
	id       int64
	employee int64
	fields   map[string]*string
	note     string
	state    approvals.State
	created  time.Time
	answer   string
	decided  *time.Time
}

// load reads requests. where can use c and a, the approval.
func load(ctx context.Context, db approvals.DB, where string, args ...any) ([]*request, error) {
	rows, err := db.Query(ctx, `SELECT c.approval_id, c.employee_id, c.fields, c.note, a.state, a.created_at,
			coalesce((SELECT string_agg(d.note, E'\n' ORDER BY d.id) FROM approval_decisions d WHERE d.approval_id = a.id AND d.note <> ''), ''),
			(SELECT max(d.created_at) FROM approval_decisions d WHERE d.approval_id = a.id)
		FROM change_requests c JOIN approvals a ON a.id = c.approval_id `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*request, error) {
		q := &request{}
		return q, row.Scan(&q.id, &q.employee, &q.fields, &q.note, &q.state, &q.created, &q.answer, &q.decided)
	})
}

// waits finds the request of an employee that isn't decided yet, or nil.
func waits(ctx context.Context, db approvals.DB, employee int64) (*request, error) {
	all, err := load(ctx, db, "WHERE c.employee_id = $1 AND a.state = 'pending'", employee)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return all[0], nil
}

// lock keeps others from changing an employee and what was asked for about them. It comes
// before the lock on the approval, everywhere.
func lock(ctx context.Context, tx pgx.Tx, employee int64) error {
	_, err := tx.Exec(ctx, "SELECT FROM employees WHERE id = $1 FOR NO KEY UPDATE", employee)
	return err
}

// catalog has the fields that were named, in the order of the catalog (including archived
// custom fields so existing requests remain legible and properly permission-checked).
func catalog(cat *fields.Catalog, named map[string]*string) []*fields.Field {
	var all []*fields.Field
	for _, f := range cat.AllIncludingArchived() {
		if f.Table != nil && f.Custom {
			continue
		}
		if _, ok := named[f.Name]; ok {
			all = append(all, f)
		}
	}
	return all
}

func same(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// read checks what was sent, and says what is changed at once and what is asked for.
func read(ctx context.Context, db fields.DBReader, v *access.Viewer, defaultCurrency string, employee int64, body map[string]any, may func(*fields.Field) access.Level) (now, ask map[string]*string, err error) {
	cat := v.Catalog
	now, ask = map[string]*string{}, map[string]*string{}
	wrong := map[string]string{}
	var refused *fields.Field
	for _, name := range slices.Sorted(maps.Keys(body)) {
		f := cat.Find(name)
		if f == nil || !f.Askable() {
			wrong[name] = "It can't be set here."
			continue
		}
		_, twice := now[f.Name]
		if _, again := ask[f.Name]; twice || again {
			wrong[f.Name] = "It was sent twice, under two names."
			continue
		}
		into := now
		switch level := may(f); {
		case level < access.Ask:
			refused = f
			continue
		case level == access.Ask:
			into = ask
		}
		into[f.Name] = nil
		if f.Custom {
			var existing *string
			if f.IsList() || f.IsPerson() {
				var raw string
				err := db.QueryRow(ctx, "SELECT value FROM custom_field_values WHERE employee_id = $1 AND field_id = $2", employee, f.ID).Scan(&raw)
				if err == nil {
					existing = &raw
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return nil, nil, err
				}
			}
			clean, problem, err := fields.CleanCustomWrite(ctx, db, f, body[name], existing, defaultCurrency, v.Today, v.CanReference)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				wrong[f.Name] = problem
			}
			into[f.Name] = clean
			continue
		}
		value, ok := httpapi.Text(body[name])
		if !ok {
			wrong[f.Name] = "It must be text."
			continue
		}
		clean, problem := f.Clean(value)
		if problem != "" {
			wrong[f.Name] = problem
		}
		into[f.Name] = clean
	}
	switch {
	case refused != nil:
		return nil, nil, httpapi.Fail(http.StatusForbidden, "You don't have permission to change "+refused.Name+".")
	case len(wrong) > 0:
		return nil, nil, httpapi.Invalid(wrong)
	case len(now)+len(ask) == 0:
		return nil, nil, httpapi.Invalid(map[string]string{"fields": "There is nothing to change."})
	}
	return now, ask, nil
}

// cleanNote takes the space around a note, and says what is wrong with it.
func cleanNote(note *string) string {
	*note = strings.TrimSpace(*note)
	if utf8.RuneCountInString(*note) > 1000 {
		return "It can have at most 1000 characters."
	}
	return ""
}

// change saves what the person may change and asks for the rest, or does nothing at all.
func (s *Service) change(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, err := v.Find(ctx, s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Fields map[string]any `json:"fields"`
		// Without one, the note of what already waits stays.
		Note *string `json:"note"`
	}](w, r)
	if err != nil {
		return err
	}
	now, ask, err := read(ctx, s.DB, v, s.defaultCurrency(), id, body.Fields, func(f *fields.Field) access.Level { return v.Field(id, f) })
	if err != nil {
		return err
	}
	if body.Note != nil {
		if message := cleanNote(body.Note); message != "" {
			return httpapi.Invalid(map[string]string{"note": message})
		}
	}
	asked := []string{}
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, id); err != nil {
			return err
		}
		if err := write(ctx, tx, guard.At(s.Company, v.Today), v.Catalog, id, now); err != nil {
			return err
		}
		asked, err = s.ask(ctx, tx, v, id, now, ask, body.Note)
		return err
	}); err != nil {
		return err
	}
	changed := append([]string{}, slices.Sorted(maps.Keys(now))...)
	httpapi.JSON(w, http.StatusOK, map[string]any{"changed": changed, "asked": asked})
	return nil
}

func write(ctx context.Context, tx pgx.Tx, g guard.Guard, cat *fields.Catalog, employee int64, values map[string]*string) error {
	if len(values) == 0 {
		return nil
	}
	columns, all := []string{}, []any{}
	custom := map[int]*string{}
	for _, f := range catalog(cat, values) {
		if f.Archived {
			continue
		}
		if f.Custom {
			custom[f.ID] = values[f.Name]
			continue
		}
		columns, all = append(columns, f.Column), append(all, values[f.Name])
	}
	if len(columns) > 0 {
		if err := employees.Set(ctx, tx, g, employee, columns, all); err != nil {
			return err
		}
	}
	return employees.SetCustom(ctx, tx, g, employee, custom)
}

func formatAsked(f *fields.Field, raw *string, lookup *fields.ValueLookup) *string {
	if raw == nil || !f.Custom || lookup == nil {
		return raw
	}
	return lookup.FormatStored(f, *raw)
}

// ask adds what was asked for to what waits already. Fields that go back to the value that
// counts, that the person just changed or that they may not ask for anymore are left out. What
// others change leaves the request as it is.
func (s *Service) ask(ctx context.Context, tx pgx.Tx, v *access.Viewer, employee int64, now, ask map[string]*string, note *string) ([]string, error) {
	if employee != v.Employee {
		return []string{}, nil
	}
	old, err := waits(ctx, tx, employee)
	if err != nil {
		return nil, err
	}
	wanted := map[string]*string{}
	if old != nil {
		for _, f := range catalog(v.Catalog, old.fields) {
			if !f.Archived && v.Field(employee, f) >= access.Ask {
				wanted[f.Name] = old.fields[f.Name]
			}
		}
	}
	asked := []string{}
	askFields := catalog(v.Catalog, ask)
	values, err := employees.LoadAll(ctx, tx, v.Today, askFields, []int64{employee})
	if err != nil {
		return nil, err
	}
	needOpt, needEmp := false, false
	for _, f := range askFields {
		if f.Custom && f.IsList() {
			needOpt = true
		}
		if f.Custom && f.IsPerson() {
			needEmp = true
		}
	}
	var lookup *fields.ValueLookup
	if needOpt || needEmp {
		lookup, err = fields.LoadValueLookup(ctx, tx, needOpt, needEmp)
		if err != nil {
			return nil, err
		}
	}
	for name, value := range ask {
		f := v.Catalog.Find(name)
		formatted := value
		if f != nil {
			formatted = formatAsked(f, value, lookup)
		}
		if len(values) == 1 && same(values[0].Values[name], formatted) {
			delete(wanted, name)
			continue
		}
		wanted[name] = value
		asked = append(asked, name)
	}
	for name := range now {
		delete(wanted, name)
	}
	slices.Sort(asked)
	if old != nil {
		if maps.EqualFunc(wanted, old.fields, same) && (note == nil || *note == old.note || len(ask) == 0) {
			return asked, nil
		}
		if note == nil {
			note = &old.note
		}
		// Whoever looks at the old one must not approve something that they didn't see.
		if err := approvals.Cancel(ctx, tx, old.id); err != nil {
			return nil, err
		}
	}
	if len(wanted) == 0 {
		if old != nil {
			if err := notifications.OnApprovalCancelled(ctx, tx, old.id); err != nil {
				return nil, err
			}
		}
		return asked, nil
	}
	id, err := approvals.Start(ctx, tx, kind, employee, v.User.ID)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(wanted)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO change_requests (approval_id, employee_id, fields, note) VALUES ($1, $2, $3::text::jsonb, $4)", id, employee, string(text), cmp.Or(note, new(string))); err != nil {
		return nil, err
	}
	if old != nil {
		err = notifications.OnReplaced(ctx, tx, old.id, id, kind, id, "/approvals", v.Today)
	} else {
		err = notifications.OnApprovalStarted(ctx, tx, id, kind, id, "/approvals", v.Today)
	}
	return asked, err
}

// shownField is a field with the value that counts and the one that was asked for.
type shownField struct {
	Name  string  `json:"name"`
	Label string  `json:"label,omitempty"`
	Type  string  `json:"type"`
	Now   *string `json:"now"`
	Asked *string `json:"asked"`
}

type shown struct {
	ID         string          `json:"id"`
	Employee   string          `json:"employeeId"`
	Name       string          `json:"name"`
	State      approvals.State `json:"state"`
	Fields     []shownField    `json:"fields"`
	Note       string          `json:"note"`
	Answer     string          `json:"answer"`
	WaitingFor []string        `json:"waitingFor"`
	CanCancel  bool            `json:"canCancel"`
	Created    time.Time       `json:"createdAt"`
}

// show prepares requests for the interface. may says which fields the viewer gets to see. What
// they see of others is in the log before it is sent.
func (s *Service) show(ctx context.Context, v *access.Viewer, all []*request, may func(*request, *fields.Field) bool) ([]shown, error) {
	out := []shown{}
	name := v.Catalog.Find("displayName")
	wanted, ids, pending := map[string]*string{name.Name: nil}, []int64{}, []int64{}
	for _, q := range all {
		ids = append(ids, q.employee)
		if q.state == approvals.Pending {
			pending = append(pending, q.id)
		}
		for field := range q.fields {
			wanted[field] = nil
		}
	}
	wantedFields := catalog(v.Catalog, wanted)
	records, err := employees.LoadAll(ctx, s.DB, v.Today, wantedFields, ids)
	if err != nil {
		return nil, err
	}
	needOpt, needEmp := false, false
	for _, f := range wantedFields {
		if f.Custom && f.IsList() {
			needOpt = true
		}
		if f.Custom && f.IsPerson() {
			needEmp = true
		}
	}
	var lookup *fields.ValueLookup
	if needOpt || needEmp {
		lookup, err = fields.LoadValueLookup(ctx, s.DB, needOpt, needEmp)
		if err != nil {
			return nil, err
		}
	}
	values := map[int64]map[string]*string{}
	for _, record := range records {
		values[record.ID] = record.Values
	}
	waiting, mine, err := s.waitingFor(ctx, v, pending)
	if err != nil {
		return nil, err
	}
	var opened access.Opened
	for _, q := range all {
		one := shown{ID: strconv.FormatInt(q.id, 10), Employee: strconv.FormatInt(q.employee, 10), State: q.state, Fields: []shownField{},
			WaitingFor: append([]string{}, waiting[q.id]...), CanCancel: q.employee == v.Employee && q.state == approvals.Pending, Created: q.created}
		if display := values[q.employee][name.Name]; display != nil {
			one.Name = *display
		}
		for _, f := range catalog(v.Catalog, q.fields) {
			if may(q, f) {
				label := ""
				if f.Custom {
					label = f.Label
				}
				one.Fields = append(one.Fields, shownField{f.Name, label, f.Type, values[q.employee][f.Name], formatAsked(f, q.fields[f.Name], lookup)})
				opened.Add(v, q.employee, f)
			}
		}
		if len(one.Fields) == 0 {
			continue
		}
		// What they write to each other can tell more than the fields do.
		if q.employee == v.Employee || mine[q.id] {
			one.Note, one.Answer = q.note, q.answer
		}
		out = append(out, one)
	}
	return out, opened.Save(ctx, s.DB, v)
}

// waitingFor names who can decide on requests now, and says which wait for the viewer.
func (s *Service) waitingFor(ctx context.Context, v *access.Viewer, ids []int64) (all map[int64][]string, mine map[int64]bool, err error) {
	all, mine = map[int64][]string{}, map[int64]bool{}
	if len(ids) == 0 {
		return all, mine, nil
	}
	people, err := approvals.LoadPeople(ctx, s.DB, v.Today)
	if err != nil {
		return nil, nil, err
	}
	steps, err := approvals.Load(ctx, s.DB, ids)
	if err != nil {
		return nil, nil, err
	}
	for _, step := range steps {
		mine[step.ID] = people.CanDecide(step, v.User.ID)
		rows, err := s.DB.Query(ctx, "SELECT name FROM users WHERE id = ANY($1::text[]::uuid[]) ORDER BY lower(name), number", people.Deciders(step))
		if err != nil {
			return nil, nil, err
		}
		if all[step.ID], err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, nil, err
		}
	}
	return all, mine, nil
}

// told is how long people see the answer to their last request.
const told = 30 * 24 * time.Hour

// latest has what waits about an employee, as far as the viewer may see those fields. The
// person also gets the answer to the last one for a while.
func (s *Service) latest(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, err := v.Find(ctx, s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	all, err := load(ctx, s.DB, "WHERE c.employee_id = $1 AND a.state <> 'cancelled' ORDER BY c.approval_id DESC LIMIT 1", id)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(q *request) bool {
		answered := id == v.Employee && q.decided != nil && time.Since(*q.decided) < told
		return q.state != approvals.Pending && !answered
	})
	found, err := s.show(ctx, v, all, func(q *request, f *fields.Field) bool {
		return v.Field(q.employee, f) >= access.View
	})
	if err != nil {
		return err
	}
	answer := struct {
		Request *shown `json:"request"`
	}{}
	if len(found) > 0 {
		answer.Request = &found[0]
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

const pageSize = 100

// waiting lists what someone has to decide on, oldest first. It shows the fields that were asked
// for, whatever else they may see of the person.
func (s *Service) waiting(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	query := httpapi.ReadQuery(r)
	page := query.Int("page", 1, 1, 1_000_000)
	if err := query.Err(); err != nil {
		return err
	}
	people, err := approvals.LoadPeople(ctx, s.DB, v.Today)
	if err != nil {
		return err
	}
	mine, err := approvals.Waiting(ctx, s.DB, people, kind, v.User.ID)
	if err != nil {
		return err
	}
	from := min((page-1)*pageSize, len(mine))
	to := min(from+pageSize, len(mine))
	ids := []int64{}
	for _, one := range mine[from:to] {
		ids = append(ids, one.ID)
	}
	all, err := load(ctx, s.DB, "WHERE c.approval_id = ANY($1) AND a.state = 'pending' ORDER BY c.approval_id", ids)
	if err != nil {
		return err
	}
	out, err := s.show(ctx, v, all, func(*request, *fields.Field) bool { return true })
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"requests": out, "count": len(mine), "hasMore": to < len(mine)})
	return nil
}

// hidden is the answer about a request that someone has nothing to do with. Only
// administrators learn that one doesn't exist.
func hidden(v *access.Viewer) error {
	if v.User.Administrator {
		return httpapi.Fail(http.StatusNotFound, "There is no request with this id.")
	}
	return httpapi.Fail(http.StatusForbidden, "You don't have permission to see this request.")
}

// knows says whether someone may learn that a request exists: it is theirs, it waits for them,
// they decided on it, or they may see all its fields.
func knows(ctx context.Context, db approvals.DB, v *access.Viewer, people *approvals.People, q *request) (bool, error) {
	if q.employee == v.Employee || !slices.ContainsFunc(catalog(v.Catalog, q.fields), func(f *fields.Field) bool { return v.Field(q.employee, f) < access.View }) {
		return true, nil
	}
	var decided bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM approval_decisions WHERE approval_id = $1 AND user_id = $2)", q.id, v.User.ID).Scan(&decided); err != nil || decided {
		return decided, err
	}
	steps, err := approvals.Load(ctx, db, []int64{q.id})
	return len(steps) == 1 && people.CanDecide(steps[0], v.User.ID), err
}

// decide approves, refuses or takes back a request.
func (s *Service) decide(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return hidden(v)
	}
	// Whose it is never changes, so this needs no lock.
	var employee int64
	if err := s.DB.QueryRow(ctx, "SELECT employee_id FROM change_requests WHERE approval_id = $1", id).Scan(&employee); errors.Is(err, pgx.ErrNoRows) {
		return hidden(v)
	} else if err != nil {
		return err
	}
	// Read it before anything is locked: it can take as long as the sender likes. What is wrong
	// with it is only told to people who may know of the request.
	body, wrongBody := httpapi.ReadKnown[struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}](w, r)
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, employee); err != nil {
			return err
		}
		all, err := load(ctx, tx, "WHERE c.approval_id = $1", id)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return hidden(v)
		}
		people, err := approvals.LoadPeople(ctx, tx, v.Today)
		if err != nil {
			return err
		}
		if known, err := knows(ctx, tx, v, people, all[0]); err != nil {
			return err
		} else if !known {
			return hidden(v)
		}
		if wrongBody != nil {
			return wrongBody
		}
		if message := cleanNote(&body.Note); message != "" {
			return httpapi.Invalid(map[string]string{"note": message})
		}
		switch body.Status {
		case "cancelled":
			if employee != v.Employee {
				return httpapi.Fail(http.StatusForbidden, "Only the person can take this request back.")
			}
			if err := approvals.Cancel(ctx, tx, id); err != nil {
				return err
			}
			return notifications.OnApprovalCancelled(ctx, tx, id)
		case "refused":
			if body.Note == "" {
				return httpapi.Invalid(map[string]string{"note": "Say why it is refused."})
			}
		case "approved":
		default:
			return httpapi.Invalid(map[string]string{"status": "It must be approved, refused or cancelled."})
		}
		state, err := approvals.Decide(ctx, tx, people, id, v.User.ID, body.Status == "approved", body.Note)
		if err != nil {
			return err
		}
		if state == approvals.Approved {
			err = write(ctx, tx, guard.At(s.Company, v.Today), v.Catalog, employee, all[0].fields)
			// 409 is for a request that is over. This one still waits.
			var problem *httpapi.Error
			if errors.As(err, &problem) && len(problem.Fields) > 0 {
				return httpapi.Invalid(problem.Fields)
			}
			if err != nil {
				return err
			}
		}
		return notifications.OnDecisionStep(ctx, tx, id, kind, id, state, employee, "/people?employee="+strconv.FormatInt(employee, 10), "/approvals", v.Today)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, struct{}{})
	return nil
}
