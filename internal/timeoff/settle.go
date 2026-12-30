package timeoff

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// snapshot is for what only shows balances. Everything in it is of the same moment, and it
// waits for nobody.
var snapshot = pgx.TxOptions{IsoLevel: pgx.RepeatableRead}

// rules reads what decides on what someone earns. It is nil if their policy isn't accruing.
func (s *Service) rules(ctx context.Context, tx pgx.Tx, employee, kind int64) (*Rules, error) {
	var policy int64
	r := &Rules{}
	var day *string
	var last cut
	err := tx.QueryRow(ctx, `SELECT a.policy_id, a.starts::text, coalesce(e.hire_date, a.starts)::text, coalesce(a.paid::text, ''), coalesce(a.done::text, ''),
			c.day::text, (c.carry * 10000)::bigint, coalesce(c.reset, false)
		FROM time_off_assignments a JOIN employees e ON e.id = a.employee_id LEFT JOIN time_off_cuts c ON c.employee_id = a.employee_id AND c.type_id = a.type_id WHERE a.employee_id = $1 AND a.type_id = $2 AND a.starts IS NOT NULL`,
		employee, kind).Scan(&policy, &r.Start, &r.Service, &r.Paid, &r.Done, &day, &last.Carry, &last.Reset)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if day != nil {
		last.Day = *day
		r.Cut = &last
	}
	if r.Versions, err = schedules(ctx, tx, policy); err != nil {
		return nil, err
	}
	r.Employed, err = employment(ctx, tx, employee)
	return r, err
}

// employment is when someone worked here, from the history of their status. The day on which
// they leave is the last one.
func employment(ctx context.Context, tx pgx.Tx, employee int64) ([]span, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (s.starts) s.starts::text, o.ends FROM status_rows s JOIN list_options o ON o.id = s.status_id
		WHERE s.employee_id = $1 ORDER BY s.starts, s.id DESC`, employee)
	if err != nil {
		return nil, err
	}
	all := []span{}
	from, here := "", true
	var day string
	var ends bool
	if _, err := pgx.ForEachRow(rows, []any{&day, &ends}, func() error {
		switch {
		case ends && here:
			all, here = append(all, span{from, day}), false
		case !ends && !here:
			from, here = day, true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if here {
		all = append(all, span{from, ""})
	}
	return all, nil
}

// written has the entries of a category. Those of the last cut are apart, because replay
// works that out again.
func written(ctx context.Context, tx pgx.Tx, employee, kind int64, lastCut string) (all []Cost, cut Amount, err error) {
	rows, err := tx.Query(ctx, `SELECT day::text, kind IN ('expired', 'reset') AND day::text = $3, (sum(amount) * 10000)::bigint
		FROM time_off_entries WHERE employee_id = $1 AND type_id = $2 GROUP BY 1, 2`, employee, kind, lastCut)
	if err != nil {
		return nil, 0, err
	}
	var one Cost
	var isCut bool
	_, err = pgx.ForEachRow(rows, []any{&one.Day, &isCut, &one.Amount}, func() error {
		if isCut {
			cut = one.Amount
		} else {
			all = append(all, one)
		}
		return nil
	})
	return all, cut, err
}

// today is the day that it is for the company.
func (s *Service) today() string { return s.Company.Today() }

// settle writes what the policy did until today and isn't written yet. If something came late,
// it corrects the last cut with another entry. The employee must be locked. To do it twice
// adds nothing.
func (s *Service) settle(ctx context.Context, tx pgx.Tx, employee, kind int64) error {
	r, err := s.rules(ctx, tx, employee, kind)
	if err != nil || r == nil {
		return err
	}
	return s.write(ctx, tx, employee, kind, r)
}

func (s *Service) write(ctx context.Context, tx pgx.Tx, employee, kind int64, r *Rules) error {
	today := s.today()
	entries, cut, err := written(ctx, tx, employee, kind, r.cutDay())
	if err != nil {
		return err
	}
	var days, kinds, sums []string
	var from, to []*string
	for _, e := range r.missing(entries, cut, today) {
		days, kinds, sums = append(days, e.Day), append(kinds, e.Kind), append(sums, e.Amount.String())
		if e.From == "" {
			from, to = append(from, nil), append(to, nil)
		} else {
			from, to = append(from, &e.From), append(to, &e.To)
		}
	}
	if len(days) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, from_day, to_day)
			SELECT $1, $2, day::date, kind, amount::numeric, from_day::date, to_day::date
			FROM unnest($3::text[], $4::text[], $5::text[], $6::text[], $7::text[]) WITH ORDINALITY AS x (day, kind, amount, from_day, to_day, n) ORDER BY n`,
			employee, kind, days, kinds, sums, from, to); err != nil {
			return err
		}
	}
	if last := r.lastCut(today); last != nil {
		var carry *string
		if last.Carry != nil {
			text := last.Carry.String()
			carry = &text
		}
		if _, err := tx.Exec(ctx, `INSERT INTO time_off_cuts (employee_id, type_id, day, carry, reset) VALUES ($1, $2, $3::text::date, $4::text::numeric, $5)
			ON CONFLICT (employee_id, type_id) DO UPDATE SET day = excluded.day, carry = excluded.carry, reset = excluded.reset`, employee, kind, last.Day, carry, last.Reset); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE time_off_assignments SET paid = nullif($3, '')::date, done = greatest(done, $4::text::date) WHERE employee_id = $1 AND type_id = $2", employee, kind, r.paid(today), today)
	return err
}

