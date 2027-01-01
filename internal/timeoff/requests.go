package timeoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/notifications"
)

// The states of a request, in the words and the spelling of BambooHR's API.
const (
	requested  = "requested"
	approved   = "approved"
	denied     = "denied"
	canceled   = "canceled"
	superceded = "superceded"
)

// Request is time off that someone asked for, or that was recorded for them.
type Request struct {
	ID       int64
	Employee int64
	Name     string
	Type     int64
	TypeName string
	Units    string
	// Approval is nil for what was recorded directly.
	Approval *int64
	// Replaces is the request whose place this takes once it is approved.
	Replaces *int64
	State    string
	Start    string
	End      string
	// Note is from whoever asks, and Answer from whoever decided or recorded it.
	Note      string
	Answer    string
	Created   time.Time
	Changed   time.Time
	ChangedBy *int64
	Days      []Cost
	// Imported is whether it was made and decided somewhere else.
	Imported bool
}

// Total is what the request costs.
func (q *Request) Total() (sum Amount) {
	for _, day := range q.Days {
		sum += day.Amount
	}
	return sum
}

// loadRequests reads requests. rest is SQL from WHERE on, where q is the request.
func loadRequests(ctx context.Context, db approvals.DB, rest string, args ...any) ([]*Request, error) {
	rows, err := db.Query(ctx, `SELECT q.id, q.employee_id, `+fields.Find("displayName").Select()+`, q.type_id, t.name, t.units, q.approval_id, q.replaces, q.state,
			q.starts::text, q.ends::text, q.note, q.answer, q.created_at, q.changed_at, u.number, q.imported,
			ARRAY(SELECT d.day::text FROM time_off_request_days d WHERE d.request_id = q.id ORDER BY d.day),
			ARRAY(SELECT (d.amount * 10000)::bigint FROM time_off_request_days d WHERE d.request_id = q.id ORDER BY d.day)
		FROM time_off_requests q JOIN employees e ON e.id = q.employee_id JOIN time_off_types t ON t.id = q.type_id LEFT JOIN users u ON u.id = q.changed_by `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Request, error) {
		q := &Request{}
		var days []string
		var amounts []int64
		err := row.Scan(&q.ID, &q.Employee, &q.Name, &q.Type, &q.TypeName, &q.Units, &q.Approval, &q.Replaces, &q.State,
			&q.Start, &q.End, &q.Note, &q.Answer, &q.Created, &q.Changed, &q.ChangedBy, &q.Imported, &days, &amounts)
		for i := range days {
			q.Days = append(q.Days, Cost{days[i], Amount(amounts[i])})
		}
		return q, err
	})
}

// canChange says whether someone may change or cancel a request: the person while it waits
// and, once it is approved, until its first day. Whoever may change their time off always can.
func canChange(v *access.Viewer, q *Request) bool {
	switch {
	case q.State != requested && q.State != approved:
		return false
	case v.Field(q.Employee, fields.TimeOff) == access.Edit:
		return true
	}
	return v.Employee == q.Employee && (q.State == requested || v.Today < q.Start)
}

// lockEmployee lets only one change of someone's requests happen at a time. Take it before the
// lock of an approval, always in this order.
func lockEmployee(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, "SELECT FROM employees WHERE id = $1 FOR NO KEY UPDATE", id)
	return err
}

// plan is time off that someone wants, before it is a request.
type plan struct {
	Employee int64
	Type     int64
	Units    string
	Costs    []Cost
	Last     string
	// Skip are requests that don't count: the one itself and those that it replaces.
	Skip []int64
	// Days are the days with their hours, to see whether they are free. Nil if that was
	// checked before.
	Days []calendar.Day
	// Approving says that other requests that wait don't count: the first that is approved
	// gets the time.
	Approving bool
	// Looking says that nothing is decided, so nobody has to wait for it. It needs a snapshot.
	Looking bool
}

// The reasons why a plan isn't possible. The interface knows them.
const (
	noPolicy = "noPolicy"
	nothing  = "nothing"
	dayTaken = "taken"
	tooMuch  = "tooMuch"
)

// outcome is what a plan does to the balance, and why it isn't possible.
type outcome struct {
	Limited       bool
	Before, After Amount // at the end of the last day, with the other requests that wait
	Below         Amount
	Problem       string
	Day           string
	Missing       Amount
}

