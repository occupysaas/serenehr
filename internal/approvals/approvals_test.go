package approvals

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

// shop is a company: Rosa leads Mei, who leads Noa and Jonas. Ada and Omar are
// administrators, and Omar isn't an employee.
type shop struct {
	t       *testing.T
	db      *pgxpool.Pool
	account map[string]string
	id      map[string]int64
}

const today = "2026-06-15"

func newShop(t *testing.T) *shop {
	t.Parallel()
	s := &shop{t: t, db: storetest.New(t), account: map[string]string{}, id: map[string]int64{}}
	for _, one := range []struct{ name, manager string }{{"rosa", ""}, {"mei", "rosa"}, {"noa", "mei"}, {"jonas", "mei"}, {"ada", "rosa"}, {"omar", "-"}} {
		var account string
		s.scan(&account, "INSERT INTO users (email, name, administrator) VALUES ($1 || '@example.com', $1, $1 IN ('ada', 'omar')) RETURNING replace(id::text, '-', '')", one.name)
		s.account[one.name] = account
		if one.manager == "-" {
			continue
		}
		var id int64
		s.scan(&id, "INSERT INTO employees (first_name, last_name, user_id) VALUES ($1, 'Example', $2) RETURNING id", one.name, account)
		s.id[one.name] = id
		s.exec("INSERT INTO job_rows (employee_id, starts, manager_id) VALUES ($1, '2020-01-01', $2)", id, null(s.id[one.manager]))
	}
	return s
}

