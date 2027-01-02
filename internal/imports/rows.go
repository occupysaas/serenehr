package imports

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/history"
)

// What happens to a row, besides added, changed and leftOut.
const (
	// notReturned was imported before and didn't come now.
	notReturned = "notReturned"
	// onlyHere isn't from BambooHR and is later than its last one until today, so it counts.
	onlyHere = "onlyHere"
	// removed was made from today's values, until the real rows came.
	removed = "removed"
)

const statusTable = "employmentStatus"

// Rows that BambooHR doesn't have get an id of ours in place of its number: one is made from
// today's values if the history can't be read, the other from the last day of who left.
const (
	fromNow = "now/"
	fromEnd = "end/"
)

// today has what the list of people says about today for the columns of our tables, and the day
// from which it counts.
var today = map[string]struct {
	day    string
	values map[string]string
}{
	"jobInfo":      {"jobInformationEffectiveDate", map[string]string{"jobTitle": "jobTitleName", "department": "departmentName", "division": "divisionName", "location": "locationName"}},
	"compensation": {"compensationEffectiveDate", map[string]string{"rate": "payRate", "type": "payType", "paidPer": "paidPer", "reason": "compensationChangeReason", "comment": "compensationComment"}},
	statusTable: {"employmentStatusEffectiveDate", map[string]string{"employmentStatus": "employmentStatusName", "terminationType": "terminationType", "terminationReason": "terminationReason",
		"comment": "employmentStatusComment"}},
}

// compared are the columns whose value of today is compared with the list of people.
var compared = map[string][]string{"jobInfo": {"jobTitle", "department", "division", "location"}, "compensation": {"rate"}, statusTable: {"employmentStatus"}}

// place says which of our rows each of theirs is, for the rows of one day. 0 is a new one. linked
// are ours that are known, and here those of the day that aren't linked with any.
func place(theirs []int64, linked map[int64]int64, here []int64) map[int64]int64 {
	all := map[int64]int64{}
	var open []int64
	for _, id := range theirs {
		if all[id] = linked[id]; all[id] == 0 {
			open = append(open, id)
		}
	}
	if len(open) == 1 && len(here) == 1 {
		all[open[0]] = here[0]
	}
	return all
}

// theirRow is a row of BambooHR in our form.
type theirRow struct {
	source string // as in the table imported_ids
	number int64  // BambooHR's id, or 0 for one that we made
	day    string
	values map[string]*string // by our columns, without those that didn't come
	ours   int64
}

func idNumber(text string) int64 {
	n, _ := strconv.ParseInt(text, 10, 64)
	return n
}

// column is BambooHR's column that is copied to one of ours.
func (t *copied) column(ours string) (bamboohr.Field, bool) {
	at := slices.IndexFunc(t.from.Columns, func(c bamboohr.Field) bool { return t.columns[c.Name] == ours })
	if at < 0 {
		return bamboohr.Field{}, false
	}
	return t.from.Columns[at], true
}

// eachList goes through the columns with choices that the company makes.
func (r *running) eachList(do func(f *fields.Field, from bamboohr.Field, key string)) {
	for i := range r.account.tables {
		t := &r.account.tables[i]
		for _, c := range r.v.Catalog.FindTable(t.to).Columns {
			if from, ok := t.column(c.Name); ok && c.Field.IsList() {
				do(c.Field, from, t.from.Name+"/"+from.Key)
			}
		}
	}
}

// listsOfTables are the fields with choices in the tables that are copied.
func (r *running) listsOfTables() (all []*fields.Field) {
	if r.account != nil {
		r.eachList(func(f *fields.Field, _ bamboohr.Field, _ string) { all = append(all, f) })
	}
	return all
}

// knowRowOptions notes which of our choices those of the tables are.
func (r *running) knowRowOptions() {
	if r.account != nil {
		r.eachList(func(f *fields.Field, from bamboohr.Field, key string) {
			if f.List {
				r.optionsOf(f, key, from.Options)
			}
		})
	}
}

