package imports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Choices are what the person chose for a file.
type Choices struct {
	// Columns has a target for each column, or "".
	Columns []string `json:"columns"`
	// Dates is ymd, dmy or mdy, and Decimal "." or ",". Empty is to find out.
	Dates   string `json:"dates"`
	Decimal string `json:"decimal"`
	// Day is when changes to job, pay and status count from if the file doesn't say. Empty is today.
	Day string `json:"day"`
	// Values says what to do with choices that we don't have, by field and value.
	Values map[string]map[string]Value `json:"values"`
	// SameName adds people who are new, but have the name of someone who is here.
	SameName bool `json:"sameName"`
	// Seen is the digest of the preview that the person saw.
	Seen string `json:"seen"`
}

// Value is what to do with a choice that we don't have. The zero one leaves it out.
type Value struct {
	Use string `json:"use"`
	Add bool   `json:"add"`
	// Ends is for a new employment status: whoever has it doesn't work here anymore.
	Ends bool `json:"ends"`
}

// Result is what an import does, or would do.
type Result struct {
	Added   int       `json:"added"`
	Changed int       `json:"changed"`
	Same    int       `json:"same"`
	LeftOut int       `json:"leftOut"`
	People  []Person  `json:"people"`
	Unclear []Unclear `json:"unclear"`
	// Made is what is new here, from a BambooHR account.
	Made []Made `json:"made,omitempty"`
	// Linked says that it notes which of BambooHR's things ours are, also if nobody changes.
	Linked bool `json:"linked,omitempty"`
	// Erased is what doesn't come back, from a BambooHR account.
	Erased *Erased `json:"erased,omitempty"`
	Digest string  `json:"digest"`
}

// What happens to a person.
const (
	added   = "added"
	changed = "changed"
	same    = "same"
	leftOut = "leftOut"
)

// Person is what happens to the person of one line.
type Person struct {
	Line     int       `json:"line"`
	Name     string    `json:"name"`
	What     string    `json:"what"`
	Changes  []Change  `json:"changes"`
	Problems []Problem `json:"problems"`
	// Cells are only there for who is left out, to correct them.
	Cells []string `json:"cells,omitempty"`
	// Source is BambooHR's id, and Rows are what happens to rows of tables from there.
	Source string      `json:"source,omitempty"`
	Rows   []RowChange `json:"rows,omitempty"`
}

// RowChange is what happens to one row of a table. Date is empty in a table without days.
type RowChange struct {
	Table    string    `json:"table"`
	Date     string    `json:"date"`
	What     string    `json:"what"`
	Changes  []Change  `json:"changes"`
	Problems []Problem `json:"problems"`
	id       int64     // our row, or 0
}

// Change is a value before and after.
type Change struct {
	Field string  `json:"field"`
	From  *string `json:"from"`
	To    *string `json:"to"`
}

// Problem says with a code what is wrong with a value. The interface has the words.
type Problem struct {
	Field string `json:"field"`
	Code  string `json:"code"`
	Value string `json:"value"`
}

// Unclear is something that the person has to choose.
type Unclear struct {
	// What is choice, dates or decimal. Field is only there for a choice.
	What  string `json:"what"`
	Field string `json:"field"`
	// Value is the choice, or an example.
	Value string `json:"value"`
	// People is how many have it.
	People int `json:"people"`
}

// errChanged says that an import would do something else than what the person saw.
var errChanged = errors.New("the result isn't the one that was seen")

// longest is how long an import can take. The server ends an answer after 5 minutes.
const longest = 4 * time.Minute

// column is a column of the file that is used.
type column struct {
	at     int
	target string
	// field is nil for a target of our own.
	field *fields.Field
}

type option struct {
	id       string
	name     string
	archived bool
	// ends is for an employment status: whoever has it doesn't work here anymore.
	ends bool
}

// running is one import at work.
type running struct {
	*Service
	v  *access.Viewer
	tx pgx.Tx
	// account is nil for a file.
	account *account
	t       *Table
	c       Choices
	columns []column
	at      map[string]int // the column of a target
	keep    bool
	// dates and decimal are how a target's column is written, or empty if that isn't clear.
	dates, decimal map[string]string
	people         index
	options        map[string][]option          // by list, for those that the company makes itself
	choices        map[string]map[string]string // by field, what a choice can be called, in lower case
	// optionsBefore are the choices of a list before the person at hand added one.
	optionsBefore map[string][]option
	lookup        *fields.ValueLookup
	opened        access.Opened
	unclear       map[Unclear]int  // with People 0, to its place in result.Unclear
	asked         map[Unclear]bool // what is unclear about the person at hand
	done          []done           // for each line
	lines         map[int64]int    // of those whom this import added
	result        Result
}