func null(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func (s *shop) scan(into any, sql string, args ...any) {
	s.t.Helper()
	if err := s.db.QueryRow(s.t.Context(), sql, args...).Scan(into); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Exec(s.t.Context(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) person(name string) Approver {
	var number string
	s.scan(&number, "SELECT number::text FROM users WHERE id = $1", s.account[name])
	return Approver{"person", number}
}

func (s *shop) role(names ...string) Approver {
	var id string
	s.scan(&id, "INSERT INTO roles (name) VALUES ($1) RETURNING id::text", strings.Join(names, " "))
	for _, name := range names {
		s.exec("INSERT INTO role_members (role_id, user_id) VALUES ($1::bigint, $2)", id, s.account[name])
	}
	return Approver{"role", id}
}

func (s *shop) rule(steps ...Step) {
	data, _ := json.Marshal(steps)
	s.exec("UPDATE approval_rules SET steps = $1 WHERE kind = 'timeOff'", data)
}

func (s *shop) in(do func(pgx.Tx) error) error {
	return pgx.BeginFunc(s.t.Context(), s.db, do)
}

// ask makes a request about someone, by themselves or by another person.
func (s *shop) ask(about string, by ...string) (id int64) {
	s.t.Helper()
	if err := s.in(func(tx pgx.Tx) (err error) {
		id, err = Start(s.t.Context(), tx, "timeOff", s.id[about], s.account[append(by, about)[0]])
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *shop) people() *People {
	s.t.Helper()
	p, err := LoadPeople(s.t.Context(), s.db, today)
	if err != nil {
		s.t.Fatal(err)
	}
	return p
}

// waits checks for whom a request waits, by every way there is.
func (s *shop) waits(id int64, want string) {
	s.t.Helper()
	p := s.people()
	var waiting, deciders []string
	for name, account := range s.account {
		all, err := Waiting(s.t.Context(), s.db, p, "timeOff", account)
		if err != nil {
			s.t.Fatal(err)
		}
		for _, r := range all {
			if r.ID != id {
				continue
			}
			waiting = append(waiting, name)
			if slices.Contains(p.Deciders(r), account) {
				deciders = append(deciders, name)
			}
		}
	}
	slices.Sort(waiting)
	slices.Sort(deciders)
	if got := strings.Join(waiting, " "); got != want || strings.Join(deciders, " ") != want {
		s.t.Errorf("it waits for %q and %q, want %q", got, deciders, want)
	}
}

func (s *shop) decide(id int64, name string, approve bool, want State, wantErr error) {
	s.t.Helper()
	p := s.people()
	var state State
	err := s.in(func(tx pgx.Tx) (err error) {
		state, err = Decide(s.t.Context(), tx, p, id, s.account[name], approve, "")
		return err
	})
	if !errors.Is(err, wantErr) || state != want {
		s.t.Errorf("%s: %q, %v; want %q, %v", name, state, err, want, wantErr)
	}
}

var manager = Step{Approvers: []Approver{{Kind: "manager"}}}

func TestSteps(t *testing.T) {
	s := newShop(t)
	id := s.ask("noa")
	s.waits(id, "mei")
	for _, other := range []string{"noa", "jonas", "rosa", "ada"} {
		s.decide(id, other, true, "", ErrNotYours)
	}
	s.decide(id, "mei", true, Approved, nil)
	s.waits(id, "")
	s.decide(id, "mei", false, "", ErrDone)

	// One after the other. A request keeps the rule that it started with.
	s.rule(manager, Step{Approvers: []Approver{{Kind: "managersManager"}, s.person("jonas")}})
	id = s.ask("noa")
	s.rule(manager)
	s.decide(id, "rosa", true, "", ErrNotYours)
	s.decide(id, "mei", true, Pending, nil)
	s.waits(id, "jonas rosa")
	s.decide(id, "mei", true, "", ErrNotYours)
	s.decide(id, "jonas", true, Approved, nil)

	// All of them. One member is enough for a role, and one person can be several approvers.
	s.rule(Step{All: true, Approvers: []Approver{{Kind: "manager"}, s.role("mei", "ada", "noa"), s.person("rosa")}})
	id = s.ask("noa")
	s.waits(id, "ada mei rosa")
	s.decide(id, "ada", true, Pending, nil)
	s.waits(id, "mei rosa")
	s.decide(id, "ada", true, "", ErrNotYours)
	s.decide(id, "mei", true, Pending, nil)
	s.decide(id, "rosa", true, Approved, nil)
	id = s.ask("noa")
	s.decide(id, "mei", true, Pending, nil)
	s.waits(id, "rosa")
	s.decide(id, "rosa", false, Refused, nil)

	id = s.ask("noa")
	for _, want := range []error{nil, ErrDone} {
		if err := s.in(func(tx pgx.Tx) error { return Cancel(t.Context(), tx, id) }); !errors.Is(err, want) {
			t.Errorf("cancel: %v, want %v", err, want)
		}
	}
	s.waits(id, "")
}

func TestNobodyApprovesTheirOwn(t *testing.T) {
	s := newShop(t)
	// Rosa has no manager, so it is up to the administrators. Ada isn't one for herself.
	s.waits(s.ask("rosa"), "ada omar")
	s.rule(Step{Approvers: []Approver{s.person("ada")}})
	own := s.ask("ada")
	s.waits(own, "omar")
	s.decide(own, "ada", true, "", ErrNotYours)
	s.rule(Step{Approvers: []Approver{s.role("noa", "jonas")}})
	s.waits(s.ask("noa"), "jonas")
	// Neither does whoever asks for someone else.
	s.rule(manager)
	s.waits(s.ask("noa", "mei"), "ada omar")

	// The only administrator who could is the one who asks: nobody can.
	s.exec("UPDATE users SET active = false WHERE name = 'omar'")
	s.rule(Step{Approvers: []Approver{s.person("omar")}})
	s.waits(s.ask("ada"), "")
}

func TestWhoIsThere(t *testing.T) {
	s := newShop(t)
	id := s.ask("noa")
	away := func(name, standIn, starts, ends string) {
		t.Helper()
		s.exec("DELETE FROM stand_ins")
		s.exec("INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1, $2, $3, $4)", s.id[name], s.id[standIn], starts, ends)
	}
	away("mei", "jonas", today, today)
	s.waits(id, "jonas mei")
	away("mei", "jonas", "2026-06-16", "2026-06-20")
	s.waits(id, "mei")
	away("mei", "jonas", "2026-06-01", "2026-06-14")
	s.waits(id, "mei")
	// The stand-in is who asks: the administrators can too.
	away("mei", "noa", "2026-06-01", "2026-06-30")
	s.waits(id, "ada mei omar")
	// A stand-in's own stand-in doesn't count.
	away("mei", "rosa", "2026-06-01", "2026-06-30")
	s.exec("INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1, $2, $3, $3)", s.id["rosa"], s.id["jonas"], today)
	s.waits(id, "mei rosa")
	s.exec("DELETE FROM stand_ins")

	// A new manager counts at once, and one who doesn't work here anymore doesn't.
	s.exec("INSERT INTO job_rows (employee_id, starts, manager_id) VALUES ($1, $2, $3)", s.id["noa"], today, s.id["rosa"])
	s.waits(id, "rosa")
	s.exec(`INSERT INTO status_rows (employee_id, starts, status_id) SELECT $1, $2, id FROM list_options WHERE list = 'employmentHistoryStatus' AND ends LIMIT 1`, s.id["rosa"], today)
	s.waits(id, "ada omar")
}

func TestOneAnswerAtATime(t *testing.T) {
	s := newShop(t)
	s.rule(Step{All: true, Approvers: []Approver{s.person("mei"), s.person("rosa")}})
	id := s.ask("noa")
	p := s.people()
	states := make(chan State, 2)
	for _, name := range []string{"mei", "rosa"} {
		go func() {
			var state State
			if err := s.in(func(tx pgx.Tx) (err error) {
				state, err = Decide(t.Context(), tx, p, id, s.account[name], true, "")
				return err
			}); err != nil {
				t.Error(err)
			}
			states <- state
		}()
	}
	if a, b := <-states, <-states; a == b {
		t.Errorf("both answers led to %q", a)
	}
}
