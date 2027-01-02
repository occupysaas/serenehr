package imports

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/customfields"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// between is between the choices of a cell, because a choice can have a comma in its name.
const between = "\x1f"

// account is the BambooHR account that an import is about.
type account struct {
	s   *Snapshot
	c   AccountChoices
	ids *ids
	// fields are those of people that are copied, one for each column of the made-up file.
	fields []bamboohr.Field
	tables []copied
	// real are the names here of what is new, by new:<BambooHR's id>, and alias is the way back.
	// Results have the latter, because names and ids here differ from run to run.
	real, alias map[string]string
	// byPerson has the rows by table and person.
	byPerson map[string]map[string][]bamboohr.Row
	// people are the fields that have another employee.
	people []personField
	// fresh are our rows that this import added, as in jobInfo/12.
	fresh map[string]bool
	// placed are our rows for those of BambooHR that this import could write, by their sources.
	placed map[string]int64
	// erased is what was deleted here, and gone are the people who are left out for it.
	erased *erasedSources
	gone   []bamboohr.Person
}

// personField is a field with another employee, and the name of ours.
type personField struct {
	bamboohr.Field
	to string
}

// copied is a table that is copied.
type copied struct {
	from bamboohr.Table
	to   string // the name of ours
	// columns are ours by BambooHR's names, or "date" for the day.
	columns map[string]string
}

// Made is a field, table or column that an import adds.
type Made struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Table is the key of the table of a column.
	Table string `json:"table,omitempty"`
}

// noted is who a line is about if an import has seen this person before, or 0.
func (r *running) noted(line int) int64 {
	if r.account == nil {
		return 0
	}
	id := r.account.ids.all[thing{"person", r.account.s.People[line].ID}].employee
	if r.people.byID[id] == nil {
		return 0
	}
	return id
}

// nameHidden says whether BambooHR didn't give the name of a line's person.
func (r *running) nameHidden(line int) bool {
	if r.account == nil {
		return false
	}
	values := r.account.s.People[line].Values
	_, first := values["firstName"]
	_, last := values["lastName"]
	return !first || !last
}

// emptied says whether a column is empty in BambooHR, and not only missing in its answer.
func (r *running) emptied(line int, at int) bool {
	if r.account == nil {
		return false
	}
	value, came := r.account.s.People[line].Values[r.account.fields[at].Name]
	return came && value == nil
}