// run does an import, or only a preview of it if keep is false. Both are the same code in a
// transaction, which a preview takes back.
func (s *Service) run(ctx context.Context, r *running) (*Result, error) {
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	result, err := s.inTransaction(ctx, r)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil {
		return nil, httpapi.Fail(http.StatusServiceUnavailable, "This import takes too long. Split the file, or try again when fewer people are working.")
	}
	return result, err
}

func (s *Service) inTransaction(ctx context.Context, r *running) (*Result, error) {
	r.unclear, r.choices, r.lines = map[Unclear]int{}, map[string]map[string]string{}, map[int64]int{}
	r.dates, r.decimal = map[string]string{}, map[string]string{}
	source := "bamboohr"
	if r.account == nil {
		source = "file"
		if err := r.check(); err != nil {
			return nil, err
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	r.tx = tx
	var free bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext('serenehr.import'))").Scan(&free); err != nil {
		return nil, err
	}
	if !free {
		return nil, httpapi.Fail(http.StatusConflict, "Another import is running.")
	}
	// Nobody knows when the rows that come were made: see made_here in migration 0025.
	if _, err := tx.Exec(ctx, "SELECT set_config('serenehr.importing', 'on', true)"); err != nil {
		return nil, err
	}
	if r.account != nil {
		if err := r.prepare(ctx); err != nil {
			return nil, err
		}
		if err := r.check(); err != nil {
			return nil, err
		}
	}
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	if err := r.checkValues(); err != nil {
		return nil, err
	}
	if err := r.all(ctx); err != nil {
		return nil, err
	}
	if r.account != nil {
		r.account.public(&r.result)
	}
	if r.account != nil && r.account.ids != nil {
		r.result.Linked = r.result.Linked || r.account.ids.changed()
	}
	if r.result.Digest, err = r.digest(); err != nil {
		return nil, err
	}
	seen := r.c.Seen
	if r.account != nil {
		seen = r.account.c.Seen
	}
	stale := false
	if r.account != nil && r.keep {
		if stale, err = r.account.erased.stale(ctx, tx); err != nil {
			return nil, err
		}
	}
	// Without the entries about what was opened there must be no answer.
	if !r.keep || stale || seen != r.result.Digest {
		if err := tx.Rollback(ctx); err != nil {
			return nil, err
		}
		if err := r.opened.Save(ctx, s.DB, r.v); err != nil {
			return nil, err
		}
		if r.keep {
			return &r.result, errChanged
		}
		return &r.result, nil
	}
	if r.account != nil {
		if err := r.account.ids.save(ctx, tx); err != nil {
			return nil, err
		}
	}
	matched := map[string]string{}
	for _, one := range r.columns {
		if r.account != nil {
			break
		}
		if name := r.t.Header[one.at]; name != "" {
			matched[name] = one.target
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO imports (user_id, added, changed, same, left_out, columns, source) VALUES ($1, $2, $3, $4, $5, $6, $7)",
		r.v.User.ID, r.result.Added, r.result.Changed, r.result.Same, r.result.LeftOut, matched, source); err != nil {
		return nil, err
	}
	if err := r.opened.Save(ctx, tx, r.v); err != nil {
		return nil, err
	}
	return &r.result, tx.Commit(ctx)
}

// digest tells one result from another. The choices are in it because not all that they do
// can be seen in people, such as whether a new status ends the employment. So are the ids of
// whom it is about, because two people can have the same name.
func (r *running) digest() (string, error) {
	var choices, read any
	if r.account != nil {
		// What is made and noted can't be seen in people either.
		read = r.account.s
		c := r.account.c
		c.Seen = ""
		choices = c
	} else {
		c := r.c
		c.Seen = ""
		choices = c
	}
	var about [][]string
	for _, d := range r.done {
		about = append(about, d.about)
	}
	text, err := json.Marshal([]any{r.result.People, about, choices, read, r.result.Made, r.result.Erased})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:]), nil
}

// ref is a person for the digest. Whoever is new gets another id in the import than in the
// preview, so they go by their line.
func (r *running) ref(id int64) string {
	if line, ok := r.lines[id]; ok {
		return "line " + strconv.Itoa(line)
	}
	return strconv.FormatInt(id, 10)
}

