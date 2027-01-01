package away

import (
	"testing"

	"github.com/occupysaas/serenehr/internal/store/storetest"
)

// 2026-07-06 is a Monday, and the company works from Monday to Friday.
func TestUntil(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	var kind int64
	if err := db.QueryRow(t.Context(), "INSERT INTO time_off_types (name, units) VALUES ('Parental leave', 'days') RETURNING id").Scan(&kind); err != nil {
		t.Fatal(err)
	}
	person := func() (id int64) {
		t.Helper()
		if err := db.QueryRow(t.Context(), "INSERT INTO employees (first_name, last_name, hire_date) VALUES ('Noor', 'Haddad', '2020-01-01') RETURNING id").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// off takes the days from Monday to Friday.
	off := func(id int64, state, from, to string, amount float64) {
		t.Helper()
		exec(`WITH q AS (INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends, note) VALUES ($1, $2, $3, $4::text::date, $5::text::date, '') RETURNING id)
			INSERT INTO time_off_request_days SELECT q.id, x, $6 FROM q, generate_series($4::text::date, $5::text::date, interval '1 day') x WHERE extract(isodow FROM x) < 6`, id, kind, state, from, to, amount)
	}
	exec(`INSERT INTO holidays (name, starts, ends, public, countries, audience) VALUES ('Founders Day', '2026-07-20', '2026-07-20', true, '{}', '{"mode":"ALL_EMPLOYEES"}')`)

	noor := person()
	off(noor, "approved", "2026-07-06", "2026-07-08", 1)
	off(noor, "approved", "2026-07-09", "2026-07-10", 1)
	off(noor, "approved", "2026-07-13", "2026-07-14", 1)
	half := person()
	off(half, "approved", "2026-07-06", "2026-07-07", 1)
	off(half, "approved", "2026-07-08", "2026-07-08", 0.5)
	holiday := person()
	off(holiday, "approved", "2026-07-17", "2026-07-17", 1)
	off(holiday, "approved", "2026-07-21", "2026-07-22", 1)
	long := person()
	off(long, "approved", "2026-03-02", "2026-12-31", 1)
	other := person()
	off(other, "denied", "2026-07-06", "2026-07-10", 1)
	off(other, "requested", "2026-07-06", "2026-07-10", 1)
	for _, test := range []struct {
		name string
		id   int64
		day  string
		want string
	}{
		{"requests next to each other and over a weekend", noor, "2026-07-06", "2026-07-14"},
		{"in the weekend between", noor, "2026-07-11", "2026-07-14"},
		{"the last day", noor, "2026-07-14", "2026-07-14"},
		{"back", noor, "2026-07-15", ""},
		{"before", noor, "2026-07-03", ""},
		{"only until half a day", half, "2026-07-06", "2026-07-07"},
		{"half a day", half, "2026-07-08", ""},
		{"a weekend and a holiday between", holiday, "2026-07-17", "2026-07-22"},
		{"on the holiday", holiday, "2026-07-20", "2026-07-22"},
		{"300 days", long, "2026-03-06", "2026-12-31"},
		{"refused and waiting", other, "2026-07-07", ""},
	} {
		got, err := Until(t.Context(), db, []int64{test.id, other}, test.day)
		if err != nil {
			t.Fatal(err)
		}
		if got[test.id] != test.want || len(got) > 1 {
			t.Errorf("%s: %v, want %q", test.name, got, test.want)
		}
	}
	all, err := Until(t.Context(), db, []int64{noor, half, long, other}, "2026-07-07")
	if err != nil || len(all) != 3 || all[noor] != "2026-07-14" || all[half] != "2026-07-07" || all[long] != "2026-12-31" {
		t.Errorf("together: %v %v", all, err)
	}
	if none, err := Until(t.Context(), db, nil, "2026-07-07"); err != nil || len(none) != 0 {
		t.Errorf("nobody: %v %v", none, err)
	}
}
