package reviews

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// loadFacts reads what the history says about some people and about those who may write about
// them: their managers, and writers. Without people it is about everyone.
func loadFacts(ctx context.Context, db querier, only, writers []int64) (*facts, error) {
	f := &facts{jobs: map[int64][]jobRow{}, status: map[int64][]statusRow{}, hired: map[int64]string{}, account: map[int64]bool{}}
	rows, err := db.Query(ctx, `SELECT employee_id, starts::text, coalesce(manager_id, 0), coalesce(department_id, 0), coalesce(division_id, 0), coalesce(location_id, 0)
		FROM job_rows WHERE $1::bigint[] IS NULL OR employee_id = ANY ($1) ORDER BY employee_id, starts, id`, only)
	if err != nil {
		return nil, err
	}
	var id int64
	var job jobRow
	ids := only
	if only != nil {
		ids = append(append([]int64{}, only...), writers...)
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &job.starts, &job.manager, &job.department, &job.division, &job.location}, func() error {
		f.jobs[id] = append(f.jobs[id], job)
		if only != nil {
			ids = append(ids, job.manager)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var hired string
	var account bool
	rows, err = db.Query(ctx, "SELECT id, coalesce(hire_date::text, ''), user_id IS NOT NULL FROM employees WHERE $1::bigint[] IS NULL OR id = ANY ($1)", ids)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &hired, &account}, func() error {
		f.hired[id], f.account[id] = hired, account
		return nil
	}); err != nil {
		return nil, err
	}
	var status statusRow
	rows, err = db.Query(ctx, `SELECT s.employee_id, s.starts::text, o.ends FROM status_rows s JOIN list_options o ON o.id = s.status_id
		WHERE $1::bigint[] IS NULL OR s.employee_id = ANY ($1) ORDER BY s.employee_id, s.starts, s.id`, ids)
	if err != nil {
		return nil, err
	}
	_, err = pgx.ForEachRow(rows, []any{&id, &status.starts, &status.ends}, func() error {
		f.status[id] = append(f.status[id], status)
		return nil
	})
	return f, err
}

// board is where everyone in a round stands.
type board struct {
	standings map[int64]Standing
	choices   map[int64]*choice
	papers    map[int64][]paper
	facts     *facts
}

// boards works out the standings of rounds on a day, for some people or, with nil, for everyone.
func boards(ctx context.Context, db querier, rounds []*round, today string, only []int64) (map[int64]*board, error) {
	all, ids := map[int64]*board{}, []int64{}
	for _, r := range rounds {
		all[r.id] = &board{map[int64]Standing{}, map[int64]*choice{}, map[int64][]paper{}, nil}
		ids = append(ids, r.id)
	}
	writers := []int64{}
	var round, id int64
	rows, err := db.Query(ctx, `SELECT round_id, employee_id, single, taken, self, manager, chosen, coalesce(writer_id, 0), coalesce(kept_for_id, 0), coalesce(added_on::text, ''),
		coalesce(asked_on::text, ''), coalesce(returned_for::text, ''), opened_at IS NOT NULL, coalesce(opened_to, 0),
		coalesce(self_due::text, ''), coalesce(manager_due::text, '') FROM review_people WHERE round_id = ANY ($1) AND ($2::bigint[] IS NULL OR employee_id = ANY ($2))`, ids, only)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		c := &choice{}
		if err := rows.Scan(&round, &id, &c.single, &c.taken, &c.self, &c.manager, &c.chosen, &c.writer, &c.keptFor, &c.addedOn, &c.askedOn, &c.returnedFor, &c.opened, &c.openedTo, &c.selfDue, &c.managerDue); err != nil {
			return nil, err
		}
		all[round].choices[id] = c
		writers = append(writers, c.writer)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var p paper
	rows, err = db.Query(ctx, `SELECT round_id, employee_id, id, kind, coalesce(writer_id, 0), done_at IS NOT NULL, set_aside_at IS NOT NULL FROM review_papers
		WHERE round_id = ANY ($1) AND ($2::bigint[] IS NULL OR employee_id = ANY ($2)) ORDER BY id`, ids, only)
	if err != nil {
		return nil, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&round, &id, &p.id, &p.kind, &p.writer, &p.done, &p.aside}, func() error {
		all[round].papers[id] = append(all[round].papers[id], p)
		writers = append(writers, p.writer)
		return nil
	}); err != nil {
		return nil, err
	}
	f, err := loadFacts(ctx, db, only, writers)
	if err != nil {
		return nil, err
	}
	past := []int64{}
	for _, r := range rounds {
		b := all[r.id]
		b.facts = f
		if r.state() == ended {
			past = append(past, r.id)
			continue
		}
		settled := func(id int64) {
			b.standings[id] = settle(r, b.choices[id], b.papers[id], f, id, today)
		}
		if only != nil {
			for _, id := range only {
				settled(id)
			}
			continue
		}
		for id := range f.account {
			settled(id)
		}
	}
	if len(past) == 0 {
		return all, nil
	}
	return all, asTheyEnded(ctx, db, all, past, only)
}

// asTheyEnded reads the standings of rounds that ended.
func asTheyEnded(ctx context.Context, db querier, all map[int64]*board, rounds, only []int64) error {
	rows, err := db.Query(ctx, `SELECT p.round_id, p.employee_id, p.stopped, d.kind, coalesce(d.writer_id, 0), coalesce(d.begun, false), coalesce(d.done, false) FROM review_ended_people p
		LEFT JOIN review_ended d ON d.round_id = p.round_id AND d.employee_id = p.employee_id
		WHERE p.round_id = ANY ($1) AND ($2::bigint[] IS NULL OR p.employee_id = ANY ($2)) ORDER BY d.id`, rounds, only)
	if err != nil {
		return err
	}
	var round, id, writer int64
	var stopped, begun, done bool
	var kind *Kind
	_, err = pgx.ForEachRow(rows, []any{&round, &id, &stopped, &kind, &writer, &begun, &done}, func() error {
		b := all[round]
		s := b.standings[id]
		c := b.choices[id]
		s.In, s.Stopped, s.Opened = true, stopped, c != nil && c.opened
		if kind != nil {
			s.Duties = append(s.Duties, Duty{*kind, writer, begun, done})
		}
		b.standings[id] = s
		return nil
	})
	return err
}

// numbers are the counts of a round.
type numbers struct {
	People    int `json:"people"`
	Duties    int `json:"duties"`
	Done      int `json:"done"`
	Decisions int `json:"decisions"`
}

func (b *board) count() (n numbers) {
	for _, s := range b.standings {
		if s.In {
			n.People++
		}
		if len(s.Asks) > 0 {
			n.Decisions++
		}
		n.Duties += len(s.Duties)
		for _, d := range s.Duties {
			if d.Done {
				n.Done++
			}
		}
	}
	return n
}