// mayMatch says whether v may write a target for everyone.
func mayMatch(v *access.Viewer, to string) bool {
	edits := func(name string) bool { return v.Field(0, v.Catalog.Find(name)) == access.Edit }
	switch to {
	case jobDate:
		return edits("jobTitle") || edits("department") || edits("division") || edits("location")
	case payDate:
		return edits("payRate")
	case manager:
		return edits("supervisor")
	case statusDate, "status", "terminationDate":
		return edits("employmentHistoryStatus")
	}
	return edits(to)
}

// matchable are the targets that there are, in the order of the fields.
func matchable(cat *fields.Catalog) []string {
	var all []string
	for _, f := range cat.All() {
		if to := target(f); to != "" && !slices.Contains(all, to) {
			all = append(all, to)
		}
	}
	return all
}

// check looks at the choices that need no database.
func (r *running) check() error {
	wrong := map[string]string{}
	if len(r.c.Columns) != len(r.t.Header) {
		return httpapi.Invalid(map[string]string{"columns": "It must have one entry for each column of the file."})
	}
	known := matchable(r.v.Catalog)
	r.at = map[string]int{}
	forbidden := ""
	for i, to := range r.c.Columns {
		if to == "" {
			continue
		}
		if _, twice := r.at[to]; twice || !slices.Contains(known, to) {
			wrong["columns"] = "Each column needs a field that can be imported, and no field can be there twice."
			continue
		}
		if !mayMatch(r.v, to) {
			forbidden = to
		}
		r.at[to] = i
		one := column{at: i, target: to, field: r.v.Catalog.Find(to)}
		if to == manager {
			one.field = nil
		}
		r.columns = append(r.columns, one)
	}
	if !slices.Contains([]string{"", ymd, dmy, mdy}, r.c.Dates) {
		wrong["dates"] = "It must be ymd, dmy or mdy."
	}
	if !slices.Contains([]string{"", ".", ","}, r.c.Decimal) {
		wrong["decimal"] = "It must be a point or a comma."
	}
	if r.c.Day == "" {
		r.c.Day = r.v.Today
	} else if !fields.ValidDate(r.c.Day) {
		wrong["day"] = "It must be a date such as 2026-12-31."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	if forbidden != "" {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to change "+forbidden+" for everyone.")
	}
	return nil
}

func (r *running) load(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, "SELECT list, id::text, name, archived, ends FROM list_options ORDER BY id")
	if err != nil {
		return err
	}
	r.options = map[string][]option{}
	var list string
	var one option
	if _, err := pgx.ForEachRow(rows, []any{&list, &one.id, &one.name, &one.archived, &one.ends}, func() error {
		r.options[list] = append(r.options[list], one)
		return nil
	}); err != nil {
		return err
	}
	if r.lookup, err = fields.LoadValueLookup(ctx, r.tx, true, true); err != nil {
		return err
	}
	if r.people, err = loadIndex(ctx, r.tx, r.v); err != nil {
		return err
	}

	// How dates and amounts are written follows from the whole column. What was chosen is for
	// the columns that can be read in two ways.
	r.knowRowOptions()
	for at, c := range r.columns {
		if r.account != nil {
			r.dates[c.target], r.decimal[c.target] = ymd, "."
			if from := r.account.fields[at]; c.field.IsList() && c.field.List {
				r.optionsOf(c.field, from.Key, from.Options)
			}
			continue
		}
		var all []string
		for _, line := range r.t.Lines {
			all = append(all, withoutPercent(line.Cells[c.at]))
		}
		r.dates[c.target], r.decimal[c.target] = r.c.Dates, r.c.Decimal
		if order, sure := dateOrder(all); sure {
			r.dates[c.target] = order
		}
		if mark, sure := decimalMark(all); sure {
			r.decimal[c.target] = mark
		}
	}
	return nil
}

// find returns the name of a choice as we write it. An archived one can't be chosen.
func (r *running) find(f *fields.Field, text string) (string, bool) {
	names, ok := r.choices[f.Name]
	if !ok {
		options := f.Options
		if f.List {
			options = nil
			for _, o := range r.options[f.Name] {
				if !o.archived {
					options = append(options, o.name)
				}
			}
		}
		names = map[string]string{}
		// Translations come last: they never hide the name of another choice.
		for _, o := range options {
			names[strings.ToLower(o)] = o
		}
		for _, o := range options {
			for _, name := range choiceNames(o) {
				if names[name] == "" {
					names[name] = o
				}
			}
		}
		r.choices[f.Name] = names
	}
	name, ok := names[strings.ToLower(text)]
	return name, ok
}