// err is the answer to a plan that isn't possible.
func (o *outcome) err() error {
	switch o.Problem {
	case noPolicy:
		return httpapi.Invalid(map[string]string{"timeOffTypeId": "The employee has no policy for this time off type."})
	case nothing:
		return httpapi.Invalid(map[string]string{"end": costsNothing})
	case dayTaken:
		return httpapi.Fail(http.StatusConflict, "There is already time off on "+o.Day+" that leaves too little of the day.")
	case tooMuch:
		return httpapi.Invalid(map[string]string{"timeOffTypeId": "The balance isn't enough: " + o.Missing.String() + " is missing on " + o.Day + "."})
	}
	return nil
}

// look finds out what a plan does. To rely on it, lock the employee before.
func (s *Service) look(ctx context.Context, tx pgx.Tx, p *plan) (*outcome, error) {
	o := &outcome{}
	var kind, units string
	var below int64
	// The lock keeps the units and the policy as they are.
	lock := " FOR SHARE OF a, t"
	if p.Looking {
		lock = ""
	}
	err := tx.QueryRow(ctx, `SELECT p.kind, (p.below * 10000)::bigint, t.units FROM time_off_assignments a JOIN time_off_policies p ON p.id = a.policy_id JOIN time_off_types t ON t.id = a.type_id
		WHERE a.employee_id = $1 AND a.type_id = $2`+lock, p.Employee, p.Type).Scan(&kind, &below, &units)
	if errors.Is(err, pgx.ErrNoRows) {
		o.Problem = noPolicy
		return o, nil
	}
	if err != nil {
		return nil, err
	}
	if units != p.Units {
		return nil, httpapi.Fail(http.StatusConflict, "The units of this category have just changed. Try again.")
	}
	o.Limited, o.Below = kind != "discretionary", Amount(below)
	if o.Limited {
		entries, err := s.counted(ctx, tx, p)
		if err != nil {
			return nil, err
		}
		without, with, err := s.foresee(ctx, tx, p, entries)
		if err != nil {
			return nil, err
		}
		o.Before, o.After = sum(without, p.Last), sum(with, p.Last)
		for _, cost := range p.Costs {
			o.After -= cost.Amount
		}
		if low, day := lowest(with, p.Costs); len(p.Costs) > 0 && low < -o.Below {
			o.Problem, o.Day, o.Missing = tooMuch, day, -o.Below-low
		}
	}
	if p.Days != nil {
		day, err := s.takenDay(ctx, tx, p)
		if err != nil {
			return nil, err
		}
		if day != "" {
			o.Problem, o.Day, o.Missing = dayTaken, day, 0
		}
	}
	if len(p.Costs) == 0 {
		o.Problem = nothing
	}
	return o, nil
}

// foresee adds what will be earned and cut to the entries, once without the plan and once with
// it: time that is taken before a cut isn't lost there. The costs of the plan aren't in either.
func (s *Service) foresee(ctx context.Context, tx pgx.Tx, p *plan, entries []Cost) (without, with []Cost, err error) {
	r, err := s.rules(ctx, tx, p.Employee, p.Type)
	if err != nil || r == nil {
		return entries, entries, err
	}
	until := p.Last
	for _, entry := range entries {
		until = max(until, entry.Day)
	}
	until = min(until, furthest(s.today()))
	// The last cut is worked out again, so what is there of it doesn't count.
	last := r.cutDay()
	_, cut, err := written(ctx, tx, p.Employee, p.Type, last)
	if err != nil {
		return nil, nil, err
	}
	if cut != 0 {
		entries = append(entries, Cost{last, -cut})
	}
	add := func(costs []Cost) []Cost {
		all := slices.Clone(entries)
		for _, cost := range costs {
			all = append(all, Cost{cost.Day, -cost.Amount})
		}
		done := slices.Clone(entries)
		for _, e := range r.replay(all, until) {
			done = append(done, Cost{e.Day, e.Amount})
		}
		return done
	}
	return add(nil), add(p.Costs), nil
}

// sum is the balance at the end of a day.
func sum(entries []Cost, day string) Amount {
	var all Amount
	for _, entry := range entries {
		if entry.Day <= day {
			all += entry.Amount
		}
	}
	return all
}