// rowsAbout are the rows of a table about a person, by their numbers.
func (a *account) rowsAbout(table, person string) []bamboohr.Row {
	if a.byPerson == nil {
		a.byPerson = map[string]map[string][]bamboohr.Row{}
		for name, rows := range a.s.Rows {
			a.byPerson[name] = map[string][]bamboohr.Row{}
			for _, row := range rows {
				a.byPerson[name][row.Person] = append(a.byPerson[name][row.Person], row)
			}
			for _, some := range a.byPerson[name] {
				slices.SortFunc(some, func(a, b bamboohr.Row) int { return cmp.Compare(idNumber(a.ID), idNumber(b.ID)) })
			}
		}
	}
	return a.byPerson[table][person]
}

// askRows only looks for choices that are unclear in the rows of someone who is left out.
func (r *running) askRows(ctx context.Context, line int) error {
	if r.account == nil {
		return nil
	}
	for i := range r.account.tables {
		t := &r.account.tables[i]
		for _, row := range r.account.rowsAbout(t.from.Name, r.account.s.People[line].ID) {
			if _, _, err := r.read1(ctx, t, row.Values); err != nil {
				return err
			}
		}
	}
	return nil
}

// read1 puts the values of a row in our form. Those of other employees come when everyone is in.
func (r *running) read1(ctx context.Context, t *copied, from map[string]any) (values map[string]*string, problems []Problem, err error) {
	values = map[string]*string{}
	for _, c := range r.v.Catalog.FindTable(t.to).Columns {
		column, ok := t.column(c.Name)
		if !ok || c.Field.IsPerson() {
			continue
		}
		value, came := from[column.Name]
		if !came {
			continue
		}
		mark := ", "
		if c.Field.Type == fields.MultiList {
			mark = between
		}
		text := inOne(value, mark)
		switch {
		case text == "":
			values[c.Name] = nil
			continue
		case c.Field.IsList():
			kept, problem, err := r.picked(ctx, c.Field, column, t.from.Name+"/"+column.Key, text)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				problems = append(problems, Problem{c.Field.Name, problem, text})
			} else if kept != nil {
				values[c.Name] = kept
			}
			continue
		case c.Field.Type == fields.Percentage:
			text = withoutPercent(text)
		}
		values[c.Name] = &text
	}
	return values, problems, nil
}

// day is from when a row counts, or "".
func (t *copied) day(values map[string]any) string {
	name := "date"
	if c, ok := t.column("date"); ok {
		name = c.Name
	}
	day, _ := values[name].(string)
	return strings.TrimSpace(day)
}

// tableRun is one table of one person at work.
type tableRun struct {
	*running
	p        *Person
	t        *copied
	ours     *fields.Table
	person   string // BambooHR's id
	employee int64
	here     []history.Stored
	wrote    bool
}

// rows copies the tables of a person, after the person's own fields.
func (r *running) rows(ctx context.Context, p *Person, line int, employee int64) error {
	person := r.account.s.People[line]
	wrote, hasStatus := false, false
	for i := range r.account.tables {
		told := len(p.Rows)
		x := &tableRun{running: r, p: p, t: &r.account.tables[i], person: person.ID, employee: employee}
		x.ours = r.v.Catalog.FindTable(x.t.to)
		if r.account.erased.kinds(person.ID)[kindOfTable(x.ours)] {
			continue
		}
		if err := x.copy(ctx, person.Values); err != nil {
			return err
		}
		if x.ours.Name == statusTable {
			hasStatus = true
			if err := x.left(ctx, person.Values); err != nil {
				return err
			}
		}
		x.compare(person.Values)
		slices.SortStableFunc(p.Rows[told:], func(a, b RowChange) int { return strings.Compare(a.Date, b.Date) })
		wrote = wrote || x.wrote
	}
	if !hasStatus {
		// Whoever left there doesn't work here either, also if the history isn't copied.
		x := &tableRun{running: r, p: p, t: &copied{from: bamboohr.Table{Name: statusTable}, to: statusTable}, person: person.ID, employee: employee}
		x.ours = fields.FindTable(statusTable)
		if err := x.left(ctx, person.Values); err != nil {
			return err
		}
		wrote = wrote || x.wrote
	}
	switch {
	case slices.ContainsFunc(p.Problems, func(p Problem) bool { return p.Code != "differs" }):
		p.What, p.Rows = leftOut, nil
	case wrote && p.What == same:
		p.What = changed
	}
	return nil
}

func (x *tableRun) load(ctx context.Context) (err error) {
	x.here, err = x.Employees.History.Stored(ctx, x.tx, x.employee, x.ours)
	return err
}

