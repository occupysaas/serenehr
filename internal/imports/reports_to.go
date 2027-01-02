package imports

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/history"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

const reportsToColumn = "reportsTo"

// others finds the employees that values of BambooHR mean.
type others struct {
	*running
	lines map[string]int   // of the snapshot, by BambooHR's id
	names map[string][]int // the lines of a name in lower case
	// sure says that the names of everyone could be read.
	sure bool
	// listed are the employees who are in the list of people.
	listed map[int64]bool
}

func (r *running) others() *others {
	s := r.account.s
	o := &others{running: r, lines: map[string]int{}, names: map[string][]int{}, listed: map[int64]bool{}, sure: s.Total <= len(s.People) && s.strangers == 0}
	preferred := slices.ContainsFunc(s.Fields, func(f bamboohr.Field) bool { return f.Name == "preferredName" })
	for i, p := range s.People {
		o.lines[p.ID] = i
		if r.result.People[i].What != leftOut {
			o.listed[r.done[i].id] = true
		}
		text := func(name string) string {
			value, came := p.Values[name]
			if !came && (name != "preferredName" || preferred) {
				o.sure = false
			}
			return strings.TrimSpace(inOne(value, " "))
		}
		first, last, nick := text("firstName"), text("lastName"), text("preferredName")
		legal, shown := strings.ToLower(first+" "+last), strings.ToLower(nick+" "+last)
		o.names[legal] = append(o.names[legal], i)
		if nick != "" && shown != legal {
			o.names[shown] = append(o.names[shown], i)
		}
	}
	return o
}

// byID finds an employee by BambooHR's id.
func (o *others) byID(id string) (employee int64, problem string) {
	if n := o.account.ids.all[thing{"person", id}].employee; n != 0 && o.people.byID[n] != nil {
		return n, ""
	}
	if o.account.erased.whole(id) {
		return 0, ""
	}
	if _, there := o.lines[id]; there {
		return 0, "managerLeftOut"
	}
	return 0, "managerUnknown"
}

// find finds an employee by an id or a name.
func (o *others) find(text string) (employee int64, problem string) {
	if digits(text) {
		return o.byID(text)
	}
	if !o.sure {
		return 0, "managerUnsure"
	}
	switch those := o.names[inOrder(text)]; len(those) {
	case 0:
		if o.account.erasedName(inOrder(text)) {
			return 0, ""
		}
		return 0, "managerUnknown"
	case 1:
		if o.account.erasedName(inOrder(text)) {
			// The one who was deleted may be meant.
			return 0, "managerSeveral"
		}
		return o.byID(o.account.s.People[those[0]].ID)
	}
	return 0, "managerSeveral"
}

// still says whether an employee may be the one that a text means, although it wasn't found.
// Somebody else must not stay a manager, because managers see more.
func (o *others) still(employee int64, text string) bool {
	p := o.people.byID[employee]
	if p == nil {
		return false
	}
	names := []string{strings.ToLower(p.name()), strings.ToLower(shownName(p))}
	if !digits(text) {
		return slices.Contains(names, inOrder(text))
	}
	line, there := o.lines[text]
	return there && !o.listed[employee] && slices.ContainsFunc(names, func(name string) bool { return slices.Contains(o.names[name], line) })
}

// jobRow is a row about a job, of anybody here.
type jobRow struct {
	id, employee int64
	starts       string
	manager      int64
	// The rest is only there for a row from BambooHR.
	theirs  bool
	line    int
	to      int64
	text    string // what BambooHR says
	problem string
}

// reportsTo fills in the managers and other employees when everyone is in.
func (r *running) reportsTo(ctx context.Context) error {
	if r.account == nil {
		return nil
	}
	o := r.others()
	for i := range r.result.People {
		if r.result.People[i].What == leftOut {
			continue
		}
		if err := o.inFields(ctx, i); err != nil {
			return err
		}
	}
	for i := range r.account.tables {
		t := &r.account.tables[i]
		ours := r.v.Catalog.FindTable(t.to)
		if ours.Name == "jobInfo" {
			// Also without the managers, because another day can close a circle.
			if err := o.managers(ctx, t); err != nil {
				return err
			}
			continue
		}
		if err := o.inTable(ctx, t, ours); err != nil {
			return err
		}
	}
	return nil
}