// ahead is what the policy does until a day beside what is written. It never looks further
// than the horizon.
func (s *Service) ahead(ctx context.Context, tx pgx.Tx, employee, kind int64, until string) ([]Entry, error) {
	r, err := s.rules(ctx, tx, employee, kind)
	if err != nil || r == nil {
		return nil, err
	}
	entries, cut, err := written(ctx, tx, employee, kind, r.cutDay())
	if err != nil {
		return nil, err
	}
	return r.missing(entries, cut, min(until, furthest(s.today()))), nil
}

// Settle writes what the policies of someone did until today.
func (s *Service) Settle(ctx context.Context, employee int64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(ctx, tx, employee); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT type_id FROM time_off_assignments WHERE employee_id = $1 AND starts IS NOT NULL AND (done IS NULL OR done < $2::text::date) ORDER BY type_id", employee, s.today())
		if err != nil {
			return err
		}
		kinds, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, kind := range kinds {
			if err := s.settle(ctx, tx, employee, kind); err != nil {
				return err
			}
		}
		return nil
	})
}

// Accrue settles everyone for whom today isn't written yet. An error with one person doesn't
// keep the others from their time.
func (s *Service) Accrue(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, "SELECT DISTINCT employee_id FROM time_off_assignments WHERE starts IS NOT NULL AND (done IS NULL OR done < $1::text::date) ORDER BY employee_id", s.today())
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	var all []error
	for _, id := range people {
		if err := s.Settle(ctx, id); err != nil {
			all = append(all, fmt.Errorf("employee %d: %w", id, err))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.Join(all...)
}

// Run settles everyone now and after each midnight, until ctx ends. It looks each hour, so
// that it is right again soon after the computer slept or its clock changed. Balances are
// right before that too, because what isn't written is worked out.
func (s *Service) Run(ctx context.Context) {
	for {
		if err := s.Accrue(ctx); err != nil && ctx.Err() == nil {
			slog.Error("time off could not be written, and is tried again within an hour", "error", err)
		}
		now := s.Company.Time()
		y, m, d := now.Date()
		wait := min(time.Hour, time.Date(y, m, d+1, 0, 0, 1, 0, now.Location()).Sub(now))
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(wait, time.Second)):
		}
	}
}
