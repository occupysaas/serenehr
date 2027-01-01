package timeoff

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

// house is a company with one person, on a day that a test chooses.
type house struct {
	*Service
	t      *testing.T
	day    string
	person int64
	kind   int64
	user   string
}

func newHouse(t *testing.T, day, hired string) *house {
	t.Helper()
	h := &house{t: t, day: day}
	h.Service = &Service{DB: storetest.New(t), Company: &company.Company{Now: func() time.Time {
		now, err := time.Parse(time.RFC3339, h.day+"T12:00:00Z")
		if err != nil {
			t.Error(err)
		}
		return now
	}}}
	h.scan(&h.person, "INSERT INTO employees (first_name, last_name, hire_date) VALUES ('Noor', 'Haddad', nullif($1, '')::date) RETURNING id", hired)
	h.scan(&h.user, "INSERT INTO users (email, name) VALUES ('ada@example.com', 'Ada Bello') RETURNING id::text")
	h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
		h.kind, err = h.AddType(ctx, tx, "Vacation", "days", false)
		return err
	})
	return h
}

func (h *house) scan(into any, sql string, args ...any) {
	h.t.Helper()
	if err := h.DB.QueryRow(h.t.Context(), sql, args...).Scan(into); err != nil {
		h.t.Fatal(err)
	}
}

func (h *house) do(what func(ctx context.Context, tx pgx.Tx) error) {
	h.t.Helper()
	if err := pgx.BeginFunc(h.t.Context(), h.DB, func(tx pgx.Tx) error {
		if err := h.Lock(h.t.Context(), tx, h.person); err != nil {
			return err
		}
		return what(h.t.Context(), tx)
	}); err != nil {
		h.t.Fatal(err)
	}
}

// policy adds one that accrues.
func (h *house) policy(s Schedule) (id int64) {
	h.t.Helper()
	h.scan(&id, "INSERT INTO time_off_policies (type_id, name, kind) VALUES ($1, 'Full-time', 'accruing') RETURNING id", h.kind)
	if _, err := h.DB.Exec(h.t.Context(), "INSERT INTO time_off_schedules (policy_id, schedule) VALUES ($1, $2)", id, s); err != nil {
		h.t.Fatal(err)
	}
	return id
}

// move gives a policy and matches the balance, as an import does.
func (h *house) move(policy int64, earning, theirs string) (added Amount) {
	h.t.Helper()
	h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
		if policy != 0 {
			if err := h.GiveFrom(ctx, tx, h.person, policy, earning); err != nil {
				return err
			}
		}
		added, err = h.Match(ctx, tx, h.person, h.kind, *amount(theirs), h.user)
		return err
	})
	return added
}

// has checks the balance at the end of a day, and what was used in its year.
func (h *house) has(day, balance, used string) {
	h.t.Helper()
	all, err := h.Balances(h.t.Context(), h.person, day)
	if err != nil {
		h.t.Fatal(err)
	}
	if len(all) != 1 {
		h.t.Fatalf("%s: %d balances", day, len(all))
	}
	if got := all[0].Amount.String() + " " + all[0].Used.String(); got != balance+" "+used {
		h.t.Errorf("%s: balance and used are %s, want %s %s", day, got, balance, used)
	}
}

