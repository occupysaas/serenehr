package timeoff

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/calendar"
)

// What is here writes time off that somebody had somewhere else, in the transaction of an import.
// It asks nobody for access, tells nobody, and needs the employee locked.

// Lock lets nobody else change the time off of somebody until the transaction ends.
func (s *Service) Lock(ctx context.Context, tx pgx.Tx, employee int64) error {
	return lockEmployee(ctx, tx, employee)
}

// AddType adds a category.
func (s *Service) AddType(ctx context.Context, tx pgx.Tx, name, units string, archived bool) (id int64, err error) {
	if err := cleanName(&name); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "INSERT INTO time_off_types (name, units, archived) VALUES ($1, $2, $3) RETURNING id", name, units, archived).Scan(&id)
	return id, taken(err)
}

// AddPolicy adds one that is manual or discretionary.
func (s *Service) AddPolicy(ctx context.Context, tx pgx.Tx, kind int64, name, word string) (id int64, err error) {
	if err := cleanName(&name); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "INSERT INTO time_off_policies (type_id, name, kind) VALUES ($1, $2, $3) RETURNING id", kind, name, word).Scan(&id)
	return id, taken(err)
}

// GiveFrom gives a policy to somebody who has none in its category. earning is the first day that
// wasn't credited somewhere else. It is only for a policy that accrues.
func (s *Service) GiveFrom(ctx context.Context, tx pgx.Tx, employee, policy int64, earning string) error {
	var kind int64
	var word string
	var hired *string
	if err := tx.QueryRow(ctx, "SELECT p.type_id, p.kind, (SELECT hire_date::text FROM employees WHERE id = $2) FROM time_off_policies p WHERE p.id = $1", policy, employee).Scan(&kind, &word, &hired); err != nil {
		return err
	}
	var starts, paid *string
	if word == "accruing" {
		first := earning
		if hired != nil {
			first = max(first, *hired)
		}
		if hired != nil && first == *hired {
			// Nothing was earned before, so this is like for anybody who is new.
			starts = &first
		} else {
			// The policy begins before, so that the period in which it does is paid in part, and the
			// balance can be cut on the next day already.
			before := addDays(first, -1)
			start := min(before, s.today())
			if hired != nil {
				start = max(start, *hired)
			}
			starts, paid = &start, &before
		}
	}
	// If time was earned here before, it isn't earned again, and the last cut stays.
	if _, err := tx.Exec(ctx, `DELETE FROM time_off_cuts WHERE employee_id = $1 AND type_id = $2
		AND NOT EXISTS (SELECT FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 AND kind IN ('accrued', 'expired', 'reset'))`, employee, kind); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO time_off_assignments (employee_id, type_id, policy_id, starts, paid) VALUES ($1, $2, $3, $4::text::date,
		CASE WHEN $4 IS NOT NULL THEN greatest($5::text::date, (SELECT max(to_day) FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 AND kind = 'accrued')) END)`,
		employee, kind, policy, starts, paid); err != nil {
		return err
	}
	return s.settle(ctx, tx, employee, kind)
}

// Match makes the balance of today the one that somebody has somewhere else, with an entry for the
// difference. The policy needs a limit. That balance has the days that are covered, so they come
// back from now on if their request ends, also if they came without any balance before.
func (s *Service) Match(ctx context.Context, tx pgx.Tx, employee, kind int64, theirs Amount, user string) (added Amount, err error) {
	// The array makes PostgreSQL begin with this person's requests, and not with the days of everyone.
	if _, err := tx.Exec(ctx, `UPDATE time_off_request_days SET comes_back = true WHERE covered AND NOT comes_back
		AND request_id = ANY (ARRAY(SELECT id FROM time_off_requests WHERE employee_id = $1 AND type_id = $2 AND state = 'approved'))`, employee, kind); err != nil {
		return 0, err
	}
	ours, err := s.Has(ctx, tx, employee, kind)
	if err != nil || theirs == ours {
		return 0, err
	}
	added = theirs - ours
	_, err = tx.Exec(ctx, "INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by) VALUES ($1, $2, $3::text::date, 'opening', $4::text::numeric, $5)",
		employee, kind, s.today(), added.String(), user)
	return added, err
}

// Has is the balance of somebody today, after everything that was due is written.
func (s *Service) Has(ctx context.Context, tx pgx.Tx, employee, kind int64) (sum Amount, err error) {
	if err := s.settle(ctx, tx, employee, kind); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "SELECT (coalesce(sum(amount), 0) * 10000)::bigint FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 AND day <= $3::text::date", employee, kind, s.today()).Scan(&sum)
	return sum, err
}

// SettleAfter writes what follows from requests that came: cuts and what was earned. Once for each
// category is enough, and Match and Has do it too.
func (s *Service) SettleAfter(ctx context.Context, tx pgx.Tx, employee, kind int64) error {
	return s.settle(ctx, tx, employee, kind)
}

// Grown tells PostgreSQL to look at how large the tables are, for an import that fills them in one
// transaction. Otherwise it takes them for as small as before and reads them whole for each person,
// so that an import for 2,000 people takes longer than it may.
func (s *Service) Grown(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "ANALYZE time_off_requests, time_off_request_days, time_off_entries, time_off_assignments")
	return err
}

// Given are the policies that somebody has, by their categories.
func (s *Service) Given(ctx context.Context, tx pgx.Tx, employee int64) (map[int64]int64, error) {
	rows, err := tx.Query(ctx, "SELECT type_id, policy_id FROM time_off_assignments WHERE employee_id = $1", employee)
	if err != nil {
		return nil, err
	}
	all := map[int64]int64{}
	var kind, policy int64
	_, err = pgx.ForEachRow(rows, []any{&kind, &policy}, func() error {
		all[kind] = policy
		return nil
	})
	return all, err
}

// RequestsOf are all requests of somebody.
func (s *Service) RequestsOf(ctx context.Context, tx pgx.Tx, employee int64) ([]*Request, error) {
	return loadRequests(ctx, tx, "WHERE q.employee_id = $1 ORDER BY q.id", employee)
}

// Taken is a day after covered that doesn't have enough left for an approved request beside the
// others here, or "". id is the request itself if it is here. What nobody else takes of a day is
// enough, whatever the work week here says.
func (s *Service) Taken(ctx context.Context, tx pgx.Tx, b *Brought, id int64, covered string) (string, error) {
	later := []string{}
	for _, day := range b.Days {
		if day.Day > covered {
			later = append(later, day.Day)
		}
	}
	if len(later) == 0 {
		return "", nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT d.day::text FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
		WHERE q.employee_id = $1 AND q.state IN ('requested', 'approved') AND q.id <> $2 AND d.day = ANY ($3::text[]::date[])`, b.Employee, id, later)
	if err != nil {
		return "", err
	}
	shared, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(shared) == 0 {
		return "", err
	}
	p := &plan{Employee: b.Employee, Type: b.Type, Skip: []int64{id}}
	for _, day := range b.Days {
		if slices.Contains(shared, day.Day) {
			p.Costs, p.Last = append(p.Costs, day), day.Day
		}
	}
	if err := tx.QueryRow(ctx, "SELECT units FROM time_off_types WHERE id = $1", b.Type).Scan(&p.Units); err != nil {
		return "", err
	}
	if p.Days, err = calendar.Days(ctx, tx, b.Employee, p.Costs[0].Day, p.Last, s.today()); err != nil {
		return "", err
	}
	for i := range p.Days {
		if p.Days[i].Hours <= 0 {
			p.Days[i].Hours = 8 // Somebody worked then, by what the other system says.
		}
	}
	return s.takenDay(ctx, tx, p)
}

