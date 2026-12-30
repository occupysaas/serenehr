package reports

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Choices say what a list shows. They never have people or values of people, so they mean the
// same for every reader.
type Choices struct {
	Fields []string `json:"fields"`
	// Who is working for those who work here on the day, or all.
	Who string `json:"who"`
	// Day is the one whose values count, or empty for today.
	Day     string   `json:"day"`
	Filters []Filter `json:"filters"`
	// Sort is the name of a field. Without it people are in the order in which they were added.
	Sort string `json:"sort"`
	Down bool   `json:"down"`
}

// Filter is something that has to be true for a person. It has a field and one kind of test.
type Filter struct {
	Field string `json:"field"`
	// Any is for a value from a list: ids for the company's own lists, which can get other
	// names, and names for the others.
	Any []string `json:"any,omitempty"`
	// From and To are for days. Both count, and one of them is enough.
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Contains string `json:"contains,omitempty"`
	Given    *bool  `json:"given,omitempty"`

	field *fields.Field
	// names are the values that Any stands for.
	names []string
}

const (
	mostFilters = 20
	mostOptions = 200
	mostText    = 200
)

// find returns the field with this name, if a list can have it. A photo isn't a value to read,
// and custom table columns belong to multi-row tables rather than single-value employee lists.
func find(cat *fields.Catalog, name string) *fields.Field {
	if f := cat.Find(name); f != nil && f.Name == name && f.Name != "photoUrl" && !(f.Custom && f.Table != nil) {
		return f
	}
	return nil
}

// findAny is like find, but also matches archived standalone custom fields so existing saved
// lists continue to run and keep their filters intact after a custom field is archived.
func findAny(cat *fields.Catalog, name string) *fields.Field {
	if f := cat.FindAny(name); f != nil && f.Name == name && f.Name != "photoUrl" && !(f.Custom && f.Table != nil) {
		return f
	}
	return nil
}

// check says what is wrong with the choices, and finds the fields of the filters.
func (c *Choices) check(cat *fields.Catalog, today string, allowArchived bool) map[string]string {
	lookup := find
	if allowArchived {
		lookup = findAny
	}
	wrong := map[string]string{}
	seen := map[string]bool{}
	for _, name := range c.Fields {
		if lookup(cat, name) == nil || seen[name] {
			wrong["fields"] = "Each must be a field, and only once."
		}
		seen[name] = true
	}
	if len(c.Fields) == 0 {
		wrong["fields"] = "Choose at least one field."
	}
	if c.Who != "working" && c.Who != "all" {
		wrong["who"] = "It must be working or all."
	}
	if c.Day != "" && (!fields.ValidDate(c.Day) || c.Day > today) {
		wrong["day"] = "It must be a date such as 2026-12-31, and not after today."
	}
	if c.Sort != "" && lookup(cat, c.Sort) == nil {
		wrong["sort"] = "It must be a field."
	}
	if len(c.Filters) > mostFilters {
		wrong["filters"] = fmt.Sprintf("There can be at most %d.", mostFilters)
	}
	for i := range c.Filters {
		f := &c.Filters[i]
		if f.field = lookup(cat, f.Field); f.field == nil || !f.fits() {
			wrong["filters"] = "Each needs a field, and one test that fits it."
		}
	}
	return wrong
}

// fits says whether the filter has one test, of the kind that its field can have.
func (f *Filter) fits() bool {
	kinds := 0
	for _, has := range []bool{len(f.Any) > 0, f.From != "" || f.To != "", f.Contains != "", f.Given != nil} {
		if has {
			kinds++
		}
	}
	if kinds != 1 || f.Given != nil {
		return kinds == 1
	}
	switch f.field.Type {
	case fields.List, fields.MultiList, fields.Checkbox:
		return len(f.Any) > 0 && len(f.Any) <= mostOptions
	case fields.Date:
		return (f.From == "" || fields.ValidDate(f.From)) && (f.To == "" || fields.ValidDate(f.To)) && f.From+f.To != ""
	case fields.Money, fields.Dollar, fields.Week:
		return false
	default:
		return f.Contains != "" && utf8.RuneCountInString(f.Contains) <= mostText
	}
}