func TestGiveFrom(t *testing.T) {
	t.Parallel()
	late := each("month", "2")
	early := with(late, func(s *Schedule) { s.Early = true })
	full := func(s Schedule) Schedule { return with(s, func(s *Schedule) { s.FullFirst = true }) }
	for name, test := range map[string]struct {
		schedule                  Schedule
		today, hired, earning     string
		march, april1, april, may string
	}{
		"on the first":               {late, "2026-03-01", "2020-01-01", "2026-03-02", "11.9355", "11.9355", "13.9355", "15.9355"},
		"in the middle":              {late, "2026-03-15", "2020-01-01", "2026-03-16", "11.0323", "11.0323", "13.0323", "15.0323"},
		"with the whole month":       {late, "2026-03-15", "2020-01-01", "2026-03-01", "12", "12", "14", "16"},
		"on the last":                {late, "2026-03-31", "2020-01-01", "2026-04-01", "10", "10", "12", "14"},
		"early, March was credited":  {early, "2026-03-15", "2020-01-01", "2026-04-01", "10", "12", "12", "14"},
		"early, from the middle":     {early, "2026-03-15", "2020-01-01", "2026-03-16", "11.0323", "13.0323", "13.0323", "15.0323"},
		"no whole first period":      {full(late), "2026-03-15", "2020-01-01", "2026-03-16", "11.0323", "11.0323", "13.0323", "15.0323"},
		"none early either":          {full(early), "2026-03-15", "2020-01-01", "2026-03-16", "11.0323", "13.0323", "13.0323", "15.0323"},
		"hired this month":           {late, "2026-03-25", "2026-03-20", "2026-03-01", "10.7742", "10.7742", "12.7742", "14.7742"},
		"hired later":                {late, "2026-03-15", "2026-04-10", "2026-03-16", "10", "10", "11.4", "13.4"},
		"hired later, with it whole": {full(late), "2026-03-15", "2026-04-10", "2026-03-16", "10", "10", "12", "14"},
		"nobody knows since when":    {late, "2026-03-15", "", "2026-03-16", "11.0323", "11.0323", "13.0323", "15.0323"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHouse(t, test.today, test.hired)
			h.move(h.policy(test.schedule), test.earning, "10")
			h.has(test.today, "10", "0")
			for range 2 { // It is the same before and after it is written.
				for day, want := range map[string]string{"2026-03-31": test.march, "2026-04-01": test.april1, "2026-04-30": test.april, "2026-05-31": test.may} {
					h.has(day, want, "0")
				}
				h.day = "2026-06-10"
				if err := h.Accrue(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	carry := with(late, func(s *Schedule) { s.Levels[0].Carry = amount("5") })
	t.Run("the day before the cut", func(t *testing.T) {
		t.Parallel()
		h := newHouse(t, "2026-12-31", "2020-01-01")
		h.move(h.policy(carry), "2027-01-01", "15")
		h.has("2026-12-31", "15", "0")
		h.has("2027-01-01", "5", "0")
		h.day = "2027-01-02"
		if err := h.Accrue(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.has("2027-01-02", "5", "0")
		h.has("2027-01-31", "7", "0")
	})
	t.Run("the day of the cut", func(t *testing.T) {
		t.Parallel()
		h := newHouse(t, "2027-01-01", "2020-01-01")
		h.move(h.policy(carry), "2027-01-01", "15")
		h.has("2027-01-01", "15", "0")
		h.has("2027-12-31", "39", "0")
		h.has("2028-01-01", "5", "0")
	})
}

func TestMatch(t *testing.T) {
	t.Parallel()
	h := newHouse(t, "2026-03-15", "2020-01-01")
	h.do(func(ctx context.Context, tx pgx.Tx) error {
		policy, err := h.AddPolicy(ctx, tx, h.kind, "By hand", "manual")
		if err != nil {
			return err
		}
		return h.GiveFrom(ctx, tx, h.person, policy, "")
	})
	for _, test := range [][2]string{{"12.5", "12.5"}, {"12.5", "0"}, {"11.25", "-1.25"}, {"-3.0001", "-14.2501"}, {"-60000", "-59996.9999"}, {"60000", "120000"}} {
		if got := h.move(0, "", test[0]).String(); got != test[1] {
			t.Errorf("to have %s, %s was added, want %s", test[0], got, test[1])
		}
		h.has("2026-03-15", test[0], "0")
	}
	var entries string
	h.scan(&entries, "SELECT string_agg(kind || ' ' || day, ', ') FROM time_off_entries WHERE created_by IS NOT NULL")
	if want := "opening 2026-03-15, opening 2026-03-15, opening 2026-03-15, opening 2026-03-15, opening 2026-03-15"; entries != want {
		t.Errorf("entries are %s", entries)
	}

	most := newHouse(t, "2026-03-15", "2020-01-01")
	most.move(most.policy(with(each("month", "2"), func(s *Schedule) { s.Levels[0].Most = amount("13") })), "2026-03-01", "12")
	most.has("2026-03-31", "13", "0")
	most.has("2026-04-30", "13", "0")
}

// days are of a request, with what each takes.
func days(text string, all ...string) []Cost {
	out := []Cost{}
	for _, day := range all {
		out = append(out, Cost{day, *amount(text)})
	}
	return out
}

func TestBring(t *testing.T) {
	t.Parallel()
	carry := with(each("month", "0"), func(s *Schedule) { s.Levels[0].Carry = amount("5") })
	start := func(t *testing.T) *house {
		h := newHouse(t, "2026-03-15", "2020-01-01")
		h.do(func(ctx context.Context, tx pgx.Tx) error {
			return h.GiveFrom(ctx, tx, h.person, h.policy(carry), "2026-03-16")
		})
		return h
	}
	bring := func(h *house, b Brought) (id int64) {
		h.t.Helper()
		b.Employee, b.Type = h.person, h.kind
		b.Start, b.End, b.Created = b.Days[0].Day, b.Days[len(b.Days)-1].Day, "2025-11-01"
		h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
			if id, err = h.Bring(ctx, tx, &b, "2026-03-15", h.user); err != nil {
				return err
			}
			return h.SettleAfter(ctx, tx, h.person, h.kind)
		})
		return id
	}
	cancel := func(h *house, id int64) {
		h.t.Helper()
		h.do(func(ctx context.Context, tx pgx.Tx) error {
			if err := h.giveBack(ctx, tx, id, h.user); err != nil {
				return err
			}
			if err := h.settleFor(ctx, tx, id); err != nil {
				return err
			}
			return setState(ctx, tx, id, canceled, h.user)
		})
	}

	t.Run("around the day", func(t *testing.T) {
		t.Parallel()
		h := start(t)
		old := bring(h, Brought{State: approved, Days: days("1", "2025-12-10", "2025-12-11")})
		across := bring(h, Brought{State: approved, Days: days("1", "2026-03-13", "2026-03-14", "2026-03-16")})
		later := bring(h, Brought{State: approved, Days: days("0.5", "2026-04-01")})
		bring(h, Brought{State: denied, Days: days("1", "2026-04-02")})
		h.move(0, "", "5")
		h.has("2026-03-15", "5", "2")
		h.has("2026-03-16", "4", "3")
		h.has("2026-12-31", "3.5", "3.5")
		h.has("2025-12-31", "0", "2")
		var created string
		h.scan(&created, "SELECT created_at::date || ' ' || imported || ' ' || (approval_id IS NULL) FROM time_off_requests WHERE id = $1", old)
		if created != "2025-11-01 true true" {
			t.Errorf("the request is %s", created)
		}

		h.day = "2026-03-20"
		cancel(h, old)
		h.has("2026-03-19", "4", "3")
		h.has("2026-03-20", "6", "3")
		h.has("2025-12-31", "0", "0")
		cancel(h, across)
		h.has("2026-03-16", "5", "0")
		h.has("2026-03-20", "9", "0")
		cancel(h, later)
		h.has("2026-12-31", "9", "0")
		h.has("2027-01-01", "5", "0")
	})

	t.Run("replaced here", func(t *testing.T) {
		t.Parallel()
		h := start(t)
		old := bring(h, Brought{State: approved, Days: days("1", "2026-03-12", "2026-03-13")})
		h.move(0, "", "1")
		h.day = "2026-03-20"
		// Both days come back for it, so two are enough beside the one that is there.
		p := &plan{Employee: h.person, Type: h.kind, Units: "days", Costs: days("1", "2026-03-25", "2026-03-26", "2026-03-27"), Last: "2026-03-27", Skip: []int64{old}}
		var o *outcome
		h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
			o, err = h.look(ctx, tx, p)
			return err
		})
		if o.Problem != "" || o.Before.String() != "3" || o.After.String() != "0" {
			t.Errorf("before the request waits: %+v", o)
		}
		// While it waits, others see that it takes one more than what it replaces.
		if _, err := h.DB.Exec(t.Context(), `WITH q AS (INSERT INTO time_off_requests (employee_id, type_id, replaces, state, starts, ends) VALUES ($1, $2, $3, 'requested', '2026-03-25', '2026-03-27') RETURNING id)
			INSERT INTO time_off_request_days SELECT q.id, d::date, 1 FROM q, unnest('{2026-03-25,2026-03-26,2026-03-27}'::text[]) d`, h.person, h.kind, old); err != nil {
			t.Fatal(err)
		}
		other := &plan{Employee: h.person, Type: h.kind, Units: "days", Costs: days("1", "2026-04-10"), Last: "2026-04-10"}
		h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
			o, err = h.look(ctx, tx, other)
			return err
		})
		if o.Problem != tooMuch || o.Before.String() != "0" {
			t.Errorf("another one: %+v", o)
		}
		var id int64
		h.scan(&id, "SELECT id FROM time_off_requests WHERE state = 'requested'")
		h.do(func(ctx context.Context, tx pgx.Tx) error {
			if err := setState(ctx, tx, id, approved, h.user); err != nil {
				return err
			}
			return h.becomeApproved(ctx, tx, id, &old, h.user)
		})
		h.has("2026-03-31", "0", "3")
	})

	t.Run("again", func(t *testing.T) {
		t.Parallel()
		h := start(t)
		id := bring(h, Brought{State: approved, Days: days("1", "2026-03-13", "2026-03-20", "2026-03-23")})
		h.move(0, "", "10")
		h.has("2026-03-31", "8", "3")
		again := func(state, covered, theirs, want, used string, all []Cost, changes bool) {
			t.Helper()
			b := Brought{Employee: h.person, Type: h.kind, State: state, Start: all[0].Day, End: all[len(all)-1].Day, Created: "2025-11-01", Days: all}
			var changed bool
			h.do(func(ctx context.Context, tx pgx.Tx) (err error) {
				if changed, err = h.Rebring(ctx, tx, id, &b, covered, h.user); err != nil {
					return err
				}
				if theirs == "" {
					return h.SettleAfter(ctx, tx, h.person, h.kind)
				}
				_, err = h.Match(ctx, tx, h.person, h.kind, *amount(theirs), h.user)
				return err
			})
			if changed != changes {
				t.Errorf("%s with %v: changed is %v", state, all, changed)
			}
			h.has("2026-03-31", want, used)
		}
		h.day = "2026-03-21"
		again(approved, h.day, "9", "8", "3", days("1", "2026-03-13", "2026-03-20", "2026-03-23"), false)
		again(approved, h.day, "9", "8.5", "2.5", append(days("1", "2026-03-13", "2026-03-20"), days("0.5", "2026-03-24")...), true)
		again(approved, h.day, "9.5", "9", "2", append(days("1", "2026-03-13"), days("0.5", "2026-03-20", "2026-03-24")...), true)
		again(canceled, h.day, "11", "11", "0", append(days("1", "2026-03-13"), days("0.5", "2026-03-20", "2026-03-24")...), true)
		again(canceled, h.day, "11", "11", "0", append(days("1", "2026-03-13"), days("0.5", "2026-03-20", "2026-03-24")...), false)
		again(approved, h.day, "9.5", "9", "2", append(days("1", "2026-03-13"), days("0.5", "2026-03-20", "2026-03-24")...), true)
		// If the balance isn't matched, what it had already comes back today.
		again(denied, "", "", "11", "0", append(days("1", "2026-03-13"), days("0.5", "2026-03-20", "2026-03-24")...), true)
	})

	t.Run("changed without a match", func(t *testing.T) {
		t.Parallel()
		h := start(t)
		id := bring(h, Brought{State: approved, Days: days("1", "2026-03-12", "2026-03-13")})
		h.move(0, "", "10")
		for _, test := range []struct {
			days             []Cost
			now, later, used string
		}{
			{append(days("1", "2026-03-12"), days("0.5", "2026-03-13")...), "10.5", "10.5", "1.5"},
			{append(days("1", "2026-03-12"), days("0.5", "2026-03-20")...), "11", "10.5", "1.5"},
			{days("2", "2026-03-12"), "10", "10", "2"},
		} {
			h.do(func(ctx context.Context, tx pgx.Tx) error {
				if _, err := h.Rebring(ctx, tx, id, &Brought{Employee: h.person, Type: h.kind, State: approved, Start: test.days[0].Day, End: test.days[len(test.days)-1].Day, Days: test.days}, "", h.user); err != nil {
					return err
				}
				return h.SettleAfter(ctx, tx, h.person, h.kind)
			})
			all, err := h.Balances(t.Context(), h.person, "2026-03-15")
			if err != nil || all[0].Amount.String() != test.now {
				t.Errorf("%v: today it is %v, want %s (%v)", test.days, all, test.now, err)
			}
			h.has("2026-03-31", test.later, test.used)
		}
	})
}

func TestNext(t *testing.T) {
	t.Parallel()
	h := newHouse(t, "2027-03-01", "2020-01-01")
	h.do(func(ctx context.Context, tx pgx.Tx) error {
		if err := h.GiveFrom(ctx, tx, h.person, h.policy(each("year", "24")), "2028-01-01"); err != nil {
			return err
		}
		next, err := h.Next(ctx, tx, h.person, h.kind, "2028-01-01")
		if err != nil || next == nil || next.Day != "2028-12-31" {
			t.Errorf("the first is %+v, %v", next, err)
		}
		return nil
	})
}