// managers decides about the managers of all jobs, looks for circles, and then writes them.
func (o *others) managers(ctx context.Context, t *copied) error {
	rows, err := o.tx.Query(ctx, "SELECT id, employee_id, to_char(starts, 'YYYY-MM-DD'), coalesce(manager_id, 0) FROM job_rows ORDER BY employee_id, starts, id")
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*jobRow, error) {
		var j jobRow
		err := row.Scan(&j.id, &j.employee, &j.starts, &j.manager)
		j.to = j.manager
		return &j, err
	})
	if err != nil {
		return err
	}
	byID, current := map[int64]*jobRow{}, map[int64]*jobRow{}
	for _, j := range all {
		byID[j.id] = j
		if j.starts <= o.v.Today {
			current[j.employee] = j
		}
	}
	name, copies := t.column(reportsToColumn)
	for i, p := range o.account.s.People {
		if o.result.People[i].What == leftOut {
			continue
		}
		employee := o.done[i].id
		theirs := append(slices.Clone(o.account.rowsAbout(t.from.Name, p.ID)), bamboohr.Row{ID: fromNow + p.ID})
		for _, row := range theirs {
			// Only a row that was written: one that is left out keeps its manager too.
			j := byID[o.account.placed[t.from.Name+"/"+row.ID]]
			if j == nil {
				continue
			}
			j.theirs, j.line = true, i
			if !copies {
				continue
			}
			now := current[employee] == j || strings.HasPrefix(row.ID, fromNow)
			o.manager(j, row.Values, p.Values, name.Name, now)
			if j.to == employee {
				j.to, j.problem = j.manager, "managerCircle"
			}
		}
	}
	breakCircles(all, o.v.Today)
	ours := fields.FindTable("jobInfo")
	for _, j := range all {
		if !j.theirs || j.to == j.manager && j.problem == "" {
			continue
		}
		if err := o.setPerson(ctx, j.line, ours, j.id, ours.Find(reportsToColumn), j.to, j.problem, j.text); err != nil {
			return err
		}
	}
	return nil
}

// manager reads whom a row reports to. What isn't in the answer changes nothing.
func (o *others) manager(j *jobRow, row, list map[string]any, name string, now bool) {
	came := false
	try := func(values map[string]any, column string, find func(string) (int64, string)) bool {
		value, there := values[column]
		came = came || there
		text, _ := value.(string)
		if text = strings.TrimSpace(text); text == "" {
			return false
		}
		j.text = text
		if to, problem := find(text); problem == "" {
			j.to = to
		} else {
			j.problem = problem
			if !o.still(j.manager, text) {
				j.to = 0
			}
		}
		return true
	}
	for _, column := range bamboohr.ManagerIDs {
		if try(row, column, o.byID) {
			return
		}
	}
	// Nobody in the list doesn't count against a row whose manager is hidden.
	inRow := came
	if now && try(list, "reportsToId", o.byID) {
		return
	}
	if row != nil {
		came = inRow
	}
	if try(row, name, o.find) {
		return
	}
	if came {
		j.to = 0
	}
}

