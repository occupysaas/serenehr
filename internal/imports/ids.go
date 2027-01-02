package imports

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// thing is something in BambooHR: its kind, as in the table imported_ids, and its id there.
type thing struct{ kind, source string }

type noted struct {
	ours     string
	employee int64
}

// ids are what became of the things of an account.
type ids struct {
	site string
	all  map[thing]noted
	// rows are the sources of kind row that an employee has or had.
	rows map[int64]map[string]bool
	// undo has what was there before each change.
	undo []before
}

type before struct {
	what thing
	was  noted
	had  bool
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// loadIDs reads what is noted for an account.
func loadIDs(ctx context.Context, db querier, site string) (*ids, error) {
	x := &ids{site: site, all: map[thing]noted{}, rows: map[int64]map[string]bool{}}
	rows, err := db.Query(ctx, "SELECT kind, source, ours, coalesce(employee_id, 0) FROM imported_ids WHERE site = $1", site)
	if err != nil {
		return nil, err
	}
	var one thing
	var n noted
	_, err = pgx.ForEachRow(rows, []any{&one.kind, &one.source, &n.ours, &n.employee}, func() error {
		x.all[one] = n
		x.row(one, n)
		return nil
	})
	return x, err
}

// otherSite is another account that the ids here are of, if there is none of this one. Or "".
func otherSite(ctx context.Context, db querier, site string) (other string, err error) {
	err = db.QueryRow(ctx, `SELECT i.site FROM imported_ids i WHERE NOT EXISTS (SELECT FROM imported_ids WHERE site = $1)
		GROUP BY i.site ORDER BY count(*) DESC, i.site LIMIT 1`, site).Scan(&other)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return other, err
}

// find says what something became, or "".
func (x *ids) find(kind, source string) string { return x.all[thing{kind, source}].ours }

// note keeps what something became, until save. employee is for a person or a row.
func (x *ids) note(kind, source, ours string, employee int64) {
	what, now := thing{kind, source}, noted{ours, employee}
	was, had := x.all[what]
	if had && was == now {
		return
	}
	x.undo = append(x.undo, before{what, was, had})
	x.all[what] = now
	x.row(what, now)
}

func (x *ids) row(what thing, n noted) {
	if what.kind != "row" {
		return
	}
	if x.rows[n.employee] == nil {
		x.rows[n.employee] = map[string]bool{}
	}
	x.rows[n.employee][what.source] = true
}

// drop forgets something.
func (x *ids) drop(kind, source string) {
	what := thing{kind, source}
	if was, had := x.all[what]; had {
		x.undo = append(x.undo, before{what, was, had})
		delete(x.all, what)
	}
}

// back undoes what was noted since the list of changes had this length. Only those of a kind
// count, if one is given.
func (x *ids) back(to int, kind string) {
	kept := []before{}
	for i := len(x.undo) - 1; i >= to; i-- {
		b := x.undo[i]
		switch {
		case kind != "" && b.what.kind != kind:
			kept = append([]before{b}, kept...)
		case b.had:
			x.all[b.what] = b.was
		default:
			delete(x.all, b.what)
		}
	}
	x.undo = append(x.undo[:to], kept...)
}

// changed says whether save would write something.
func (x *ids) changed() bool {
	seen := map[thing]bool{}
	for _, b := range x.undo {
		if seen[b.what] {
			continue
		}
		seen[b.what] = true
		if now, has := x.all[b.what]; has != b.had || now != b.was {
			return true
		}
	}
	return false
}

// save writes what changed.
func (x *ids) save(ctx context.Context, tx pgx.Tx) error {
	var kinds, sources, ours, goneKinds, goneSources []string
	var employees []*int64
	seen := map[thing]bool{}
	for _, b := range x.undo {
		if seen[b.what] {
			continue
		}
		seen[b.what] = true
		now, has := x.all[b.what]
		if !has {
			goneKinds, goneSources = append(goneKinds, b.what.kind), append(goneSources, b.what.source)
			continue
		}
		var employee *int64
		if now.employee != 0 {
			employee = &now.employee
		}
		kinds, sources, ours, employees = append(kinds, b.what.kind), append(sources, b.what.source), append(ours, now.ours), append(employees, employee)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM imported_ids i USING unnest($2::text[], $3::text[]) x(kind, source) WHERE i.site = $1 AND i.kind = x.kind AND i.source = x.source",
		x.site, goneKinds, goneSources); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO imported_ids (site, kind, source, ours, employee_id)
		SELECT $1, * FROM unnest($2::text[], $3::text[], $4::text[], $5::bigint[])
		ON CONFLICT (site, kind, source) DO UPDATE SET ours = EXCLUDED.ours, employee_id = EXCLUDED.employee_id`, x.site, kinds, sources, ours, employees)
	return err
}