// check is look for a plan that must be possible.
func (s *Service) check(ctx context.Context, tx pgx.Tx, p *plan) error {
	o, err := s.look(ctx, tx, p)
	if err != nil {
		return err
	}
	return o.err()
}

// counted has the entries by day, with the other requests that wait.
func (s *Service) counted(ctx context.Context, tx pgx.Tx, p *plan) ([]Cost, error) {
	rows, err := tx.Query(ctx, `SELECT day::text, (sum(amount) * 10000)::bigint FROM (
			SELECT day, amount FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 AND NOT coalesce(request_id = ANY($3), false)
			UNION ALL
			SELECT d.day, -d.amount FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
				WHERE q.employee_id = $1 AND q.type_id = $2 AND q.state = 'requested' AND NOT q.id = ANY($3) AND NOT $4
					AND NOT EXISTS (SELECT FROM time_off_requests o WHERE o.id = q.replaces AND o.state = 'approved' AND o.type_id = q.type_id)
			UNION ALL
			-- What an opening balance had taken for those that don't count comes back today.
			SELECT $5::text::date, d.amount FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
				WHERE q.employee_id = $1 AND q.type_id = $2 AND q.state = 'approved' AND q.id = ANY($3) AND d.comes_back
		) x GROUP BY day`, p.Employee, p.Type, p.skip(), p.Approving, s.today())
	if err != nil {
		return nil, err
	}
	entries, err := pgx.CollectRows(rows, scanCost)
	if err != nil || p.Approving {
		return entries, err
	}
	// Those that wait to replace approved time of the same category: what they take, and what
	// comes back for it.
	rows, err = tx.Query(ctx, `SELECT q.id, (CASE WHEN d.covered THEN $4::text::date ELSE d.day END)::text, (sum(CASE WHEN d.request_id = q.id THEN d.amount ELSE -d.amount END) * 10000)::bigint
		FROM time_off_requests q JOIN time_off_requests o ON o.id = q.replaces AND o.state = 'approved' AND o.type_id = q.type_id
		JOIN time_off_request_days d ON d.request_id IN (q.id, o.id)
		WHERE q.employee_id = $1 AND q.type_id = $2 AND q.state = 'requested' AND NOT q.id = ANY($3) AND (NOT d.covered OR d.comes_back) GROUP BY 1, 2 ORDER BY 1, 2`, p.Employee, p.Type, p.skip(), s.today())
	if err != nil {
		return nil, err
	}
	changes := map[int64][]Cost{}
	var id int64
	var cost Cost
	if _, err := pgx.ForEachRow(rows, []any{&id, &cost.Day, &cost.Amount}, func() error {
		changes[id] = append(changes[id], cost)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, change := range changes {
		entries = append(entries, inAddition(change)...)
	}
	return entries, nil
}

func (p *plan) skip() []int64 { return append([]int64{}, p.Skip...) }

func scanCost(row pgx.CollectableRow) (Cost, error) {
	var cost Cost
	return cost, row.Scan(&cost.Day, &cost.Amount)
}

// takenDay finds a day that doesn't have enough left beside the other requests. They can be of
// categories with other units, so it adds up parts of the day. What replaces an approved
// request counts beside it, because either of the two can be true in the end.
func (s *Service) takenDay(ctx context.Context, tx pgx.Tx, p *plan) (string, error) {
	rows, err := tx.Query(ctx, `SELECT d.day::text, t.units, (d.amount * 10000)::bigint, coalesce(o.id, q.id) FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
			JOIN time_off_types t ON t.id = q.type_id LEFT JOIN time_off_requests o ON o.id = q.replaces AND o.state = 'approved'
		WHERE q.employee_id = $1 AND q.state IN ('requested', 'approved') AND NOT q.id = ANY($2) AND d.day BETWEEN $3::text::date AND $4::text::date`,
		p.Employee, p.skip(), p.Days[0].Date, p.Last)
	if err != nil {
		return "", err
	}
	hours := map[string]Amount{}
	for _, cost := range full(p.Days, "hours") {
		hours[cost.Day] = cost.Amount
	}
	// part is what an amount is of a day, times both the hours of the day and one.
	part := func(day, units string, amount Amount) Amount {
		if units == "days" {
			return amount * hours[day]
		}
		return amount * one
	}
	// Of a request and its replacement, the larger part counts.
	type key struct {
		day string
		id  int64
	}
	parts := map[key]Amount{}
	var day, units string
	var amount Amount
	var id int64
	if _, err := pgx.ForEachRow(rows, []any{&day, &units, &amount, &id}, func() error {
		k := key{day, id}
		parts[k] = max(parts[k], part(day, units, amount))
		return nil
	}); err != nil {
		return "", err
	}
	used := map[string]Amount{}
	for k, amount := range parts {
		used[k.day] += amount
	}
	for _, cost := range p.Costs {
		if used[cost.Day]+part(cost.Day, p.Units, cost.Amount) > hours[cost.Day]*one {
			return cost.Day, nil
		}
	}
	return "", nil
}

// wanted is what someone sends to ask for time off, in either API.
type wanted struct {
	Type  int64
	Start string
	End   string
	// Days are the amounts by day, Total fills the days in order. Without either it is all.
	Days  map[string]Amount
	Total *Amount
}

// wrongDates says what is wrong with the first and the last day.
func wrongDates(start, end string, wrong map[string]string) {
	for name, day := range map[string]string{"start": start, "end": end} {
		if !fields.ValidDate(day) {
			wrong[name] = "It must be a date such as 2026-12-31."
		}
	}
	if len(wrong) > 0 {
		return
	}
	a, _ := time.Parse(time.DateOnly, start)
	b, _ := time.Parse(time.DateOnly, end)
	if b.Before(a) || b.Sub(a) > 365*24*time.Hour {
		wrong["end"] = "It must be on or after the first day, and at most a year later."
	}
}

// plan works out what each day costs. Without any working day it has no costs.
func (s *Service) plan(ctx context.Context, v *access.Viewer, employee int64, want wanted) (*plan, error) {
	p := &plan{Employee: employee, Type: want.Type, Last: want.End}
	err := s.DB.QueryRow(ctx, "SELECT units FROM time_off_types WHERE id = $1 AND NOT archived", want.Type).Scan(&p.Units)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpapi.Invalid(map[string]string{"timeOffTypeId": "There is no time off type with this id."})
	}
	if err != nil {
		return nil, err
	}
	known := v.Today
	if v.Field(employee, fields.Find("workWeek")) == access.Edit {
		known = want.End
	}
	if p.Days, err = calendar.Days(ctx, s.DB, employee, want.Start, want.End, known); err != nil {
		return nil, err
	}
	p.Costs = full(p.Days, p.Units)
	if len(p.Costs) == 0 {
		return p, nil
	}
	var wrong string
	if want.Days != nil {
		p.Costs, wrong = chosen(p.Costs, want.Days)
	} else if want.Total != nil {
		p.Costs, wrong = spread(p.Costs, *want.Total)
	}
	if wrong != "" && wrong != costsNothing {
		return nil, httpapi.Invalid(map[string]string{"amount": wrong})
	}
	return p, nil
}

// asks checks that someone may ask for an employee's time off: for their own, or for that of
// people whose time off they may change.
func (s *Service) asks(r *http.Request, v *access.Viewer, text string) (id int64, own bool, err error) {
	if id, err = s.find(r, v, text, access.View); err != nil {
		return 0, false, err
	}
	own = id == v.Employee
	if !own && v.Field(id, fields.TimeOff) < access.Edit {
		return 0, false, httpapi.Fail(http.StatusForbidden, "You don't have permission to ask for this employee's time off.")
	}
	return id, own, nil
}

// replaced finds the request that a new one takes the place of, and what the plan leaves out.
func (s *Service) replaced(ctx context.Context, db approvals.DB, v *access.Viewer, p *plan, id int64) (*Request, error) {
	all, err := loadRequests(ctx, db, "WHERE q.id = $1 AND q.employee_id = $2", id, p.Employee)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, httpapi.Invalid(map[string]string{"previousRequest": "This employee has no request with this id."})
	}
	old := all[0]
	if old.State != requested && old.State != approved {
		return nil, httpapi.Fail(http.StatusConflict, "This request can't change anymore.")
	}
	if !canChange(v, old) {
		return nil, httpapi.Fail(http.StatusForbidden, "You don't have permission to change this request.")
	}
	var waits bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM time_off_requests WHERE replaces = $1 AND state = 'requested')", id).Scan(&waits); err != nil {
		return nil, err
	}
	if waits {
		return nil, httpapi.Fail(http.StatusConflict, "A change of this request is already waiting. Change or cancel that one.")
	}
	p.Skip = append(p.Skip, old.ID)
	if old.Replaces != nil {
		p.Skip = append(p.Skip, *old.Replaces)
	}
	return old, nil
}