// checkValues looks at what was chosen for choices that we don't have.
func (r *running) checkValues() error {
	var lists []column
	for _, c := range r.columns {
		if c.field != nil && c.field.IsList() {
			lists = append(lists, c)
		}
	}
	for _, f := range r.listsOfTables() {
		lists = append(lists, column{target: f.Name, field: f})
	}
	for _, c := range lists {
		for _, value := range r.c.Values[c.target] {
			if value.Add && !c.field.List || value.Add && value.Use != "" {
				return httpapi.Invalid(map[string]string{"values": "Nothing can be added to " + c.target + " in this way."})
			}
			if value.Add && !r.v.May(access.ManageLists) {
				return httpapi.Fail(http.StatusForbidden, "You don't have permission to add choices.")
			}
			if value.Use == "" {
				continue
			}
			if _, ok := r.find(c.field, value.Use); !ok {
				return httpapi.Invalid(map[string]string{"values": "The choice to use for " + c.target + " doesn't exist."})
			}
		}
	}
	return nil
}

// chosen is what to do with a choice that we don't have, if that was said.
func (r *running) chosen(f *fields.Field, text string) (Value, bool) {
	all := r.c.Values[f.Name]
	if value, ok := all[text]; ok {
		return value, true
	}
	for name, value := range all {
		if strings.EqualFold(name, text) {
			return value, true
		}
	}
	return Value{}, false
}

// addOption adds a choice to a list. One that was archived can be chosen again, unless it is
// archived where it comes from.
func (r *running) addOption(ctx context.Context, f *fields.Field, name string, ends, archived bool) error {
	var one option
	if err := r.tx.QueryRow(ctx, `INSERT INTO list_options (list, name, ends, archived, archived_at) VALUES ($1, $2, $3, $4, CASE WHEN $4 THEN now() END)
		ON CONFLICT (list, lower(name)) DO UPDATE SET archived = EXCLUDED.archived RETURNING id::text, name, archived, ends`,
		f.Name, name, ends && f.Name == "employmentHistoryStatus", archived).Scan(&one.id, &one.name, &one.archived, &one.ends); err != nil {
		return err
	}
	if _, ok := r.optionsBefore[f.Name]; !ok {
		r.optionsBefore[f.Name] = slices.Clone(r.options[f.Name])
	}
	r.options[f.Name] = append(r.options[f.Name], one)
	r.lookup.Options[one.id] = one.name
	delete(r.choices, f.Name)
	return nil
}

func (r *running) all(ctx context.Context) error {
	r.result.People, r.result.Unclear = make([]Person, 0, len(r.t.Lines)), []Unclear{}
	found, err := r.lock(ctx)
	if err != nil {
		return err
	}
	for i, line := range r.t.Lines {
		r.asked = map[Unclear]bool{}
		r.done = append(r.done, done{id: found[i].id, about: []string{r.ref(found[i].id)}})
		mark := 0
		if r.account != nil {
			mark = len(r.account.ids.undo)
		}
		p, err := r.one(ctx, line, found[i], &r.done[i])
		if err != nil {
			return err
		}
		if a := r.account; a != nil {
			p.Source = a.s.People[i].ID
			switch p.What {
			case leftOut:
				a.ids.back(mark, "")
			case same:
				// New choices don't stay.
				a.ids.back(mark, "choice")
			}
			if p.What != leftOut {
				a.ids.note("person", p.Source, itoa(r.done[i].id), r.done[i].id)
			}
		}
		r.result.People = append(r.result.People, p)
	}
	if err := r.managers(ctx); err != nil {
		return err
	}
	if err := r.reportsTo(ctx); err != nil {
		return err
	}
	for i := range r.result.People {
		p := &r.result.People[i]
		switch p.What {
		case added:
			r.result.Added++
		case changed:
			r.result.Changed++
		case same:
			r.result.Same++
		default:
			r.result.LeftOut++
			p.Changes = []Change{}
			if r.account == nil {
				p.Cells = r.t.Lines[i].Cells
			}
		}
	}
	slices.SortStableFunc(r.result.Unclear, func(a, b Unclear) int {
		place := func(u Unclear) int {
			if u.What == "choice" {
				return r.at[u.Field] - len(r.t.Header)
			}
			return 0
		}
		if n := place(a) - place(b); n != 0 {
			return n
		}
		return strings.Compare(a.What+strings.ToLower(a.Value), b.What+strings.ToLower(b.Value))
	})
	return nil
}

