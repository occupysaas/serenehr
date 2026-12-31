package imports

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// lastJob is the newest row about the job on exactly this day, or 0.
func lastJob(ctx context.Context, tx pgx.Tx, id int64, day string) (row int64, err error) {
	err = tx.QueryRow(ctx, "SELECT id FROM job_rows WHERE employee_id = $1 AND starts = $2::text::date ORDER BY id DESC LIMIT 1", id, day).Scan(&row)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return row, err
}

// managerOn is who somebody reports to on a day, or 0.
func managerOn(ctx context.Context, tx pgx.Tx, id int64, day string) (manager int64, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(manager_id, 0) FROM job_rows WHERE employee_id = $1 AND starts <= $2::text::date
		ORDER BY starts DESC, id DESC LIMIT 1`, id, day).Scan(&manager)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return manager, err
}

// missing finds people of lines that were left out.
type missing struct {
	here map[int64]bool // employees
	// The others aren't here.
	byKey  map[string]bool // number or email
	byName map[string]int
}

func (r *running) missing() missing {
	m := missing{map[int64]bool{}, map[string]bool{}, map[string]int{}}
	for i, p := range r.result.People {
		if p.What != leftOut {
			continue
		}
		if id := r.done[i].id; id != 0 {
			m.here[id] = true
			continue
		}
		line := r.t.Lines[i]
		for _, target := range []string{"employeeNumber", "workEmail"} {
			if key := r.cell(line, target); key != "" {
				m.byKey[strings.ToLower(key)] = true
			}
		}
		m.byName[strings.ToLower(r.cell(line, "firstName")+" "+r.cell(line, "lastName"))]++
	}
	// A wrong line can have the address of someone whose own line is fine.
	for i, p := range r.result.People {
		if p.What != leftOut {
			delete(m.here, r.done[i].id)
		}
	}
	return m
}

// managerNamed finds a manager among those who are here now, and those who were left out.
func (r *running) managerNamed(text string, m missing) (id int64, problem string) {
	if id := r.people.byKey(text); id != 0 {
		return id, ""
	}
	if m.byKey[strings.ToLower(text)] {
		return 0, "managerLeftOut"
	}
	name := inOrder(text)
	here, out := r.people.byName[name], m.byName[name]
	switch {
	case len(here)+out > 1:
		return 0, "managerSeveral"
	case out == 1:
		return 0, "managerLeftOut"
	case len(here) == 0:
		return 0, "managerUnknown"
	}
	return here[0], ""
}

// waiting is somebody whose manager changes.
type waiting struct {
	at      int   // the line
	manager int64 // the new one
	was     int64
}

// managers sets the managers when everyone is in, so that it doesn't matter where in the file
// they are. It goes from the top of the company down: otherwise two people who swap places
// would look like a circle halfway through. A real circle is reported and left as it was.
func (r *running) managers(ctx context.Context) error {
	if _, ok := r.at[manager]; !ok {
		return nil
	}
	left := r.missing()
	open := map[int64]waiting{} // by employee
	var order []int64
	refuse := func(at int, code string) {
		p := &r.result.People[at]
		p.Problems = append(p.Problems, Problem{manager, code, r.cell(r.t.Lines[at], manager)})
	}
	for i, line := range r.t.Lines {
		text := r.cell(line, manager)
		if text == "" || r.result.People[i].What == leftOut {
			continue
		}
		id := r.done[i].id
		to, problem := r.managerNamed(text, left)
		if to == id && problem == "" {
			problem = "managerCircle"
		}
		if problem != "" {
			refuse(i, problem)
			continue
		}
		was, err := managerOn(ctx, r.tx, id, r.done[i].day)
		if err != nil {
			return err
		}
		if was != to && left.here[to] {
			refuse(i, "managerLeftOut")
			continue
		}
		if was != to {
			open[id] = waiting{i, to, was}
			order = append(order, id)
		}
	}

	for len(open) > 0 {
		var refused []int64
		progress := false
		for _, id := range order {
			w, ok := open[id]
			if !ok {
				continue
			}
			if _, later := open[w.manager]; later {
				continue
			}
			ok, err := r.setManager(ctx, id, w)
			if err != nil {
				return err
			}
			if ok {
				delete(open, id)
				progress = true
			} else {
				// Someone further up can still move.
				refused = append(refused, id)
			}
		}
		if progress {
			continue
		}
		// Nobody can be set anymore. Those in a circle stay where they are, and maybe others then can.
		circle := inCircles(open)
		if len(circle) == 0 {
			circle = refused
		}
		for _, id := range circle {
			refuse(open[id].at, "managerCircle")
			delete(open, id)
		}
	}
	return nil
}

// inCircles are the people who would report to themselves through others who also wait.
func inCircles(open map[int64]waiting) []int64 {
	var all []int64
	seen := map[int64]int64{} // to the person where the walk began
	for start := range open {
		id := start
		for {
			if _, ok := open[id]; !ok || seen[id] != 0 && seen[id] != start {
				break
			}
			if seen[id] == start {
				for first := id; ; {
					all = append(all, id)
					if id = open[id].manager; id == first {
						break
					}
				}
				break
			}
			seen[id] = start
			id = open[id].manager
		}
	}
	return all
}

// setManager sets one manager, unless that would be a circle now.
func (r *running) setManager(ctx context.Context, id int64, w waiting) (bool, error) {
	d := &r.done[w.at]
	ok, err := r.Employees.History.SetManager(ctx, r.tx, id, d.day, d.job, w.manager)
	if err != nil || !ok {
		return false, err
	}
	p := &r.result.People[w.at]
	if p.What == same {
		p.What = changed
	}
	name := func(id int64) *string {
		if id == 0 {
			return nil
		}
		name := shownName(r.people.byID[id])
		return &name
	}
	d.about = append(d.about, manager+" "+r.ref(w.was)+" "+r.ref(w.manager))
	p.Changes = append(p.Changes, Change{manager, name(w.was), name(w.manager)})
	return true, nil
}