// Next is the first time that somebody will earn in a category within a year, or nil. The year
// begins on the day from, if that is later than today.
func (s *Service) Next(ctx context.Context, tx pgx.Tx, employee, kind int64, from string) (*Entry, error) {
	all, err := s.ahead(ctx, tx, employee, kind, dayOf(max(s.today(), from)).addMonths(12).String())
	if err != nil {
		return nil, err
	}
	if at := slices.IndexFunc(all, func(e Entry) bool { return e.Kind == "accrued" }); at >= 0 {
		return &all[at], nil
	}
	return nil, nil
}

// Brought is a request that was made somewhere else.
type Brought struct {
	Employee, Type int64
	State          string
	Start, End     string
	Created        string // the day, or empty
	Note, Answer   string
	Days           []Cost
	// NoBalance says that there was none that could have taken the days.
	NoBalance bool
}

// Bring adds a request. Its days until covered were taken from the balance there, so nothing takes
// them here. Empty is that none were. Call SettleAfter after the last one.
func (s *Service) Bring(ctx context.Context, tx pgx.Tx, b *Brought, covered, user string) (id int64, err error) {
	var created *time.Time
	if at, err := time.ParseInLocation(time.DateOnly, b.Created, s.Company.Time().Location()); err == nil {
		at = at.Add(12 * time.Hour)
		created = &at
	}
	days, amounts, had, back := columns(b.Days, func(day Cost) cover {
		had := b.State == approved && day.Day <= covered
		return cover{had, had && !b.NoBalance}
	})
	// One statement, because an import brings tens of thousands.
	if err := tx.QueryRow(ctx, `WITH q AS (
			INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends, note, answer, created_by, changed_by, created_at, imported)
			VALUES ($1, $2, $3, $4::text::date, $5::text::date, $6, $7, $8, $8, least(coalesce($9, now()), now()), true) RETURNING id
		), d AS (
			INSERT INTO time_off_request_days (request_id, day, amount, covered, comes_back)
			SELECT q.id, d::date, a::numeric, c, b FROM q, unnest($10::text[], $11::text[], $12::bool[], $13::bool[]) x(d, a, c, b)
		) SELECT id FROM q`,
		b.Employee, b.Type, b.State, b.Start, b.End, b.Note, b.Answer, user, created, days, amounts, had, back).Scan(&id); err != nil {
		return 0, err
	}
	if b.State != approved || !slices.ContainsFunc(b.Days, func(day Cost) bool { return day.Day > covered }) {
		return id, nil
	}
	return id, s.take(ctx, tx, id, user)
}