// cell is what a line has for a target, or "".
func (r *running) cell(line Line, target string) string {
	at, ok := r.at[target]
	if !ok || r.account == nil && hidden(line.Cells[at]) {
		return ""
	}
	return line.Cells[at]
}

// lock finds the people of all lines. An import also keeps others from changing them until it is
// over. It looks again after that, because they can have changed while it waited.
func (r *running) lock(ctx context.Context) ([]who, error) {
	found := r.who()
	locked := map[int64]bool{}
	for r.keep {
		var ids []int64
		for _, w := range found {
			if w.id != 0 && !locked[w.id] {
				ids = append(ids, w.id)
				locked[w.id] = true
			}
		}
		if len(ids) == 0 {
			break
		}
		_, err := r.tx.Exec(ctx, "SELECT FROM employees WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE", ids)
		if err != nil {
			return nil, err
		}
		if r.people, err = loadIndex(ctx, r.tx, r.v); err != nil {
			return nil, err
		}
		found = r.who()
	}
	return found, nil
}

// one imports the person of a line. If that isn't possible or changes nothing, nothing of it
// stays, also no new choice.
func (r *running) one(ctx context.Context, line Line, w who, d *done) (Person, error) {
	all := r.tx
	tx, err := all.Begin(ctx)
	if err != nil {
		return Person{}, err
	}
	r.tx, r.optionsBefore = tx, map[string][]option{}
	defer func() {
		r.tx = all
		_ = tx.Rollback(context.WithoutCancel(ctx))
	}()
	p, err := r.try(ctx, line, w, d)
	if err != nil {
		return p, err
	}
	if p.What == added || p.What == changed {
		return p, tx.Commit(ctx)
	}
	for list, before := range r.optionsBefore {
		r.options[list] = before
		delete(r.choices, list)
	}
	return p, nil
}

func (r *running) try(ctx context.Context, line Line, w who, d *done) (Person, error) {
	p := Person{Line: line.Number, What: leftOut, Changes: []Change{}, Problems: []Problem{}}
	first, last := r.cell(line, "firstName"), r.cell(line, "lastName")
	p.Name = strings.TrimSpace(first + " " + last)
	if w.id != 0 && (first == "" || last == "") && r.people.legal {
		p.Name = r.people.byID[w.id].name()
	}
	if w.problem != nil {
		p.Problems = append(p.Problems, *w.problem)
		return p, nil
	}
	if w.id == 0 && !r.c.SameName && first != "" && last != "" && r.people.taken[strings.ToLower(first+" "+last)] {
		p.Problems = append(p.Problems, Problem{"lastName", "sameName", first + " " + last})
	}

	pl := &plan{id: w.id, body: map[string]any{}, kept: map[int]*string{}, days: map[string]string{}, look: map[string]string{}}
	var problems, notes []Problem
	var err error
	if r.account != nil {
		pl.days["jobInfo"] = r.v.Today
	} else if problems, err = r.when(ctx, line, pl); err != nil {
		return p, err
	}
	d.day = pl.days["jobInfo"]
	before := values{}
	if w.id != 0 {
		if before, err = r.values(ctx, w.id, pl.look); err != nil {
			return p, err
		}
	}
	for _, c := range r.columns {
		text := r.cell(line, c.target)
		if was := before[c.target].shown; was != nil && r.emptied(line.Number-1, c.at) {
			// Emptying a field here takes a person.
			notes = append(notes, Problem{c.target, "emptyThere", *was})
			r.opened.Add(r.v, w.id, c.field)
		}
		if text == "" || c.field == nil || slices.Contains(byWhen, c.target) {
			continue
		}
		if r.account != nil && c.field.List {
			from := r.account.fields[c.at]
			kept, problem, err := r.picked(ctx, c.field, from, from.Key, text)
			if err != nil {
				return p, err
			}
			if problem != "" {
				problems = append(problems, Problem{c.target, problem, text})
			} else if kept != nil && !(known{kept, nil}).equal(before[c.target]) {
				pl.kept[c.field.ID] = kept
			}
			continue
		}
		value, problem, err := r.read(ctx, c, text, before[c.target].shown)
		if err != nil {
			return p, err
		}
		if problem != "" {
			problems = append(problems, Problem{c.target, problem, text})
		} else if value != nil {
			pl.body[c.target] = value
		}
	}
	slices.SortStableFunc(problems, func(a, b Problem) int { return r.at[a.Field] - r.at[b.Field] })
	p.Problems = append(p.Problems, problems...)
	if len(p.Problems) > 0 {
		// All that is unclear is asked at once.
		return p, r.askRows(ctx, line.Number-1)
	}
	if w.id != 0 && len(pl.body) == 0 && len(pl.kept) == 0 {
		p.What = same
	} else if err := r.write(ctx, &p, line, pl, before, d); err != nil {
		return p, err
	}
	if p.What == leftOut {
		return p, r.askRows(ctx, line.Number-1)
	}
	if r.account != nil {
		id := d.id
		if err := r.rows(ctx, &p, line.Number-1, id); err != nil {
			return p, err
		}
	}
	if p.What != leftOut {
		p.Problems = append(p.Problems, notes...)
	}
	return p, nil
}