func setState(ctx context.Context, tx pgx.Tx, id int64, state, user string) error {
	_, err := tx.Exec(ctx, "UPDATE time_off_requests SET state = $2, changed_by = $3, changed_at = now() WHERE id = $1", id, state, user)
	return err
}

// take writes the entries of an approved request.
func (s *Service) take(ctx context.Context, tx pgx.Tx, request int64, user string) error {
	_, err := tx.Exec(ctx, `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by, request_id)
		SELECT q.employee_id, q.type_id, d.day, 'used', -d.amount, $2, q.id FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
		WHERE q.id = $1 AND NOT d.covered ORDER BY d.day`, request, user)
	return err
}

// giveBack writes entries that undo those of take. Days that an opening balance had taken come back
// today: on their own days, a cut since then could take them again. Those that no balance had taken don't.
func (s *Service) giveBack(ctx context.Context, tx pgx.Tx, request int64, user string) error {
	_, err := tx.Exec(ctx, `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by, request_id)
		SELECT q.employee_id, q.type_id, CASE WHEN d.covered THEN $3::text::date ELSE d.day END, CASE WHEN d.covered THEN 'returned' ELSE 'used' END, sum(d.amount), $2, q.id
		FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id WHERE q.id = $1 AND (NOT d.covered OR d.comes_back) GROUP BY q.id, 3, 4 ORDER BY 3`, request, user, s.today())
	return err
}