// cover says whether a balance from somewhere else has a day already, and whether the day comes back.
type cover struct{ had, back bool }

// columns are the days of a request for unnest.
func columns(all []Cost, covered func(Cost) cover) (days, amounts []string, had, back []bool) {
	days, amounts, had, back = []string{}, []string{}, []bool{}, []bool{}
	for _, day := range all {
		c := covered(day)
		days, amounts, had, back = append(days, day.Day), append(amounts, day.Amount.String()), append(had, c.had), append(back, c.back)
	}
	return days, amounts, had, back
}

func (s *Service) setDays(ctx context.Context, tx pgx.Tx, id int64, all []Cost, covered func(Cost) cover) error {
	days, amounts, had, back := columns(all, covered)
	_, err := tx.Exec(ctx, `WITH gone AS (DELETE FROM time_off_request_days WHERE request_id = $1 AND NOT day = ANY($2::text[]::date[]))
		INSERT INTO time_off_request_days (request_id, day, amount, covered, comes_back) SELECT $1, d::date, a::numeric, c, b FROM unnest($2::text[], $3::text[], $4::bool[], $5::bool[]) x(d, a, c, b)
		ON CONFLICT (request_id, day) DO UPDATE SET amount = excluded.amount, covered = excluded.covered, comes_back = excluded.comes_back`, id, days, amounts, had, back)
	return err
}

// with are the note and the answer that a request has after it became b. Without the notes there,
// those of here stay. So does what was written here.
func (q *Request) with(b *Brought) (note, answer string) {
	keeps := func(ours, theirs string) string {
		if theirs == "" || ours != "" && !q.Imported {
			return ours
		}
		return theirs
	}
	return keeps(q.Note, b.Note), keeps(q.Answer, b.Answer)
}