func (x *tableRun) row(id int64) *history.Stored {
	if at := slices.IndexFunc(x.here, func(s history.Stored) bool { return s.ID == id }); at >= 0 {
		return &x.here[at]
	}
	return nil
}

// linked is our row for one of BambooHR's if it is still here, or 0.
func (x *tableRun) linked(source string) int64 {
	n := x.account.ids.all[thing{"row", source}]
	table, id, _ := strings.Cut(n.ours, "/")
	if n.employee != x.employee || table != x.ours.Name || x.row(idNumber(id)) == nil {
		return 0
	}
	return idNumber(id)
}

func (x *tableRun) link(source string, id int64) {
	x.account.placed[source] = id
	x.account.ids.note("row", source, x.ours.Name+"/"+itoa(id), x.employee)
}

// known are BambooHR's rows of this table that are here, by their sources.
func (x *tableRun) known() map[string]int64 {
	all := map[string]int64{}
	for source := range x.account.ids.rows[x.employee] {
		if strings.HasPrefix(source, x.t.from.Name+"/") {
			if id := x.linked(source); id != 0 {
				all[source] = id
			}
		}
	}
	return all
}

// made says whether a row was made by us and isn't one of BambooHR's.
func (x *tableRun) made(source string) bool {
	rest := strings.TrimPrefix(source, x.t.from.Name+"/")
	return strings.HasPrefix(rest, fromNow) || strings.HasPrefix(rest, fromEnd)
}

func (x *tableRun) copy(ctx context.Context, list map[string]any) error {
	if err := x.load(ctx); err != nil {
		return err
	}
	before := x.known()
	var theirs []*theirRow
	came := map[string]bool{}
	for _, row := range x.account.rowsAbout(x.t.from.Name, x.person) {
		one := &theirRow{source: x.t.from.Name + "/" + row.ID, number: idNumber(row.ID)}
		if !x.ours.IsGrid() {
			one.day = x.t.day(row.Values)
		}
		came[one.source] = true
		if ok, err := x.read(ctx, one, row.Values); err != nil {
			return err
		} else if ok {
			theirs = append(theirs, one)
		}
	}
	now := x.t.from.Name + "/" + fromNow + x.person
	real := slices.ContainsFunc(slices.Collect(maps.Keys(before)), func(s string) bool { return !x.made(s) })
	if len(theirs) == 0 && !real {
		one, err := x.fromList(ctx, list)
		if err != nil {
			return err
		}
		if one != nil {
			one.source = now
			theirs = append(theirs, one)
		}
	}
	slices.SortStableFunc(theirs, func(a, b *theirRow) int { return strings.Compare(a.day, b.day) })
	x.match(theirs, before)
	for _, one := range theirs {
		if err := x.put(ctx, one); err != nil {
			return err
		}
	}
	if id := before[now]; id != 0 && x.replaced(id, theirs) {
		if err := x.take(ctx, now, id); err != nil {
			return err
		}
	}
	if err := x.load(ctx); err != nil {
		return err
	}
	if len(x.account.s.Rows[x.t.from.Name]) > 0 {
		x.others(before, came)
	}
	if x.ours.IsGrid() {
		return nil
	}
	return x.order(ctx)
}

// replaced says whether the real rows have what a row that we made from today's values says. If
// only earlier ones came, it still counts.
func (x *tableRun) replaced(id int64, theirs []*theirRow) bool {
	made := x.row(id)
	var last *theirRow
	for _, one := range theirs {
		if one.number == 0 || one.ours == 0 {
			continue
		}
		if one.day >= made.Date {
			return true
		}
		last = one
	}
	return last != nil && x.Employees.History.Same(x.ours, *made, made.Date, last.values)
}

// read fills a row. false says that it can't be written, which is told.
func (x *tableRun) read(ctx context.Context, one *theirRow, from map[string]any) (bool, error) {
	values, problems, err := x.read1(ctx, x.t, from)
	if err != nil {
		return false, err
	}
	if len(problems) > 0 {
		x.p.Problems = append(x.p.Problems, problems...)
		return false, nil
	}
	one.values = values
	if one.day == "" && !x.ours.IsGrid() {
		problems = append(problems, Problem{"date", "noDay", ""})
	}
	for _, c := range x.ours.Columns {
		if value, came := values[c.Name]; came && value == nil && c.Field.Required {
			problems = append(problems, Problem{c.Field.Name, "noValue", ""})
		}
	}
	if len(problems) > 0 {
		x.tell(0, one.day, leftOut, nil, problems)
		return false, nil
	}
	return true, nil
}