// write adds or changes a person, or does neither if that makes no difference.
func (r *running) write(ctx context.Context, p *Person, line Line, pl *plan, before values, d *done) error {
	tx := r.tx
	var err error
	jobs, end := int64(0), pl.end()
	id := pl.id
	if id == 0 {
		id, err = r.Employees.Add(ctx, tx, r.v, pl.body, pl.days)
	} else {
		if jobs, err = lastJob(ctx, tx, id, d.day); err != nil {
			return err
		}
		if len(pl.body) > 0 {
			err = r.Employees.Change(ctx, tx, r.v, id, pl.body, pl.days)
		}
	}
	if err == nil && len(pl.kept) > 0 {
		err = employees.SetCustom(ctx, tx, guard.At(r.Employees.Company, r.v.Today), id, pl.kept)
	}
	if err == nil && len(end) > 0 {
		err = r.Employees.Change(ctx, tx, r.v, id, end, map[string]string{"employmentStatus": pl.ends})
	}
	var known *httpapi.Error
	if errors.As(err, &known) && len(known.Fields) > 0 {
		p.Problems = r.problems(line, known.Fields)
		return nil
	}
	if err != nil {
		return err
	}
	if pl.ends != "" {
		if ok, err := r.endedOn(ctx, tx, id, pl.ends); err != nil {
			return err
		} else if !ok {
			field := "terminationDate"
			if r.cell(line, field) == "" {
				field = statusDate
			}
			p.Problems = append(p.Problems, Problem{field, "leftBefore", r.cell(line, field)})
			return nil
		}
	}
	after, err := r.values(ctx, id, pl.look)
	if err != nil {
		return err
	}
	changes := map[string]Change{}
	tables := map[string]bool{}
	for _, c := range r.columns {
		if c.field == nil {
			continue
		}
		if was, is := before[c.target], after[c.target]; !was.equal(is) {
			changes[c.target] = Change{c.target, was.shown, is.shown}
			if c.field.Table != nil {
				tables[c.field.Table.Name] = true
			}
			if was.shown != nil {
				r.opened.Add(r.v, id, c.field)
			}
			if c.field.IsPerson() && is.raw != nil {
				other, err := strconv.ParseInt(*is.raw, 10, 64)
				if err != nil {
					return err
				}
				d.about = append(d.about, c.target+" "+r.ref(other))
			}
		}
	}
	for to, table := range dayOf {
		// The day belongs to what changes on it.
		if day := pl.look[table]; tables[table] && r.cell(line, to) != "" {
			changes[to] = Change{to, nil, &day}
		}
	}
	if pl.id != 0 && len(changes) == 0 {
		p.What = same
		return nil
	}
	job, err := lastJob(ctx, tx, id, d.day)
	if err != nil {
		return err
	}
	if job != jobs {
		d.job = job
	}
	if pl.first != nil {
		// There are two rows for the status. The day in the file is the one of the first.
		delete(changes, statusDate)
	}
	for _, c := range r.columns {
		change, ok := changes[c.target]
		if !ok {
			continue
		}
		if c.target == "employmentHistoryStatus" && pl.first != nil {
			p.Changes = append(p.Changes, pl.first...)
			change.From = pl.first[0].To
		}
		p.Changes = append(p.Changes, change)
	}
	p.What = changed
	if pl.id == 0 {
		p.What = added
		r.lines[id] = line.Number
	}
	d.id = id
	return r.people.reload(ctx, r.tx, id, r.lookup)
}