// Same says whether Rebring would change nothing.
func (q *Request) Same(b *Brought) bool {
	note, answer := q.with(b)
	return q.Type == b.Type && q.State == b.State && q.Start == b.Start && q.End == b.End && q.Note == note && q.Answer == answer && slices.Equal(q.Days, b.Days)
}

// Rebring makes a request the same as it is somewhere else now. What it took here comes back once,
// and a day that stays as it was isn't touched. If covered is empty, the balance isn't matched
// afterwards, so what that had taken comes back too if the request ended, or if the day changed.
// Call SettleAfter after the last one, also for the category that it had.
func (s *Service) Rebring(ctx context.Context, tx pgx.Tx, id int64, b *Brought, covered, user string) (changed bool, err error) {
	all, err := loadRequests(ctx, tx, "WHERE q.id = $1 AND q.employee_id = $2", id, b.Employee)
	if err != nil {
		return false, err
	}
	if len(all) != 1 {
		return false, errors.New("the request to change isn't there")
	}
	old := all[0]
	if old.Same(b) {
		return false, nil
	}
	note, answer := old.with(b)
	if old.State == approved && b.State != approved && covered == "" {
		if err := s.giveBack(ctx, tx, id, user); err != nil {
			return false, err
		}
	}
	stays := old.State == approved && b.State == approved && old.Type == b.Type
	was := map[string]cover{}
	before := map[string]Amount{}
	if stays {
		rows, err := tx.Query(ctx, "SELECT day::text, comes_back FROM time_off_request_days WHERE request_id = $1 AND covered", id)
		if err != nil {
			return false, err
		}
		var day string
		var back bool
		if _, err := pgx.ForEachRow(rows, []any{&day, &back}, func() error {
			was[day] = cover{true, back}
			return nil
		}); err != nil {
			return false, err
		}
		for _, day := range old.Days {
			before[day.Day] = day.Amount
		}
	}
	// Without a match, a day that changed comes back today and is taken like any other.
	var returned Amount
	for day, c := range was {
		if covered == "" && c.back && !slices.Contains(b.Days, Cost{day, before[day]}) {
			returned += before[day]
			delete(was, day)
		}
	}
	coveredNow := func(day Cost) cover {
		if c, had := was[day.Day]; had || b.State != approved || before[day.Day] == day.Amount {
			return c
		}
		had := day.Day <= covered
		return cover{had, had && !b.NoBalance}
	}
	if _, err := tx.Exec(ctx, "UPDATE time_off_requests SET type_id = $2, state = $3, starts = $4::text::date, ends = $5::text::date, note = $6, answer = $7, changed_by = $8, changed_at = now() WHERE id = $1",
		id, b.Type, b.State, b.Start, b.End, note, answer, user); err != nil {
		return false, err
	}
	if err := s.setDays(ctx, tx, id, b.Days, coveredNow); err != nil {
		return false, err
	}
	if returned != 0 {
		if _, err := tx.Exec(ctx, "INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by, request_id) VALUES ($1, $2, $3::text::date, 'returned', $4::text::numeric, $5, $6)",
			b.Employee, old.Type, s.today(), returned.String(), user, id); err != nil {
			return false, err
		}
	}
	// The difference between what its entries take and what they should.
	if _, err := tx.Exec(ctx, `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by, request_id)
		SELECT $2, type_id, day, 'used', sum(amount), $3, $1 FROM (
			SELECT type_id, day, -amount AS amount FROM time_off_entries WHERE request_id = $1 AND kind = 'used'
			UNION ALL
			SELECT q.type_id, d.day, -d.amount FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id WHERE q.id = $1 AND q.state = 'approved' AND NOT d.covered
		) x GROUP BY type_id, day HAVING sum(amount) <> 0 ORDER BY day`, id, b.Employee, user); err != nil {
		return false, err
	}
	return true, nil
}