// breakCircles takes back managers until nobody reports to themselves, today or on a later day.
// all is in the order of employees and days. It returns how many rows it looked at.
func breakCircles(all []*jobRow, today string) (steps int) {
	var later []*jobRow
	for _, j := range all {
		if j.starts > today {
			later = append(later, j)
		}
	}
	slices.SortStableFunc(later, func(a, b *jobRow) int { return strings.Compare(a.starts, b.starts) })
	for again := true; again; {
		again = false
		on, reports := map[int64]*jobRow{}, map[int64]int{} // reports are how many somebody has
		for _, j := range all {
			if steps++; j.starts <= today {
				on[j.employee] = j
			}
		}
		for _, circle := range circlesOf(on) {
			again = refuseLatest(circle) || again
		}
		for _, j := range on {
			steps++
			reports[j.to]++
		}
		for from := 0; from < len(later); {
			to := from
			var moved []*jobRow
			for ; to < len(later) && later[to].starts == later[from].starts; to++ {
				steps++
				j, was := later[to], int64(0)
				if before := on[j.employee]; before != nil {
					was = before.to
					reports[was]--
				}
				on[j.employee] = j
				reports[j.to]++
				if j.to != was {
					moved = append(moved, j)
				}
			}
			from = to
			// A new circle goes through somebody who has another manager since this day.
			for _, one := range moved {
				j := on[one.employee]
				if j.to == 0 || reports[j.employee] == 0 {
					continue
				}
				circle := circleFrom(on, j)
				if steps += len(circle); on[circle[len(circle)-1].to] != j {
					continue
				}
				for _, one := range circle {
					reports[one.to]--
				}
				again = refuseLatest(circle) || again
				for _, one := range circle {
					reports[one.to]++
				}
			}
		}
	}
	return steps
}

// circleFrom goes from a row to those of the managers above, until there is none or it comes to
// one that it has seen.
func circleFrom(on map[int64]*jobRow, j *jobRow) (path []*jobRow) {
	seen := map[int64]bool{}
	for j != nil && !seen[j.employee] {
		seen[j.employee] = true
		path = append(path, j)
		j = on[j.to]
	}
	return path
}

// circlesOf finds who reports to themselves through others.
func circlesOf(on map[int64]*jobRow) (all [][]*jobRow) {
	seen := map[int64]int64{} // to where the walk began
	for start := range on {
		var path []*jobRow
		id := start
		for on[id] != nil && on[id].to != 0 && seen[id] == 0 {
			seen[id] = start
			path = append(path, on[id])
			id = on[id].to
		}
		if seen[id] != start {
			continue
		}
		if at := slices.IndexFunc(path, func(j *jobRow) bool { return j.employee == id }); at >= 0 {
			all = append(all, path[at:])
		}
	}
	return all
}

// refuseLatest gives the latest rows of a circle what they had before, or nobody if it was there
// already. Each row can only lose its manager twice, so this comes to an end.
func refuseLatest(circle []*jobRow) bool {
	pick := func(fits func(*jobRow) bool) (some []*jobRow) {
		day := ""
		for _, j := range circle {
			if j.theirs && fits(j) {
				day = max(day, j.starts)
			}
		}
		for _, j := range circle {
			if j.theirs && fits(j) && j.starts == day {
				some = append(some, j)
			}
		}
		return some
	}
	some := pick(func(j *jobRow) bool { return j.to != j.manager })
	back := len(some) > 0
	if !back {
		some = pick(func(*jobRow) bool { return true })
	}
	for _, j := range some {
		j.problem = "managerCircle"
		if j.to = 0; back {
			j.to = j.manager
		}
	}
	return len(some) > 0
}