// problems turns what the code that writes people says into ours.
func (r *running) problems(line Line, wrong map[string]string) []Problem {
	var all []Problem
	for name, message := range wrong {
		// A table can call its columns otherwise.
		for _, t := range fields.Tables {
			if c := t.Find(name); c != nil && r.v.Catalog.Find(name) == nil {
				name = c.Field.Name
			}
		}
		all = append(all, Problem{name, code(message), r.cell(line, name)})
	}
	slices.SortFunc(all, func(a, b Problem) int { return strings.Compare(a.Field, b.Field) })
	return all
}

// code is the code for a message about a value.
func code(message string) string {
	switch {
	case strings.HasPrefix(message, "Another employee has"):
		return "taken"
	case message == "It is missing.", message == "It can't be empty.":
		return "missing"
	case strings.HasPrefix(message, "It can have at most"):
		return "tooLong"
	}
	return "wrong"
}

// ask notes that something is unclear, and that one more person has it.
func (r *running) ask(u Unclear) string {
	key := Unclear{What: u.What, Field: u.Field}
	if u.What == "choice" {
		key.Value = strings.ToLower(u.Value)
	}
	if r.asked[key] {
		return "unclear"
	}
	r.asked[key] = true
	at, ok := r.unclear[key]
	if !ok {
		at = len(r.result.Unclear)
		r.unclear[key] = at
		r.result.Unclear = append(r.result.Unclear, u)
	}
	r.result.Unclear[at].People++
	return "unclear"
}

// read turns a cell into a value for the field. nil changes nothing. now is what the person
// has. If something is wrong with the cell, problem has its code.
func (r *running) read(ctx context.Context, c column, text string, now *string) (value any, problem string, err error) {
	f := c.field
	if now != nil && (*now == text || (f.IsList() || f.Type == fields.Email) && strings.EqualFold(*now, text)) {
		// This also keeps a choice that was archived since.
		return nil, "", nil
	}
	switch {
	case f.Type == fields.Date:
		value, problem = r.readDay(c.target, text)
		if problem != "" {
			return nil, problem, nil
		}
		return value, "", nil
	case f.IsMoney():
		value, problem := r.either(c.target, text, "amount", func(mark string) (string, bool) { return readAmount(text, mark, r.currency(text, now)) })
		if problem != "" {
			return nil, problem, nil
		}
		return value, "", nil
	case f.Type == fields.Percentage, f.Type == fields.Int:
		digits, minus := strings.CutPrefix(withoutPercent(text), "-")
		value, problem := r.either(c.target, text, "number", func(mark string) (string, bool) { return readNumber(digits, mark) })
		if problem != "" {
			return nil, problem, nil
		}
		if minus {
			value = "-" + value
		}
		if _, wrong := f.Clean(&value); wrong != "" {
			return nil, "number", nil
		}
		return value, "", nil
	case f.IsPerson():
		id, problem := r.people.find(text)
		if problem != "" {
			return nil, problem, nil
		}
		return strconv.FormatInt(id, 10), "", nil
	case f.Type == fields.MultiList:
		names, problem, err := r.several(ctx, f, text)
		if problem != "" || err != nil || len(names) == 0 {
			return nil, problem, err
		}
		return names, "", nil
	case f.IsList():
		name, problem, err := r.choice(ctx, f, text)
		if problem != "" || err != nil || name == "" {
			return nil, problem, err
		}
		return name, "", nil
	}
	if _, wrong := f.Clean(&text); wrong != "" {
		return nil, code(wrong), nil
	}
	return text, "", nil
}

// currency is for an amount that names none: what the person has, or else the company's.
func (r *running) currency(text string, now *string) string {
	company := r.Employees.Company.Money()
	if now == nil {
		return company
	}
	_, theirs, _ := strings.Cut(*now, " ")
	if theirs == "" || strings.Contains(text, "$") && !slices.Contains(dollars, theirs) {
		return company
	}
	return theirs
}

func withoutPercent(text string) string { return strings.TrimSpace(strings.TrimSuffix(text, "%")) }

// readDay reads a date, or asks how dates are written if this one can be read in two ways.
func (r *running) readDay(target, text string) (day, problem string) {
	if order := r.dates[target]; order != "" {
		day, ok := readDate(text, order)
		if !ok {
			return "", "date"
		}
		return day, ""
	}
	return r.ambiguous(text, "date", "dates", dmy, mdy, func(order string) (string, bool) { return readDate(text, order) })
}

// either reads a number, or asks how they are written if this one can be read in two ways.
func (r *running) either(target, text, problem string, read func(mark string) (string, bool)) (string, string) {
	if mark := r.decimal[target]; mark != "" {
		value, ok := read(mark)
		if !ok {
			return "", problem
		}
		return value, ""
	}
	return r.ambiguous(text, problem, "decimal", ".", ",", read)
}