func (x *tableRun) tell(id int64, day, what string, changes []Change, problems []Problem) {
	x.p.Rows = append(x.p.Rows, RowChange{Table: x.ours.Name, Date: day, What: what, Changes: append([]Change{}, changes...), Problems: append([]Problem{}, problems...), id: id})
}

// fromList makes a row of what the list of people says about today, or nil if it says nothing.
func (x *tableRun) fromList(ctx context.Context, list map[string]any) (*theirRow, error) {
	about, ok := today[x.ours.Name]
	if !ok {
		return nil, nil
	}
	values, says := map[string]any{}, false
	for ours, theirs := range about.values {
		if c, ok := x.t.column(ours); ok {
			if value, came := list[theirs]; came {
				values[c.Name] = value
				says = says || value != nil
			}
		}
	}
	if _, ok := x.t.column(reportsToColumn); ok && x.ours.Name == "jobInfo" && list["reportsToId"] != nil {
		says = true // The manager comes when everyone is in.
	}
	if !says {
		return nil, nil
	}
	one := &theirRow{}
	if one.day, _ = list[about.day].(string); one.day == "" {
		if one.day, _ = list["hireDate"].(string); one.day == "" && x.people.byID[x.employee] != nil {
			// The day is shown, so it is only for who may see it.
			if hired := x.v.Catalog.Find("hireDate"); x.v.Field(x.employee, hired) >= access.View {
				one.day = x.people.byID[x.employee].hired
				x.opened.Add(x.v, x.employee, hired)
			}
		}
	}
	if ok, err := x.read(ctx, one, values); !ok {
		return nil, err
	}
	return one, nil
}

// match finds out which rows are here already.
func (x *tableRun) match(theirs []*theirRow, known map[string]int64) {
	taken := map[int64]bool{}
	for _, id := range known {
		taken[id] = true
	}
	for _, one := range theirs {
		one.ours = known[one.source]
	}
	if x.ours.IsGrid() {
		// Those that say the most choose first.
		byValues := slices.Clone(theirs)
		slices.SortStableFunc(byValues, func(a, b *theirRow) int { return cmp.Compare(len(b.values), len(a.values)) })
		for _, one := range byValues {
			if one.ours != 0 {
				continue
			}
			var fit []history.Stored
			for _, here := range x.here {
				if !taken[here.ID] && x.Employees.History.Same(x.ours, here, "", one.values) {
					fit = append(fit, here)
				}
			}
			// If they differ in what didn't come, nobody knows which one it is.
			if len(fit) > 0 && !slices.ContainsFunc(fit, func(s history.Stored) bool { return !maps.Equal(s.Values, fit[0].Values) }) {
				one.ours, taken[fit[0].ID] = fit[0].ID, true
			}
		}
		return
	}
	days := map[string][]*theirRow{}
	for _, one := range theirs {
		days[one.day] = append(days[one.day], one)
	}
	for day, some := range days {
		var numbers, here []int64
		linked := map[int64]int64{}
		for _, one := range some {
			numbers = append(numbers, one.number)
			linked[one.number] = one.ours
		}
		for _, row := range x.here {
			if row.Date == day && !taken[row.ID] {
				here = append(here, row.ID)
			}
		}
		which := place(numbers, linked, here)
		for _, one := range some {
			one.ours = which[one.number]
		}
	}
}