// inTable fills in the employees in a table of the company's own.
func (o *others) inTable(ctx context.Context, t *copied, ours *fields.Table) error {
	var columns []fields.Column
	for _, c := range ours.Columns {
		if _, ok := t.column(c.Name); ok && c.Field.IsPerson() {
			columns = append(columns, c)
		}
	}
	if len(columns) == 0 {
		return nil
	}
	for i, p := range o.account.s.People {
		rows := o.account.rowsAbout(t.from.Name, p.ID)
		if o.result.People[i].What == leftOut || len(rows) == 0 {
			continue
		}
		here, err := o.Employees.History.Stored(ctx, o.tx, o.done[i].id, ours)
		if err != nil {
			return err
		}
		for _, row := range rows {
			id := o.account.placed[t.from.Name+"/"+row.ID]
			at := slices.IndexFunc(here, func(s history.Stored) bool { return s.ID == id })
			if at < 0 {
				continue
			}
			for c := range columns {
				from, _ := t.column(columns[c].Name)
				value, came := row.Values[from.Name]
				if !came {
					continue
				}
				was := idNumber(here[at].Values[columns[c].Name])
				text, to, problem := inOne(value, ", "), int64(0), ""
				if text != "" {
					if to, problem = o.find(text); problem != "" && o.still(was, text) {
						to = was
					}
				}
				if to == was && problem == "" {
					continue
				}
				if err := o.setPerson(ctx, i, ours, id, &columns[c], to, problem, text); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// setPerson writes an employee into a row and tells it, or only tells what is wrong.
func (o *others) setPerson(ctx context.Context, line int, t *fields.Table, id int64, c *fields.Column, to int64, problem, text string) error {
	employee := o.done[line].id
	here, err := o.Employees.History.Stored(ctx, o.tx, employee, t)
	if err != nil {
		return err
	}
	row := here[slices.IndexFunc(here, func(s history.Stored) bool { return s.ID == id })]
	p := &o.result.People[line]
	at := slices.IndexFunc(p.Rows, func(r RowChange) bool { return r.Table == t.Name && r.id == id })
	if at < 0 {
		// After those of the same table that aren't later.
		at = len(p.Rows)
		for i, one := range p.Rows {
			if one.Table == t.Name && one.Date > row.Date {
				at = i
				break
			}
			if one.Table == t.Name {
				at = i + 1
			}
		}
		p.Rows = slices.Insert(p.Rows, at, RowChange{Table: t.Name, Date: row.Date, What: same, Changes: []Change{}, Problems: []Problem{}, id: id})
	}
	told := &p.Rows[at]
	if problem != "" {
		told.Problems = append(told.Problems, Problem{c.Field.Name, problem, text})
	}
	was := idNumber(row.Values[c.Name])
	if was == to {
		return nil
	}
	told.Changes = append(told.Changes, o.change(line, c.Field, was, to))
	if told.What == same {
		told.What = changed
	}
	if p.What == same {
		p.What = changed
	}
	if delete(row.Values, c.Name); to != 0 {
		row.Values[c.Name] = itoa(to)
	}
	return o.Employees.History.Become(ctx, o.tx, o.v, employee, t, id, row, !o.account.fresh[t.Name+"/"+itoa(id)])
}

// change is one employee instead of another. The digest has their ids.
func (r *running) change(line int, f *fields.Field, was, to int64) Change {
	name := func(id int64) *string {
		if id == 0 {
			return nil
		}
		return r.lookup.FormatStored(f, itoa(id))
	}
	if was != 0 {
		r.opened.Add(r.v, r.done[line].id, f)
	}
	r.done[line].about = append(r.done[line].about, cmp.Or(r.account.alias[f.Name], f.Name)+" "+r.ref(was)+" "+r.ref(to))
	return Change{f.Name, name(was), name(to)}
}

// inFields fills in the employees in a person's own fields.
func (o *others) inFields(ctx context.Context, line int) error {
	p, id := &o.result.People[line], o.done[line].id
	for _, from := range o.account.people {
		value, came := o.account.s.People[line].Values[from.Name]
		if !came {
			continue
		}
		f := o.v.Catalog.Find(from.to)
		var stored string
		if err := o.tx.QueryRow(ctx, "SELECT coalesce((SELECT value FROM custom_field_values WHERE employee_id = $1 AND field_id = $2), '')", id, f.ID).Scan(&stored); err != nil {
			return err
		}
		was, text := idNumber(stored), inOne(value, ", ")
		if text == "" {
			if was != 0 {
				p.Problems = append(p.Problems, Problem{f.Name, "emptyThere", *o.lookup.FormatStored(f, stored)})
				o.opened.Add(o.v, id, f)
			}
			continue
		}
		to, problem := o.find(text)
		if problem != "" {
			p.Problems = append(p.Problems, Problem{f.Name, problem, text})
			continue
		}
		if to == was {
			continue
		}
		p.Changes = append(p.Changes, o.change(line, f, was, to))
		if p.What == same {
			p.What = changed
		}
		stored = strconv.FormatInt(to, 10)
		if err := employees.SetCustom(ctx, o.tx, guard.At(o.Employees.Company, o.v.Today), id, map[int]*string{f.ID: &stored}); err != nil {
			return err
		}
	}
	return nil
}