func (r *running) ambiguous(text, problem, what, one, other string, read func(string) (string, bool)) (string, string) {
	a, okA := read(one)
	b, okB := read(other)
	switch {
	case okA && okB && a != b:
		return "", r.ask(Unclear{What: what, Value: text})
	case okA:
		return a, ""
	case okB:
		return b, ""
	}
	return "", problem
}

// choice finds a choice, or does what was said about one that we don't have. "" leaves it out.
func (r *running) choice(ctx context.Context, f *fields.Field, text string) (name, problem string, err error) {
	return r.choiceOf(ctx, f, text, false)
}

// choiceOf also knows whether a new choice is archived where it comes from.
func (r *running) choiceOf(ctx context.Context, f *fields.Field, text string, archived bool) (name, problem string, err error) {
	if name, ok := r.find(f, text); ok {
		return name, "", nil
	}
	value, ok := r.chosen(f, text)
	switch {
	case !ok:
		return "", r.ask(Unclear{What: "choice", Field: f.Name, Value: text}), nil
	case value.Use != "":
		name, _ = r.find(f, value.Use)
		return name, "", nil
	case !value.Add:
		return "", "", nil
	case utf8.RuneCountInString(text) > 100:
		return "", "tooLong", nil
	case strings.ContainsFunc(text, func(c rune) bool { return c < ' ' }):
		return "", "wrong", nil
	}
	if err := r.addOption(ctx, f, text, value.Ends, archived); err != nil {
		return "", "", err
	}
	return r.options[f.Name][len(r.options[f.Name])-1].name, "", nil
}

// several reads choices with commas between them. A choice can have a comma in its own name.
func (r *running) several(ctx context.Context, f *fields.Field, text string) (names []string, problem string, err error) {
	parts := strings.FieldsFunc(text, func(c rune) bool { return c == ',' || c == ';' || c == '\n' })
	for i := 0; i < len(parts); {
		next := i + 1
		var name string
		for end := len(parts); end > i; end-- {
			if found, ok := r.find(f, strings.TrimSpace(strings.Join(parts[i:end], ","))); ok {
				name, next = found, end
				break
			}
		}
		if name == "" {
			part := strings.TrimSpace(parts[i])
			if part != "" {
				var wrong string
				if name, wrong, err = r.choice(ctx, f, part); err != nil {
					return nil, "", err
				}
				if wrong != "" {
					problem = wrong
				}
			}
		}
		if name != "" {
			names = append(names, name)
		}
		i = next
	}
	return names, problem, nil
}

type known struct {
	// raw tells two values apart, and shown is what people see.
	raw, shown *string
}

func (k known) equal(other known) bool {
	return k.raw == other.raw || k.raw != nil && other.raw != nil && *k.raw == *other.raw
}

// values are what a person has, by target.
type values map[string]known

// values reads what a person has in the fields that are matched, on the days that count.
func (r *running) values(ctx context.Context, id int64, days map[string]string) (values, error) {
	all := values{}
	onDay := map[string][]*fields.Field{}
	custom := map[int]*fields.Field{}
	var ids []int
	for _, c := range r.columns {
		switch f := c.field; {
		case f == nil:
		case f.Custom:
			custom[f.ID] = f
			ids = append(ids, f.ID)
		default:
			day, table := "", ""
			switch {
			case f.Table != nil:
				table = f.Table.Name
			case f.Name == "status", f.Name == "terminationDate":
				table = "employmentStatus"
			}
			if day = days[table]; day == "" {
				day = r.v.Today
			}
			onDay[day] = append(onDay[day], f)
		}
	}
	for day, wanted := range onDay {
		found, err := employees.LoadAll(ctx, r.tx, day, wanted, []int64{id})
		if err != nil {
			return nil, err
		}
		for _, record := range found {
			for name, value := range record.Values {
				all[name] = known{value, value}
			}
		}
	}
	if len(ids) == 0 {
		return all, nil
	}
	rows, err := r.tx.Query(ctx, "SELECT field_id, value FROM custom_field_values WHERE employee_id = $1 AND field_id = ANY($2)", id, ids)
	if err != nil {
		return nil, err
	}
	var field int
	var raw string
	_, err = pgx.ForEachRow(rows, []any{&field, &raw}, func() error {
		value, f := raw, custom[field]
		all[f.Name] = known{&value, r.lookup.FormatStored(f, value)}
		return nil
	})
	return all, err
}