// put writes a row and tells what changed.
func (x *tableRun) put(ctx context.Context, one *theirRow) error {
	before := x.row(one.ours)
	// A row that somebody wrote here isn't ours to empty, or to remove when the real ones come.
	borrowed := before != nil && one.number == 0 && x.linked(one.source) == 0
	if borrowed {
		maps.DeleteFunc(one.values, func(_ string, value *string) bool { return value == nil })
	}
	id, does, wrong, err := x.Employees.History.Put(ctx, x.tx, x.v, x.employee, x.ours, one.ours, one.day, one.values)
	if err != nil {
		return err
	}
	if len(wrong) > 0 {
		var missing []Problem
		for _, name := range slices.Sorted(maps.Keys(wrong)) {
			field, value := name, ""
			if c := x.ours.Find(name); c != nil {
				field = c.Field.Name
				if v := one.values[c.Name]; v != nil {
					value = *v
				}
			} else if name == "date" {
				value = one.day
			}
			if problem := code(wrong[name]); problem == "missing" {
				missing = append(missing, Problem{field, "noValue", ""})
			} else {
				x.p.Problems = append(x.p.Problems, Problem{field, problem, value})
			}
		}
		if len(missing) > 0 {
			x.tell(0, one.day, leftOut, nil, missing)
		}
		one.ours = 0
		return nil
	}
	one.ours = id
	if borrowed {
		x.account.placed[one.source] = id
	} else {
		x.link(one.source, id)
	}
	if !does {
		return nil
	}
	x.wrote = true
	if err := x.load(ctx); err != nil {
		return err
	}
	what := changed
	if before == nil {
		what = added
		x.account.fresh[x.ours.Name+"/"+itoa(id)] = true
	}
	x.tell(id, one.day, what, x.differences(before, x.row(id)), nil)
	return nil
}

// differences are between two states of a row, where nil is none. What was here is noted as opened.
func (x *tableRun) differences(before, after *history.Stored) (all []Change) {
	if before != nil && after != nil && before.Date != after.Date {
		all = append(all, Change{"date", &before.Date, &after.Date})
	}
	for _, c := range x.ours.Columns {
		value := func(row *history.Stored) (raw string, shown *string) {
			if row == nil || row.Values[c.Name] == "" {
				return "", nil
			}
			raw = row.Values[c.Name]
			return raw, x.lookup.FormatStored(c.Field, raw)
		}
		was, from := value(before)
		is, to := value(after)
		if was == is {
			continue
		}
		if from != nil {
			x.opened.Add(x.v, x.employee, c.Field)
		}
		all = append(all, Change{c.Field.Name, from, to})
	}
	return all
}

// take removes a row that we made.
func (x *tableRun) take(ctx context.Context, source string, id int64) error {
	row := *x.row(id)
	if err := x.Employees.History.Take(ctx, x.tx, x.v, x.employee, x.ours, id); err != nil {
		return err
	}
	x.account.ids.drop("row", source)
	x.wrote = true
	x.tell(0, row.Date, removed, x.differences(&row, nil), nil)
	return x.load(ctx)
}

// others tells about rows here that BambooHR didn't have this time.
func (x *tableRun) others(before map[string]int64, came map[string]bool) {
	from := map[int64]bool{}
	for _, id := range x.known() {
		from[id] = true
	}
	gone := map[int64]bool{}
	for source, id := range before {
		if !came[source] && !x.made(source) {
			gone[id] = true
		}
	}
	last, count := -1, x.counts(0)
	for i, row := range x.here {
		if from[row.ID] && row.Date <= x.v.Today {
			last = i
		}
		if gone[row.ID] {
			x.tell(row.ID, row.Date, notReturned, nil, nil)
		}
	}
	if x.ours.IsGrid() || len(from) == 0 {
		return
	}
	for i, row := range x.here {
		if i > last && !from[row.ID] && (count == nil || row.Date >= count.Date) {
			x.tell(row.ID, row.Date, onlyHere, nil, nil)
		}
	}
}

// order makes the highest id of a day the one that BambooHR has as the last, because that one
// counts. It can differ if a row was deleted here, or moved to another day.
func (x *tableRun) order(ctx context.Context) error {
	type pair struct {
		source string
		number int64
		row    history.Stored
	}
	days := map[string][]pair{}
	for source, id := range x.known() {
		if x.made(source) {
			continue
		}
		row := x.row(id)
		days[row.Date] = append(days[row.Date], pair{source, idNumber(strings.TrimPrefix(source, x.t.from.Name+"/")), *row})
	}
	now := map[int64]int64{} // where the rows that moved are
	for _, some := range days {
		slices.SortFunc(some, func(a, b pair) int { return cmp.Compare(a.number, b.number) })
		var ids []int64
		for _, one := range some {
			ids = append(ids, one.row.ID)
		}
		slices.Sort(ids)
		for i, one := range some {
			if one.row.ID == ids[i] {
				continue
			}
			if err := x.Employees.History.Become(ctx, x.tx, x.v, x.employee, x.ours, ids[i], one.row, true); err != nil {
				return err
			}
			x.link(one.source, ids[i])
			now[one.row.ID] = ids[i]
		}
	}
	if len(now) == 0 {
		return nil
	}
	for i, told := range x.p.Rows {
		if id := now[told.id]; id != 0 && told.Table == x.ours.Name {
			x.p.Rows[i].id = id
		}
	}
	x.wrote = true
	return x.load(ctx)
}