// check looks at the choices that need no database.
func (a *account) check(v *access.Viewer) error {
	wrong := map[string]string{}
	bad := func(name, message string) { wrong[name] = message }
	forbidden := ""
	var names []string
	byKey := map[string]bamboohr.Field{}
	for _, f := range a.s.Fields {
		names = append(names, f.Name)
		byKey[f.Key] = f
	}
	seen := map[string]bool{}
	for key, to := range a.c.Fields {
		if to == "" {
			continue
		}
		f, known := byKey[key]
		if _, out := about(f, names); !known || out != "" {
			bad("fields", "It has a field that can't be copied.")
			continue
		}
		if to == makeNew {
			if _, ok := ourType(f.Type, false); !ok {
				bad("fields", "There is no field of this type.")
			} else if !v.User.Administrator {
				forbidden = labelled(f.Label, f.Name)
			}
			continue
		}
		ours := v.Catalog.Find(to)
		switch {
		case ours == nil || ours.Name != to || ours.Table != nil || !ours.Writable() || seen[to]:
			bad("fields", "Each field needs one of SereneHR that can be imported, and no two can have the same.")
		case !mayMatch(v, to):
			forbidden = to
		}
		seen[to] = true
	}
	if !seen["firstName"] || !seen["lastName"] {
		bad("fields", "First and last name have to be copied.")
	}
	tables := map[string]bamboohr.Table{}
	for _, t := range a.s.Tables {
		tables[t.Name] = t
	}
	taken := map[string]bool{}
	for name, choice := range a.c.Tables {
		if choice.To == "" {
			continue
		}
		t, known := tables[name]
		ours := v.Catalog.FindTable(choice.To)
		switch {
		case !known || t.Never || bamboohr.NeverTable(name):
			bad("tables", "It has a table that can't be copied.")
			continue
		case choice.To == makeNew:
			if choice.Kind != fields.HistoryTable && choice.Kind != fields.GridTable {
				bad("tables", "The kind of a new table is history or grid.")
			}
			if !v.User.Administrator {
				forbidden = labelled(t.Label, t.Name)
			}
		case ours == nil || ours.Name != choice.To || taken[choice.To]:
			bad("tables", "Each table needs one of SereneHR, and no two can have the same.")
			continue
		case !editsTable(v, ours):
			forbidden = ours.Name
		}
		taken[choice.To] = true
		if problem := a.checkColumns(v, t, ours, choice); problem != "" {
			bad("tables", problem)
		}
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	if forbidden != "" {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to change "+forbidden+" for everyone.")
	}
	return nil
}

func (a *account) checkColumns(v *access.Viewer, t bamboohr.Table, ours *fields.Table, choice TableChoice) string {
	columns := map[string]bamboohr.Field{}
	for _, c := range t.Columns {
		columns[c.Key] = c
	}
	grid := choice.Kind == fields.GridTable
	if ours != nil {
		grid = ours.IsGrid()
	}
	seen, any := map[string]bool{}, false
	for key, to := range choice.Columns {
		if to == "" {
			continue
		}
		any = true
		c, known := columns[key]
		if !known || c.Never || bamboohr.NeverField(c.Name) {
			return "It has a column that can't be copied."
		}
		if to == makeNew {
			if _, ok := ourType(c.Type, true); !ok || ours != nil && (!ours.Custom || !v.User.Administrator) {
				return "There can't be a new column for " + c.Label + "."
			}
			continue
		}
		if to == "date" && grid || to != "date" && (ours == nil || ours.Find(to) == nil || ours.Find(to).Name != to) || seen[to] {
			return "Each column needs one of the table, and no two can have the same."
		}
		seen[to] = true
	}
	if !any {
		return "A table needs a column that is copied."
	}
	return ""
}

// labelled is a name that a field or table can have here.
func labelled(texts ...string) string {
	for _, text := range texts {
		text = strings.Join(strings.Fields(strings.Map(func(c rune) rune {
			if unicode.IsControl(c) {
				return ' '
			}
			return c
		}, text)), " ")
		if utf8.RuneCountInString(text) > 100 {
			text = strings.TrimSpace(string([]rune(text)[:100]))
		}
		if text != "" {
			return text
		}
	}
	return "BambooHR"
}

// fitting are the choices that a new list can have.
func fitting(all []bamboohr.Option) (some []customfields.Option) {
	for _, o := range all {
		name := strings.TrimSpace(o.Name)
		if name != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsFunc(name, unicode.IsControl) {
			some = append(some, customfields.Option{Name: name, Archived: o.Archived})
		}
	}
	return some
}

// prepare finds out what is known about the account, makes what is new, and turns what was read
// into a file for the code that imports files.
func (r *running) prepare(ctx context.Context) error {
	a := r.account
	other, err := otherSite(ctx, r.tx, a.s.Site)
	if err != nil {
		return err
	}
	if other != "" && a.c.SameSite != "-" {
		if a.c.SameSite != other {
			return httpapi.Invalid(map[string]string{"sameSite": "The people here came from the account " + other + ". It must be that name, or - if it is another company."})
		}
		if _, err := r.tx.Exec(ctx, "UPDATE imported_ids SET site = $1 WHERE site = $2", a.s.Site, other); err != nil {
			return err
		}
		if _, err := r.tx.Exec(ctx, "UPDATE imported_files SET site = $1 WHERE site = $2", a.s.Site, other); err != nil {
			return err
		}
		if _, err := r.tx.Exec(ctx, "UPDATE erased_sources SET site = $1 WHERE site = $2", a.s.Site, other); err != nil {
			return err
		}
		r.result.Linked = true
	}
	if a.ids, err = loadIDs(ctx, r.tx, a.s.Site); err != nil {
		return err
	}
	if !a.c.Gaps && report(r.v, a.s, a.ids.find).Gaps {
		return httpapi.Invalid(map[string]string{"gaps": "Something is missing. It must be true to import nevertheless."})
	}
	r.reuse()
	if err := r.makeAll(ctx); err != nil {
		return err
	}
	if err := r.leaveOut(ctx); err != nil {
		return err
	}

	r.t, r.c = &Table{}, Choices{SameName: a.c.SameName, Values: map[string]map[string]Value{}}
	for field, values := range a.c.Values {
		r.c.Values[cmp.Or(a.real[field], field)] = values
	}
	for _, f := range a.s.Fields {
		to := a.c.Fields[f.Key]
		if to == "" {
			continue
		}
		if to == makeNew {
			to = a.real["new:"+f.Key]
		}
		if r.v.Catalog.Find(to).IsPerson() {
			// They come when everyone is here.
			a.people = append(a.people, personField{f, to})
			continue
		}
		a.fields = append(a.fields, f)
		r.t.Header, r.c.Columns = append(r.t.Header, f.Label), append(r.c.Columns, to)
	}
	for i, p := range a.s.People {
		line := Line{Number: i + 1}
		for at, f := range a.fields {
			mark := ", "
			if r.v.Catalog.Find(r.c.Columns[at]).Type == fields.MultiList {
				mark = between
			}
			line.Cells = append(line.Cells, inOne(p.Values[f.Name], mark))
		}
		r.t.Lines = append(r.t.Lines, line)
	}
	return nil
}

// reuse puts what an earlier import made in place of what is new again. If its answer was lost,
// the page asks for the same once more, and nothing must be here twice.
func (r *running) reuse() {
	a := r.account
	taken := map[string]bool{}
	for _, to := range a.c.Fields {
		taken[to] = true
	}
	for _, f := range a.s.Fields {
		ours := r.v.Catalog.Find(a.ids.find("field", f.Key))
		if a.c.Fields[f.Key] == makeNew && ours != nil && ours.Custom && ours.Table == nil && !taken[ours.Name] {
			a.c.Fields[f.Key], taken[ours.Name] = ours.Name, true
		}
	}
	tables := map[string]bool{}
	for _, choice := range a.c.Tables {
		tables[choice.To] = true
	}
	for _, t := range a.s.Tables {
		choice := a.c.Tables[t.Name]
		if ours := r.v.Catalog.FindTable(a.ids.find("table", t.Name)); choice.To == makeNew && ours != nil && ours.Custom && ours.Kind == choice.Kind && !tables[ours.Name] {
			choice.To, tables[ours.Name] = ours.Name, true
			a.c.Tables[t.Name] = choice
		}
		if choice.To == "" || choice.To == makeNew {
			continue
		}
		ours, columns := r.v.Catalog.FindTable(choice.To), map[string]bool{}
		for _, to := range choice.Columns {
			columns[to] = true
		}
		for _, c := range t.Columns {
			known := ours.Find(a.ids.find("column", t.Name+"/"+c.Key))
			if choice.Columns[c.Key] == makeNew && known != nil && !columns[known.Name] {
				choice.Columns[c.Key], columns[known.Name] = known.Name, true
			}
		}
	}
}

// inOne is a value as one text.
func inOne(value any, mark string) string {
	switch value := value.(type) {
	case string:
		return strings.TrimSpace(value)
	case []string:
		return strings.Join(value, mark)
	}
	return ""
}

// makeAll adds the new fields, tables and columns.
func (r *running) makeAll(ctx context.Context) error {
	a, makes := r.account, &customfields.Service{DB: r.DB}
	a.fresh, a.placed = map[string]bool{}, map[string]int64{}
	a.real, a.alias = map[string]string{}, map[string]string{}
	made := func(kind, key, ours, label, table string) {
		a.ids.note(kind, key, ours, 0)
		name := "new:" + key
		a.real[name], a.alias[ours] = ours, name
		if table != "" {
			table = "new:" + table
			if a.real[table] == "" {
				table = a.c.Tables[strings.TrimPrefix(table, "new:")].To
			}
		}
		r.result.Made = append(r.result.Made, Made{name, label, table})
	}
	for _, f := range a.s.Fields {
		switch to := a.c.Fields[f.Key]; to {
		case "":
		case makeNew:
			kind, _ := ourType(f.Type, false)
			label := labelled(f.Label, f.Name)
			one, err := makes.CreateField(ctx, r.tx, label, kind, fitting(f.Options))
			if err != nil {
				return err
			}
			made("field", f.Key, one.Name, label, "")
		default:
			a.ids.note("field", f.Key, to, 0)
		}
	}
	for _, t := range a.s.Tables {
		choice := a.c.Tables[t.Name]
		if choice.To == "" {
			continue
		}
		one := copied{from: t, to: choice.To, columns: map[string]string{}}
		var fresh []customfields.NewColumn
		var which []bamboohr.Field
		for _, c := range t.Columns {
			switch to := choice.Columns[c.Key]; to {
			case "":
			case makeNew:
				kind, _ := ourType(c.Type, true)
				fresh = append(fresh, customfields.NewColumn{Label: labelled(c.Label, c.Name), Type: kind, Options: fitting(c.Options)})
				which = append(which, c)
			default:
				one.columns[c.Name] = to
				a.ids.note("column", t.Name+"/"+c.Key, to, 0)
			}
		}
		var columns []customfields.Made
		if choice.To == makeNew {
			label := labelled(choice.Label, t.Label, t.Name)
			table, err := makes.CreateTable(ctx, r.tx, label, choice.Kind, fresh)
			if err != nil {
				return err
			}
			one.to, columns = table.Name, table.Columns
			made("table", t.Name, table.Name, label, "")
		} else {
			a.ids.note("table", t.Name, choice.To, 0)
			ours := r.v.Catalog.FindTable(choice.To)
			for _, c := range fresh {
				column, err := makes.CreateColumn(ctx, r.tx, ours.ID, c)
				if err != nil {
					return err
				}
				columns = append(columns, column)
			}
		}
		for i, c := range columns {
			from := which[i]
			one.columns[from.Name] = c.Alias
			key := t.Name + "/" + from.Key
			made("column", key, c.Name, fresh[i].Label, t.Name)
			a.ids.note("column", key, c.Alias, 0)
		}
		a.tables = append(a.tables, one)
	}
	catalog, err := fields.Load(ctx, r.tx)
	if err != nil {
		return err
	}
	v := *r.v
	v.Catalog = catalog
	r.v = &v
	return nil
}

// optionsOf finds the choices of a field or column by name, where they weren't noted yet.
func (r *running) optionsOf(f *fields.Field, key string, all []bamboohr.Option) {
	for _, o := range all {
		source := key + "/" + o.ID
		if at := r.option(f, func(ours option) bool { return ours.id == r.account.ids.find("choice", source) }); at != nil {
			continue
		}
		name := strings.TrimSpace(o.Name)
		if at := r.option(f, func(ours option) bool { return strings.EqualFold(ours.name, name) }); at != nil {
			r.account.ids.note("choice", source, at.id, 0)
		}
	}
}

func (r *running) option(f *fields.Field, fits func(option) bool) *option {
	all := r.options[f.Name]
	if at := slices.IndexFunc(all, fits); at >= 0 {
		return &all[at]
	}
	return nil
}

// pick finds the choice of ours for one of BambooHR's, whose id there may be known, and also if
// one of them has another name or is archived. It is the id for a list that the company makes,
// else the name. "" leaves it out.
func (r *running) pick(ctx context.Context, f *fields.Field, from bamboohr.Field, key, text string) (picked, problem string, err error) {
	if !f.List {
		name, problem, err := r.choice(ctx, f, text)
		return name, problem, err
	}
	at := slices.IndexFunc(from.Options, func(o bamboohr.Option) bool { return strings.EqualFold(strings.TrimSpace(o.Name), text) })
	source, archived := "", false
	if at >= 0 {
		source, archived = key+"/"+from.Options[at].ID, from.Options[at].Archived
		id := r.account.ids.find("choice", source)
		if ours := r.option(f, func(o option) bool { return o.id == id }); ours != nil {
			return ours.id, "", nil
		}
	}
	named := func(name string) *option {
		return r.option(f, func(o option) bool { return strings.EqualFold(o.name, name) })
	}
	if ours := named(text); ours != nil {
		return ours.id, "", nil
	}
	name, problem, err := r.choiceOf(ctx, f, text, archived)
	if err != nil || problem != "" || name == "" {
		return "", problem, err
	}
	ours := named(name)
	if source != "" {
		r.account.ids.note("choice", source, ours.id, 0)
	}
	return ours.id, "", nil
}

// picked reads the choices of a cell as they are kept. nil leaves the field as it is.
func (r *running) picked(ctx context.Context, f *fields.Field, from bamboohr.Field, key, text string) (kept *string, problem string, err error) {
	parts := []string{text}
	if f.Type == fields.MultiList {
		parts = strings.Split(text, between)
	}
	var all []string
	for _, part := range parts {
		one, wrong, err := r.pick(ctx, f, from, key, strings.TrimSpace(part))
		if err != nil {
			return nil, "", err
		}
		if wrong != "" {
			problem = wrong
		} else if one != "" && !slices.Contains(all, one) {
			all = append(all, one)
		}
	}
	if problem != "" || len(all) == 0 {
		return nil, problem, nil
	}
	if f.Type != fields.MultiList {
		return &all[0], "", nil
	}
	list, err := json.Marshal(all)
	text = string(list)
	return &text, "", err
}

// public puts names that don't differ from run to run into a result.
func (a *account) public(result *Result) {
	name := func(text *string) { *text = cmp.Or(a.alias[*text], *text) }
	value := func(text *string) { *text = strings.ReplaceAll(*text, between, ", ") }
	both := func(changes []Change, problems []Problem) {
		for i := range changes {
			name(&changes[i].Field)
		}
		for i := range problems {
			name(&problems[i].Field)
			value(&problems[i].Value)
		}
	}
	for i := range result.People {
		p := &result.People[i]
		both(p.Changes, p.Problems)
		for j := range p.Rows {
			name(&p.Rows[j].Table)
			both(p.Rows[j].Changes, p.Rows[j].Problems)
		}
	}
	for i := range result.Unclear {
		name(&result.Unclear[i].Field)
	}
}

func (s *Service) previewAccount(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.doAccount(w, r, v, false)
}

func (s *Service) createFromAccount(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.doAccount(w, r, v, true)
}

func (s *Service) doAccount(w http.ResponseWriter, r *http.Request, v *access.Viewer, keep bool) error {
	if err := may(v); err != nil {
		return err
	}
	snapshot, choices, err := readAccount(w, r)
	if err != nil {
		return err
	}
	if choices == nil {
		return httpapi.Invalid(map[string]string{"choices": "It is missing."})
	}
	a := &account{s: snapshot, c: *choices}
	if err := a.check(v); err != nil {
		return err
	}
	return s.answer(w, r, &running{Service: s, v: v, keep: keep, account: a})
}
