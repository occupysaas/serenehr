// Package approvals says who has to approve a request, and takes their answers. What is
// asked for belongs to the package of its kind, such as time off.
package approvals

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Kinds are the kinds of requests. Each has a rule in the table approval_rules.
var Kinds = []string{"timeOff", "details"}

// Step is a part of a rule. The next one starts when this is approved.
type Step struct {
	// All says that every approver is needed. Otherwise the first answer counts.
	All       bool       `json:"all"`
	Approvers []Approver `json:"approvers"`
}

// Approver is who has to answer: the manager, the managersManager, a person or a role.
type Approver struct {
	Kind string `json:"kind"`
	// ID is the number of the account or the id of the role. One member speaks for a role.
	ID string `json:"id"`
}

// State is how far a request is.
type State string

// The states. Only a pending one can change.
const (
	Pending   State = "pending"
	Approved  State = "approved"
	Refused   State = "refused"
	Cancelled State = "cancelled"
)

// The answers to a decision that can't be made.
var (
	ErrDone     = httpapi.Fail(http.StatusConflict, "This request was already decided or cancelled.")
	ErrNotYours = httpapi.Fail(http.StatusForbidden, "This request isn't waiting for you.")
)

// DB is a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// People knows who can decide today. Load it for each request, so that a new manager or an
// absence counts at once, also for what is already waiting.
type People struct {
	administrators []string
	usable         map[string]bool   // accounts that may sign in, of people who work here if they are employees
	account        map[int64]string  // of an employee
	employee       map[string]int64  // of an account
	numbers        map[string]string // accounts by number
	manager        map[int64]int64
	members        map[string][]string // accounts by role
	standIn        map[int64]int64     // for whoever is away today
}

// accountID reads the id of an account as auth.User has it: without dashes.
func accountID(column string) string { return "replace(" + column + "::text, '-', '')" }

// LoadPeople reads them. today is the company's day.
func LoadPeople(ctx context.Context, db DB, today string) (*People, error) {
	p := &People{usable: map[string]bool{}, account: map[int64]string{}, employee: map[string]int64{}, numbers: map[string]string{},
		manager: map[int64]int64{}, members: map[string][]string{}, standIn: map[int64]int64{}}
	var user, number, role string
	var employee, other int64
	var usable, administrator bool
	each := func(sql string, into []any, add func(), args ...any) error {
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		_, err = pgx.ForEachRow(rows, into, func() error { add(); return nil })
		return err
	}
	return p, errors.Join(
		each("SELECT "+accountID("id")+", number::text, active, administrator FROM users ORDER BY number", []any{&user, &number, &usable, &administrator}, func() {
			p.usable[user], p.numbers[number] = usable, user
			if administrator {
				p.administrators = append(p.administrators, user)
			}
		}),
		each("SELECT e.id, "+accountID("e.user_id")+", "+fields.Find("status").Select()+" = 'Active' FROM "+fields.From+" WHERE e.user_id IS NOT NULL", []any{&employee, &user, &usable}, func() {
			p.account[employee], p.employee[user] = user, employee
			p.usable[user] = p.usable[user] && usable
		}, today),
		each(`SELECT DISTINCT ON (employee_id) employee_id, coalesce(manager_id, 0) FROM job_rows WHERE starts <= $1::date
			ORDER BY employee_id, starts DESC, id DESC`, []any{&employee, &other}, func() { p.manager[employee] = other }, today),
		each("SELECT role_id::text, "+accountID("user_id")+" FROM role_members", []any{&role, &user}, func() { p.members[role] = append(p.members[role], user) }),
		each("SELECT employee_id, stand_in_id FROM stand_ins WHERE $1::date BETWEEN starts AND ends", []any{&employee, &other}, func() { p.standIn[employee] = other }, today),
	)
}

// deciders are the accounts that can answer for an approver of a request about an employee.
// Nobody decides on what they asked for or on what is about them. If that leaves nobody who
// is here, the administrators can, so that a request doesn't wait for ever.
func (p *People) deciders(a Approver, about int64, askedBy string) []string {
	var named []string
	switch a.Kind {
	case "manager":
		named = []string{p.account[p.manager[about]]}
	case "managersManager":
		named = []string{p.account[p.manager[p.manager[about]]]}
	case "person":
		named = []string{p.numbers[a.ID]}
	case "role":
		named = p.members[a.ID]
	}
	var all []string
	here := false
	add := func(user string, isHere bool) {
		if user == "" || !p.usable[user] || user == askedBy || p.employee[user] == about {
			return
		}
		here = here || isHere
		if !slices.Contains(all, user) {
			all = append(all, user)
		}
	}
	for _, user := range named {
		if !p.usable[user] {
			continue
		}
		standIn, away := p.standIn[p.employee[user]]
		add(user, !away)
		// Whoever stands in has no stand-in of their own here: it would be hard to see who
		// decides in the end.
		add(p.account[standIn], true)
	}
	if !here {
		for _, user := range p.administrators {
			add(user, true)
		}
	}
	return all
}