// counts is the row that counts today, or nil. The one with the id but doesn't count.
func (x *tableRun) counts(but int64) *history.Stored {
	var last *history.Stored
	for i, row := range x.here {
		if row.Date <= x.v.Today && row.ID != but {
			last = &x.here[i]
		}
	}
	return last
}

// left makes sure that whoever left there isn't working here.
func (x *tableRun) left(ctx context.Context, list map[string]any) error {
	if err := x.load(ctx); err != nil {
		return err
	}
	state, _ := list["status"].(string)
	inactive := strings.EqualFold(state, "Inactive")
	if !editsTable(x.v, x.ours) {
		// It says the same whatever is here, because this person may not see that.
		if inactive {
			x.p.Problems = append(x.p.Problems, Problem{"status", "leftSince", state})
		}
		return nil
	}
	source := x.t.from.Name + "/" + fromEnd + x.person
	made := x.linked(source)
	ends := func(row *history.Stored) bool {
		if row == nil {
			return false
		}
		o := x.option(fields.Find("employmentHistoryStatus"), func(o option) bool { return o.id == row.Values["employmentStatus"] })
		return o != nil && o.ends
	}
	another := ends(x.counts(made))
	if another || state != "" && !inactive {
		if made == 0 {
			return nil
		}
		// If another row says the same, nothing is lost.
		if !another {
			if may, err := x.Employees.History.MayTake(ctx, x.tx, x.v, x.employee, x.ours, made); err != nil {
				return err
			} else if !may {
				x.p.Problems = append(x.p.Problems, Problem{"employmentHistoryStatus", "keptHere", x.row(made).Date})
				return nil
			}
		}
		return x.take(ctx, source, made)
	}
	if !inactive {
		return nil
	}
	day, _ := list["terminationDate"].(string)
	if made != 0 && day == "" {
		// The day that we have stays, but a later row here counts.
		x.p.Problems = append(x.p.Problems, Problem{"status", "differs", state})
		return nil
	}
	ended := x.option(fields.Find("employmentHistoryStatus"), func(o option) bool { return o.name == x.ended() })
	if day == "" || ended == nil {
		x.p.Problems = append(x.p.Problems, Problem{"status", "leftSince", state})
		return nil
	}
	end := &theirRow{source: source, day: day, values: map[string]*string{"employmentStatus": &ended.id}, ours: made}
	if err := x.put(ctx, end); err != nil || end.ours == 0 {
		return err
	}
	if !ends(x.counts(0)) {
		// A later row here still counts.
		x.p.Problems = append(x.p.Problems, Problem{"status", "differs", state})
	}
	return nil
}

// compare tells where the history says something else about today than the list of people.
func (x *tableRun) compare(list map[string]any) {
	real := len(x.account.rowsAbout(x.t.from.Name, x.person)) > 0
	for source := range x.known() {
		real = real || !x.made(source)
	}
	if len(compared[x.ours.Name]) == 0 || !real {
		return
	}
	row := x.counts(0)
	if row == nil {
		return
	}
	for _, name := range compared[x.ours.Name] {
		from, ok := x.t.column(name)
		text, _ := list[today[x.ours.Name].values[name]].(string)
		if !ok || text == "" {
			continue
		}
		f := x.ours.Find(name).Field
		fits := false
		if f.List {
			o := x.option(f, func(o option) bool { return o.id == row.Values[name] })
			fits = o != nil && strings.EqualFold(o.name, text)
			for _, their := range from.Options {
				if o != nil && strings.EqualFold(their.Name, text) && x.account.ids.find("choice", x.t.from.Name+"/"+from.Key+"/"+their.ID) == o.id {
					fits = true
				}
			}
			if value, chosen := x.chosen(f, text); chosen && value.Use != "" && o != nil && strings.EqualFold(value.Use, o.name) {
				fits = true
			}
		} else {
			fits = x.Employees.History.Same(x.ours, *row, row.Date, map[string]*string{name: &text})
		}
		if !fits {
			x.p.Problems = append(x.p.Problems, Problem{f.Name, "differs", text})
		}
	}
}