// matches says whether a record's value passes.
func (f *Filter) matches(p *employees.Record) bool {
	value := p.Values[f.field.Name]
	switch {
	case f.Given != nil:
		return *f.Given == (value != nil)
	case value == nil:
		return false
	case len(f.Any) > 0:
		if f.field.Type == fields.MultiList {
			if raw := p.RawValues[f.field.Name]; raw != "" {
				var ids []string
				if json.Unmarshal([]byte(raw), &ids) == nil {
					for _, id := range ids {
						if slices.Contains(f.Any, id) {
							return true
						}
					}
					return false
				}
			}
			return slices.Contains(f.names, *value)
		}
		return slices.Contains(f.names, *value)
	case f.Contains != "":
		return strings.Contains(strings.ToLower(*value), strings.ToLower(f.Contains))
	default:
		return f.From <= *value && (f.To == "" || *value <= f.To)
	}
}

// list has the people that fit, in order.
type list struct {
	fields []*fields.Field
	people []employees.Record
	// leftOut is how many are missing because the reader may not see a value that decides.
	leftOut int
	// loaded are the fields that whoever is in the list shows: those of the filters too.
	loaded []*fields.Field
	// opened is what the log gets, whatever part is shown: everyone whose sensitive value
	// decided. Otherwise someone could find out a birth date by searching, without an entry.
	opened access.Opened
}

// run finds the people for checked choices.
func (s *Service) run(ctx context.Context, v *access.Viewer, c *Choices) (*list, error) {
	day := cmp.Or(c.Day, v.Today)
	found := &list{}
	for _, name := range c.Fields {
		found.fields = append(found.fields, findAny(v.Catalog, name))
	}
	var deciding []*fields.Field
	for i := range c.Filters {
		f := &c.Filters[i]
		deciding = append(deciding, f.field)
		if f.names = f.Any; !f.field.List || len(f.Any) == 0 {
			continue
		}
		rows, err := s.DB.Query(ctx, "SELECT name FROM list_options WHERE list = $1 AND id::text = ANY($2)", f.field.Name, f.Any)
		if err != nil {
			return nil, err
		}
		if f.names, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, err
		}
	}
	sort := findAny(v.Catalog, c.Sort)
	if sort != nil {
		deciding = append(deciding, sort)
	}
	found.loaded = slices.Clone(found.fields)
	for _, f := range deciding {
		if !slices.Contains(found.loaded, f) {
			found.loaded = append(found.loaded, f)
		}
	}
	people, err := employees.LoadOn(ctx, s.DB, v, day, found.loaded, nil)
	if err != nil {
		return nil, err
	}
	var here map[int64][]stay
	if c.Who == "working" {
		if here, err = s.here(ctx, v); err != nil {
			return nil, err
		}
	}
	for i := range people {
		p := &people[i]
		stays, known := here[p.ID]
		// First, and whatever the other values are: otherwise the number of those left out
		// would tell something about a hidden value.
		if c.Who == "working" && !known || slices.ContainsFunc(deciding, func(f *fields.Field) bool { return p.Can(f) < access.View }) {
			found.leftOut++
			continue
		}
		found.shown(v, *p, deciding)
		if c.Who == "working" && !on(stays, day) || slices.ContainsFunc(c.Filters, func(f Filter) bool { return !f.matches(p) }) {
			continue
		}
		found.people = append(found.people, *p)
	}
	if sort != nil {
		slices.SortStableFunc(found.people, func(a, b employees.Record) int {
			return compare(sort, a.Values[sort.Name], b.Values[sort.Name], c.Down)
		})
	}
	return found, nil
}

// compare orders two values of a field. Missing ones are always last.
func compare(f *fields.Field, a, b *string, down bool) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	result := 0
	switch f.Type {
	case fields.Money, fields.Dollar:
		x, currency, _ := strings.Cut(*a, " ")
		y, other, _ := strings.Cut(*b, " ")
		if result = strings.Compare(currency, other); result == 0 {
			m, _ := new(big.Rat).SetString(x)
			n, _ := new(big.Rat).SetString(y)
			if m != nil && n != nil {
				result = m.Cmp(n)
			}
		}
	case fields.Percentage:
		m, ok1 := new(big.Rat).SetString(*a)
		n, ok2 := new(big.Rat).SetString(*b)
		if ok1 && ok2 {
			result = m.Cmp(n)
		} else {
			result = strings.Compare(strings.ToLower(*a), strings.ToLower(*b))
		}
	default:
		// Numbers such as those of employees come before other text, 9 before 10.
		m, one := new(big.Int).SetString(*a, 10)
		n, two := new(big.Int).SetString(*b, 10)
		switch {
		case one && two:
			result = m.Cmp(n)
		case one:
			result = -1
		case two:
			result = 1
		default:
			result = strings.Compare(strings.ToLower(*a), strings.ToLower(*b))
		}
	}
	if down {
		return -result
	}
	return result
}