// Request is one on its way.
type Request struct {
	ID       int64
	Kind     string
	Employee int64
	AskedBy  string
	Steps    []Step
	Step     int
	State    State
	approved []int // approvers of this step who said yes
}

const request = `SELECT a.id, a.kind, a.employee_id, coalesce(replace(a.asked_by::text, '-', ''), ''), a.steps, a.step, a.state,
	ARRAY(SELECT DISTINCT unnest(d.slots) FROM approval_decisions d WHERE d.approval_id = a.id AND d.step = a.step) FROM approvals a `

func scan(row pgx.CollectableRow) (*Request, error) {
	r := &Request{}
	return r, row.Scan(&r.ID, &r.Kind, &r.Employee, &r.AskedBy, &r.Steps, &r.Step, &r.State, &r.approved)
}

// slots are the approvers of the present step that a person can answer for now.
func (p *People) slots(r *Request, user string) []int {
	var all []int
	if r.State != Pending {
		return nil
	}
	for i, a := range r.Steps[r.Step].Approvers {
		if !slices.Contains(r.approved, i) && slices.Contains(p.deciders(a, r.Employee, r.AskedBy), user) {
			all = append(all, i)
		}
	}
	return all
}

// CanDecide says whether a request waits for a person.
func (p *People) CanDecide(r *Request, user string) bool { return len(p.slots(r, user)) > 0 }

// Deciders are the accounts that a request waits for.
func (p *People) Deciders(r *Request) []string {
	var all []string
	if r.State != Pending {
		return nil
	}
	for i, a := range r.Steps[r.Step].Approvers {
		if slices.Contains(r.approved, i) {
			continue
		}
		for _, user := range p.deciders(a, r.Employee, r.AskedBy) {
			if !slices.Contains(all, user) {
				all = append(all, user)
			}
		}
	}
	return all
}

// Waiting lists the requests of a kind that wait for a person, oldest first. Without a kind it
// is all of them.
func Waiting(ctx context.Context, db DB, p *People, kind, user string) ([]*Request, error) {
	rows, err := db.Query(ctx, request+"WHERE $1 IN (a.kind, '') AND a.state = 'pending' ORDER BY a.id", kind)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, scan)
	return slices.DeleteFunc(all, func(r *Request) bool { return !p.CanDecide(r, user) }), err
}

// Load reads requests by their ids.
func Load(ctx context.Context, db DB, ids []int64) ([]*Request, error) {
	rows, err := db.Query(ctx, request+"WHERE a.id = ANY($1) ORDER BY a.id", ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// Start makes a request about an employee, with the present rule of its kind.
func Start(ctx context.Context, tx pgx.Tx, kind string, employee int64, askedBy string) (id int64, err error) {
	err = tx.QueryRow(ctx, "INSERT INTO approvals (kind, employee_id, asked_by, steps) SELECT kind, $2, $3, steps FROM approval_rules WHERE kind = $1 RETURNING id",
		kind, employee, askedBy).Scan(&id)
	return id, err
}

// lock reads a request that is still pending, and keeps others from changing it.
func lock(ctx context.Context, tx pgx.Tx, id int64) (*Request, error) {
	// Only a second statement sees the decisions of whoever had the lock before.
	if _, err := tx.Exec(ctx, "SELECT FROM approvals WHERE id = $1 FOR UPDATE", id); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, request+"WHERE a.id = $1", id)
	if err != nil {
		return nil, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scan)
	if err == nil && r.State != Pending {
		return nil, ErrDone
	}
	return r, err
}

// Decide takes a person's answer, for every approver of the step that they can answer for.
// One refusal ends the request. The caller does what the new state means, in the same tx.
func Decide(ctx context.Context, tx pgx.Tx, p *People, id int64, user string, approve bool, note string) (State, error) {
	r, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	slots := p.slots(r, user)
	if len(slots) == 0 {
		return "", ErrNotYours
	}
	if _, err := tx.Exec(ctx, "INSERT INTO approval_decisions (approval_id, step, slots, user_id, approved, note) VALUES ($1, $2, $3, $4, $5, $6)",
		id, r.Step, slots, user, approve, note); err != nil {
		return "", err
	}
	step := r.Steps[r.Step]
	switch {
	case !approve:
		r.State = Refused
	case step.All && len(r.approved)+len(slots) < len(step.Approvers):
		return Pending, nil
	case r.Step+1 == len(r.Steps):
		r.State = Approved
	default:
		r.Step++
	}
	_, err = tx.Exec(ctx, "UPDATE approvals SET step = $2, state = $3 WHERE id = $1", id, r.Step, r.State)
	return r.State, err
}

// Cancel ends a request that nobody decided on yet. The caller checks who may.
func Cancel(ctx context.Context, tx pgx.Tx, id int64) error {
	if _, err := lock(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE approvals SET state = 'cancelled' WHERE id = $1", id)
	return err
}