// becomeApproved takes the days of a request that is approved now. What it replaces ends.
func (s *Service) becomeApproved(ctx context.Context, tx pgx.Tx, id int64, replaces *int64, user string) error {
	if replaces != nil {
		var state string
		err := tx.QueryRow(ctx, "SELECT state FROM time_off_requests WHERE id = $1", *replaces).Scan(&state)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if state == approved {
			if err := errors.Join(s.giveBack(ctx, tx, *replaces, user), setState(ctx, tx, *replaces, superceded, user)); err != nil {
				return err
			}
		}
	}
	if err := s.take(ctx, tx, id, user); err != nil {
		return err
	}
	if replaces != nil {
		return s.settleFor(ctx, tx, id, *replaces)
	}
	return s.settleFor(ctx, tx, id)
}

// settleFor settles the categories of requests whose entries just changed, because some of
// the days can be before the last cut.
func (s *Service) settleFor(ctx context.Context, tx pgx.Tx, requests ...int64) error {
	rows, err := tx.Query(ctx, "SELECT DISTINCT employee_id, type_id FROM time_off_requests WHERE id = ANY($1) ORDER BY 1, 2", requests)
	if err != nil {
		return err
	}
	type pair struct{ Employee, Type int64 }
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pair])
	if err != nil {
		return err
	}
	for _, one := range all {
		if err := s.settle(ctx, tx, one.Employee, one.Type); err != nil {
			return err
		}
	}
	return nil
}

// cleanNote checks a note. The text says what is wrong with it.
func cleanNote(note *string) string {
	*note = strings.TrimSpace(*note)
	if len([]rune(*note)) > 1000 || strings.ContainsFunc(*note, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t' }) {
		return "It must be text of at most 1000 characters."
	}
	return ""
}

// readID reads an id that is a number or text in JSON.
func readID(value any) (int64, bool) {
	text, ok := httpapi.Text(value)
	if !ok || text == nil {
		return 0, false
	}
	return httpapi.ParseID(*text)
}

