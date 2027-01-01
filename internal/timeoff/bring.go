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
// difference. The policy needs a limit.
func (s *Service) Match(ctx context.Context, tx pgx.Tx, employee, kind int64, theirs Amount, user string) (added Amount, err error) {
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
	if p.Days, err = calendar.Days(ctx, s.DB, b.Employee, p.Costs[0].Day, p.Last, s.today()); err != nil {
		return "", err
	}
	for i := range p.Days {
		if p.Days[i].Hours <= 0 {
			p.Days[i].Hours = 8 // Somebody worked then, by what the other system says.
		}
	}
	return s.takenDay(ctx, tx, p)
}

// Next is the first time that somebody will earn in a category within a year, or nil.
func (s *Service) Next(ctx context.Context, tx pgx.Tx, employee, kind int64) (*Entry, error) {
	all, err := s.ahead(ctx, tx, employee, kind, dayOf(s.today()).addMonths(12).String())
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
}

// Bring adds a request. Its days until covered were taken from the balance there, so nothing takes
// them here. Empty is that none were.
func (s *Service) Bring(ctx context.Context, tx pgx.Tx, b *Brought, covered, user string) (id int64, err error) {
	var created *time.Time
	if at, err := time.ParseInLocation(time.DateOnly, b.Created, s.Company.Time().Location()); err == nil {
		at = at.Add(12 * time.Hour)
		created = &at
	}
	if err := tx.QueryRow(ctx, `INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends, note, answer, created_by, changed_by, created_at, imported)
		VALUES ($1, $2, $3, $4::text::date, $5::text::date, $6, $7, $8, $8, least(coalesce($9, now()), now()), true) RETURNING id`,
		b.Employee, b.Type, b.State, b.Start, b.End, b.Note, b.Answer, user, created).Scan(&id); err != nil {
		return 0, err
	}
	if err := s.setDays(ctx, tx, id, b.Days, func(day Cost) bool { return b.State == approved && day.Day <= covered }); err != nil {
		return 0, err
	}
	if b.State != approved {
		return id, nil
	}
	if err := s.take(ctx, tx, id, user); err != nil {
		return 0, err
	}
	return id, s.settleFor(ctx, tx, id)
}

func (s *Service) setDays(ctx context.Context, tx pgx.Tx, id int64, all []Cost, covered func(Cost) bool) error {
	days, amounts, had := []string{}, []string{}, []bool{}
	for _, day := range all {
		days, amounts, had = append(days, day.Day), append(amounts, day.Amount.String()), append(had, covered(day))
	}
	_, err := tx.Exec(ctx, `WITH gone AS (DELETE FROM time_off_request_days WHERE request_id = $1 AND NOT day = ANY($2::text[]::date[]))
		INSERT INTO time_off_request_days (request_id, day, amount, covered) SELECT $1, d::date, a::numeric, c FROM unnest($2::text[], $3::text[], $4::bool[]) x(d, a, c)
		ON CONFLICT (request_id, day) DO UPDATE SET amount = excluded.amount, covered = excluded.covered`, id, days, amounts, had)
	return err
}

// Rebring makes a request the same as it is somewhere else now. What it took here comes back once,
// and a day that stays as it was isn't touched. If covered is empty, the balance isn't matched
// afterwards, so what that had taken comes back too if the request ended.
func (s *Service) Rebring(ctx context.Context, tx pgx.Tx, id int64, b *Brought, covered, user string) (changed bool, err error) {
	all, err := loadRequests(ctx, tx, "WHERE q.id = $1 AND q.employee_id = $2", id, b.Employee)
	if err != nil {
		return false, err
	}
	if len(all) != 1 {
		return false, errors.New("the request to change isn't there")
	}
	old := all[0]
	// Without the notes there, those of here stay. So does what was written here.
	keeps := func(ours, theirs string) string {
		if theirs == "" || ours != "" && !old.Imported {
			return ours
		}
		return theirs
	}
	note, answer := keeps(old.Note, b.Note), keeps(old.Answer, b.Answer)
	if old.Type == b.Type && old.State == b.State && old.Start == b.Start && old.End == b.End && old.Note == note && old.Answer == answer && slices.Equal(old.Days, b.Days) {
		return false, nil
	}
	if old.State == approved && b.State != approved && covered == "" {
		if err := s.giveBack(ctx, tx, id, user); err != nil {
			return false, err
		}
	}
	was := map[string]bool{}
	rows, err := tx.Query(ctx, "SELECT day::text FROM time_off_request_days WHERE request_id = $1 AND covered", id)
	if err != nil {
		return false, err
	}
	had, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, err
	}
	for _, day := range had {
		was[day] = old.State == approved && old.Type == b.Type
	}
	before := map[string]Amount{}
	for _, day := range old.Days {
		if old.State == approved && old.Type == b.Type {
			before[day.Day] = day.Amount
		}
	}
	coveredNow := func(day Cost) bool {
		switch {
		case b.State != approved:
			return false
		case before[day.Day] == day.Amount:
			return was[day.Day]
		}
		return was[day.Day] || day.Day <= covered
	}
	if _, err := tx.Exec(ctx, "UPDATE time_off_requests SET type_id = $2, state = $3, starts = $4::text::date, ends = $5::text::date, note = $6, answer = $7, changed_by = $8, changed_at = now() WHERE id = $1",
		id, b.Type, b.State, b.Start, b.End, note, answer, user); err != nil {
		return false, err
	}
	if err := s.setDays(ctx, tx, id, b.Days, coveredNow); err != nil {
		return false, err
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
	if old.Type != b.Type {
		if err := s.settle(ctx, tx, b.Employee, old.Type); err != nil {
			return false, err
		}
	}
	return true, s.settle(ctx, tx, b.Employee, b.Type)
}