// shown notes that the reader gets to know these fields of someone.
func (l *list) shown(v *access.Viewer, p employees.Record, all []*fields.Field) {
	for _, f := range all {
		if p.Values[f.Name] != nil {
			l.opened.Add(v, p.ID, f)
		}
	}
}

type row struct {
	ID     string    `json:"id"`
	Values []*string `json:"values"`
	// Hidden has the places of the values that the reader may not see.
	Hidden []int `json:"hidden"`
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Choices Choices `json:"choices"`
		Page    int     `json:"page"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := body.Choices.check(v.Catalog, v.Today, true)
	if body.Page < 1 || body.Page > 1_000_000 {
		wrong["page"] = "It must be a whole number from 1."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	found, err := s.run(r.Context(), v, &body.Choices)
	if err != nil {
		return err
	}
	people, more := cut(found.people, body.Page)
	for _, p := range people {
		found.shown(v, p, found.fields)
	}
	if err := found.opened.Save(r.Context(), s.DB, v); err != nil {
		return err
	}
	labels := map[string]string{}
	for _, f := range found.fields {
		if f.Custom {
			labels[f.Name] = f.Label
		}
	}
	rows := []row{}
	for i := range people {
		p := &people[i]
		one := row{ID: strconv.FormatInt(p.ID, 10), Hidden: []int{}}
		for at, f := range found.fields {
			one.Values = append(one.Values, p.Values[f.Name])
			if p.Can(f) < access.View {
				one.Hidden = append(one.Hidden, at)
			}
		}
		rows = append(rows, one)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"rows": rows, "total": len(found.people), "leftOut": found.leftOut, "hasMore": more, "labels": labels})
	return nil
}

type option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type choosable struct {
	Name    string   `json:"name"`
	Label   string   `json:"label,omitempty"`
	Group   string   `json:"group"`
	Type    string   `json:"type"`
	Options []option `json:"options"`
}

// section is where the interface shows a field: its group, or the table with its history.
func section(cat *fields.Catalog, f *fields.Field) string {
	for f.Group == "" && f.Table == nil {
		f = cat.Find(f.Needs[0])
	}
	if f.Table != nil {
		return f.Table.Name
	}
	return f.Group
}

// choosable answers with the fields that the reader may see for anyone, and what a filter can
// choose from.
func (s *Service) choosable(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	people, err := employees.Load(r.Context(), s.DB, v, nil, nil)
	if err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), "SELECT list, id::text, name FROM list_options ORDER BY lower(name)")
	if err != nil {
		return err
	}
	options := map[string][]option{}
	var name string
	var o option
	if _, err := pgx.ForEachRow(rows, []any{&name, &o.Value, &o.Label}, func() error {
		options[name] = append(options[name], o)
		return nil
	}); err != nil {
		return err
	}
	all := []choosable{}
	for _, f := range v.Catalog.All() {
		if find(v.Catalog, f.Name) == nil || !v.User.Administrator && !slices.ContainsFunc(people, func(p employees.Record) bool { return p.Can(f) >= access.View }) {
			continue
		}
		label := ""
		if f.Custom {
			label = f.Label
		}
		one := choosable{Name: f.Name, Label: label, Group: section(v.Catalog, f), Type: f.Type, Options: append([]option{}, options[f.Name]...)}
		for _, name := range f.Options {
			one.Options = append(one.Options, option{name, name})
		}
		if f.Type == fields.Checkbox {
			one.Options = append(one.Options, option{"true", "true"}, option{"false", "false"})
		}
		all = append(all, one)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"today": v.Today, "fields": all})
	return nil
}