// ask makes a request, or records one as already decided.
func (s *Service) ask(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, own, err := s.asks(r, v, r.PathValue("employeeId"))
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Status   string       `json:"status"`
		Start    string       `json:"start"`
		End      string       `json:"end"`
		Type     any          `json:"timeOffTypeId"`
		Amount   *json.Number `json:"amount"`
		Previous any          `json:"previousRequest"`
		Notes    []struct {
			From string `json:"from"`
			Note string `json:"note"`
		} `json:"notes"`
		Dates []struct {
			Day    string      `json:"ymd"`
			Amount json.Number `json:"amount"`
		} `json:"dates"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	wrongDates(body.Start, body.End, wrong)
	want := wanted{Start: body.Start, End: body.End}
	state := body.Status
	if state == "declined" {
		state = denied
	}
	if !slices.Contains([]string{requested, approved, denied}, state) {
		wrong["status"] = "It must be requested, approved, denied or declined."
	}
	var ok bool
	if want.Type, ok = readID(body.Type); !ok {
		wrong["timeOffTypeId"] = "It must be the id of a time off type."
	}
	var previous int64
	if body.Previous != nil {
		if previous, ok = readID(body.Previous); !ok {
			wrong["previousRequest"] = "It must be the id of a request."
		} else if state == denied {
			wrong["previousRequest"] = "What is denied can't replace a request."
		}
	}
	notes := map[string][]string{}
	for _, note := range body.Notes {
		if note.From == "" {
			note.From = "employee"
		}
		if note.From != "employee" && note.From != "manager" {
			wrong["notes"] = "Each must be from employee or manager."
		} else if note.From == "manager" && own {
			wrong["notes"] = "A note about your own time off is from employee."
		}
		notes[note.From] = append(notes[note.From], note.Note)
	}
	note, answer := strings.Join(notes["employee"], "\n"), strings.Join(notes["manager"], "\n")
	for _, text := range []*string{&note, &answer} {
		if message := cleanNote(text); message != "" {
			wrong["notes"] = message
		}
	}
	// BambooHR ignores the amount if there are dates.
	if len(body.Dates) > 0 {
		want.Days = map[string]Amount{}
		for _, day := range body.Dates {
			amount, ok := ParseAmount(day.Amount.String())
			if _, twice := want.Days[day.Day]; !ok || twice || !fields.ValidDate(day.Day) {
				wrong["dates"] = "Each day must be there once, with a number of at most 4 decimals."
			}
			want.Days[day.Day] = amount
		}
	} else if body.Amount != nil {
		amount, ok := ParseAmount(body.Amount.String())
		if !ok {
			wrong["amount"] = "It must be a number below 100000 with at most 4 decimals."
		}
		want.Total = &amount
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	if own && state != requested {
		return httpapi.Fail(http.StatusForbidden, "Nobody can approve or deny their own time off.")
	}
	p, err := s.plan(ctx, v, id, want)
	if err != nil {
		return err
	}
	var made int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(ctx, tx, id); err != nil {
			return err
		}
		var replaces *int64
		var replacedApproval *int64
		if previous != 0 {
			old, err := s.replaced(ctx, tx, v, p, previous)
			if err != nil {
				return err
			}
			replaces = &old.ID
			if old.State == requested {
				if old.Replaces != nil {
					replaces = old.Replaces
				}
				replacedApproval = old.Approval
				if err := s.end(ctx, tx, old, superceded, v.User.ID); err != nil {
					return err
				}
			}
		}
		o, err := s.look(ctx, tx, p)
		if err != nil {
			return err
		}
		// What is denied takes nothing.
		if state != denied || o.Problem == noPolicy || o.Problem == nothing {
			if err := o.err(); err != nil {
				return err
			}
		}
		var approval *int64
		if state == requested {
			started, err := approvals.Start(ctx, tx, "timeOff", id, v.User.ID)
			if err != nil {
				return err
			}
			approval = &started
		}
		if err := tx.QueryRow(ctx, `INSERT INTO time_off_requests (employee_id, type_id, approval_id, replaces, state, starts, ends, note, answer, created_by, changed_by)
			VALUES ($1, $2, $3, $4, $5, $6::text::date, $7::text::date, $8, $9, $10, $10) RETURNING id`,
			id, p.Type, approval, replaces, state, want.Start, want.End, note, answer, v.User.ID).Scan(&made); err != nil {
			return err
		}
		days, costs := []string{}, []string{}
		for _, cost := range p.Costs {
			days, costs = append(days, cost.Day), append(costs, cost.Amount.String())
		}
		if _, err := tx.Exec(ctx, "INSERT INTO time_off_request_days SELECT $1, d::date, a::numeric FROM unnest($2::text[], $3::text[]) x(d, a)", made, days, costs); err != nil {
			return err
		}
		if approval != nil {
			if replacedApproval != nil {
				if err := notifications.OnReplaced(ctx, tx, *replacedApproval, *approval, "timeOff", made, "/approvals", v.Today); err != nil {
					return err
				}
			} else if err := notifications.OnApprovalStarted(ctx, tx, *approval, "timeOff", made, "/approvals", v.Today); err != nil {
				return err
			}
		} else if replacedApproval != nil {
			if err := notifications.OnApprovalCancelled(ctx, tx, *replacedApproval); err != nil {
				return err
			}
		}
		if state == approved {
			return s.becomeApproved(ctx, tx, made, replaces, v.User.ID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.created(w, r, v, made)
}

// end stops a request that waits, with its approval.
func (s *Service) end(ctx context.Context, tx pgx.Tx, q *Request, state, user string) error {
	if q.Approval != nil {
		if err := approvals.Cancel(ctx, tx, *q.Approval); err != nil {
			return err
		}
		if state != superceded {
			if err := notifications.OnApprovalCancelled(ctx, tx, *q.Approval); err != nil {
				return err
			}
		}
	}
	return setState(ctx, tx, q.ID, state, user)
}

// created answers with a new request.
func (s *Service) created(w http.ResponseWriter, r *http.Request, v *access.Viewer, id int64) error {
	all, err := loadRequests(r.Context(), s.DB, "WHERE q.id = $1", id)
	if err != nil {
		return err
	}
	q := all[0]
	deciders, err := s.deciders(r.Context(), v, all)
	if err != nil {
		return err
	}
	out := s.compatible(v, q, deciders[q.ID])
	out["id"], out["employeeId"] = q.ID, q.Employee
	out["type"] = map[string]any{"id": q.Type, "name": q.TypeName}
	status := out["status"].(map[string]any)
	status["lastChangedByUserId"] = q.ChangedBy
	approvers := []map[string]any{}
	for _, d := range deciders[q.ID] {
		approvers = append(approvers, map[string]any{"userId": d.Number, "displayName": d.Name, "employeeId": d.Employee, "photoUrl": nil})
	}
	// Each step has a list of its own. Only the present one is told.
	steps := [][]map[string]any{}
	if len(approvers) > 0 {
		steps = append(steps, approvers)
	}
	out["approvers"], out["comments"], out["overlappingRequests"] = steps, []any{}, []any{}
	out["policyType"], out["usedYearToDate"], out["balanceOnDateOfRequest"] = "", nil, nil
	balances, err := s.Balances(r.Context(), q.Employee, q.End)
	if err != nil {
		return err
	}
	for _, b := range balances {
		if b.Type == q.Type && b.Policy != nil {
			out["policyType"], out["usedYearToDate"] = *b.Kind, json.Number(b.Used.fixed(4))
			if *b.Kind != "discretionary" {
				out["balanceOnDateOfRequest"] = json.Number(b.Amount.fixed(4))
			}
		}
	}
	w.Header().Set("Location", "/api/v1/time_off/requests/"+strconv.FormatInt(id, 10))
	httpapi.JSON(w, http.StatusCreated, out)
	return nil
}

// decider is someone that a request waits for.
type decider struct {
	User     string
	Number   int64
	Name     string
	Employee int64 // 0 for an account of nobody who works here
}

// deciders finds who the requests wait for, by the id of the request.
func (s *Service) deciders(ctx context.Context, v *access.Viewer, all []*Request) (map[int64][]decider, error) {
	found := map[int64][]decider{}
	byApproval := map[int64]int64{}
	var ids []int64
	for _, q := range all {
		if q.State == requested && q.Approval != nil {
			byApproval[*q.Approval] = q.ID
			ids = append(ids, *q.Approval)
		}
	}
	if len(ids) == 0 {
		return found, nil
	}
	people, err := approvals.LoadPeople(ctx, s.DB, v.Today)
	if err != nil {
		return nil, err
	}
	waiting, err := approvals.Load(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, "SELECT replace(u.id::text, '-', ''), u.number, u.name, coalesce(e.id, 0) FROM users u LEFT JOIN employees e ON e.user_id = u.id")
	if err != nil {
		return nil, err
	}
	users := map[string]decider{}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[decider])
	if err != nil {
		return nil, err
	}
	for _, one := range list {
		users[one.User] = one
	}
	for _, a := range waiting {
		for _, user := range people.Deciders(a) {
			found[byApproval[a.ID]] = append(found[byApproval[a.ID]], users[user])
		}
	}
	return found, nil
}

// compatible is a request as BambooHR's API lists it. waiting are those who can decide now.
func (s *Service) compatible(v *access.Viewer, q *Request, waiting []decider) map[string]any {
	zone := s.Company.Time().Location()
	dates := map[string]json.Number{}
	for _, day := range q.Days {
		dates[day.Day] = json.Number(day.Amount.String())
	}
	notes := map[string]string{}
	if q.Note != "" {
		notes["employee"] = q.Note
	}
	if q.Answer != "" {
		notes["manager"] = q.Answer
	}
	var by *string
	if q.ChangedBy != nil {
		text := strconv.FormatInt(*q.ChangedBy, 10)
		by = &text
	}
	change := canChange(v, q)
	decide := waitsFor(v, waiting)
	return map[string]any{
		"id": strconv.FormatInt(q.ID, 10), "employeeId": strconv.FormatInt(q.Employee, 10), "name": q.Name, "start": q.Start, "end": q.End,
		"created": q.Created.In(zone).Format(time.DateOnly), "updated": q.Changed.UTC().Format(time.RFC3339),
		"status":  map[string]any{"status": q.State, "lastChanged": q.Changed.In(zone).Format(time.DateOnly), "lastChangedByUserId": by},
		"type":    map[string]any{"id": strconv.FormatInt(q.Type, 10), "name": q.TypeName, "icon": ""},
		"amount":  map[string]any{"unit": q.Units, "amount": json.Number(q.Total().String())},
		"actions": map[string]bool{"view": true, "edit": change, "cancel": change, "approve": decide, "deny": decide, "bypass": false},
		"dates":   dates, "notes": notes,
	}
}

// preview says what a request would cost before someone sends it.
func (s *Service) preview(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	id, _, err := s.asks(r, v, r.PathValue("id"))
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Type  string `json:"typeId"`
		Start string `json:"start"`
		End   string `json:"end"`
		Days  []struct {
			Date   string `json:"date"`
			Amount string `json:"amount"`
		} `json:"days"`
		Replaces *string `json:"replaces"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	wrongDates(body.Start, body.End, wrong)
	want := wanted{Start: body.Start, End: body.End}
	want.Type, _ = httpapi.ParseID(body.Type)
	if body.Days != nil {
		want.Days = map[string]Amount{}
		for _, day := range body.Days {
			var ok bool
			if want.Days[day.Date], ok = ParseAmount(day.Amount); !ok {
				wrong["days"] = "Each day needs a number with at most 4 decimals."
			}
		}
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	p, err := s.plan(ctx, v, id, want)
	if err != nil {
		return err
	}
	p.Looking = true
	var o *outcome
	if err := pgx.BeginTxFunc(ctx, s.DB, snapshot, func(tx pgx.Tx) error {
		if body.Replaces != nil {
			old, _ := httpapi.ParseID(*body.Replaces)
			if _, err := s.replaced(ctx, tx, v, p, old); err != nil {
				return err
			}
		}
		o, err = s.look(ctx, tx, p)
		return err
	}); err != nil {
		return err
	}
	type day struct {
		Date    string  `json:"date"`
		Full    string  `json:"full"`
		Amount  string  `json:"amount"`
		Holiday *string `json:"holiday"`
	}
	days, most, costs := []day{}, map[string]Amount{}, map[string]Amount{}
	var total Amount
	for _, cost := range full(p.Days, p.Units) {
		most[cost.Day] = cost.Amount
	}
	for _, cost := range p.Costs {
		costs[cost.Day] = cost.Amount
		total += cost.Amount
	}
	for _, one := range p.Days {
		if most[one.Date] > 0 || one.Holiday != nil {
			days = append(days, day{one.Date, most[one.Date].String(), costs[one.Date].String(), one.Holiday})
		}
	}
	out := struct {
		Units   string  `json:"units"`
		Days    []day   `json:"days"`
		Total   string  `json:"total"`
		Before  *string `json:"before"`
		After   *string `json:"after"`
		Below   string  `json:"below"`
		Problem *string `json:"problem"`
		Day     *string `json:"problemDay"`
	}{Units: p.Units, Days: days, Total: total.String(), Below: o.Below.String()}
	if o.Limited {
		before, after := o.Before.String(), o.After.String()
		out.Before, out.After = &before, &after
	}
	if o.Problem != "" {
		out.Problem = &o.Problem
	}
	if o.Day != "" {
		out.Day = &o.Day
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}
