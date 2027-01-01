package bamboohr

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/occupysaas/serenehr/internal/fields"
)

// Option is a choice of a list.
type Option struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// Field is a field or a column that an account has.
type Field struct {
	// Key is BambooHR's id. It stays the same when the label changes.
	Key string `json:"key"`
	// Name is what BambooHR's API calls it. It is the key if it has no other name.
	Name  string `json:"name"`
	Label string `json:"label"`
	Type  string `json:"type"`
	// Listed says that it comes with the list of people. Others take a request for each person.
	Listed bool `json:"listed"`
	// Options are nil if they aren't known.
	Options []Option `json:"options"`
	// Never says that SereneHR doesn't take it.
	Never bool `json:"never"`
}

// Table is a table that an account has.
type Table struct {
	Name    string  `json:"name"`
	Label   string  `json:"label"`
	Columns []Field `json:"columns"`
	// Dated says that its rows have a day from which they count.
	Dated bool `json:"dated"`
	Never bool `json:"never"`
}

// Person is somebody in the account. A name that isn't in Values wasn't in the answer, and nil
// is an empty value. Others are a string or a []string.
type Person struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"values"`
	// Held are the names that BambooHR says it kept back from this key.
	Held []string `json:"held"`
}

// Row is a row of a table. Values are as those of a Person.
type Row struct {
	ID     string         `json:"id"`
	Person string         `json:"person"`
	Values map[string]any `json:"values"`
}

// Our own fields aren't encrypted, and these would do the most harm in the wrong hands.
var (
	neverFields = []string{"ssn", "sin", "nin", "nationalid", "ein"}
	neverTables = []string{"employeecreditcards", "employeepassports"}
)

// ManagerIDs are columns that can have BambooHR's id of a manager. They always come along.
var ManagerIDs = []string{"reportsToId", "supervisorId", "supervisorEid"}

// NeverField says whether SereneHR doesn't take a field or column by BambooHR's name.
func NeverField(name string) bool { return slices.Contains(neverFields, strings.ToLower(name)) }

// NeverTable says whether SereneHR doesn't take a table by BambooHR's name.
func NeverTable(name string) bool { return slices.Contains(neverTables, strings.ToLower(name)) }

// listName is what "list employees" calls a field that "list fields" calls name, or "". The two
// differ, as in addressLine1 and address1. Our fields know both.
func listName(name string) string {
	if slices.Contains(ListNames, name) {
		return name
	}
	if f := fields.Find(name); f != nil {
		for _, other := range append([]string{f.Name}, f.Also...) {
			if slices.Contains(ListNames, other) {
				return other
			}
		}
	}
	return ""
}

// These come with the list of people whatever was chosen, or if a table was. They say who left,
// who the manager is, and what counts today if the rows of a table can't be read.
var (
	always  = []string{"status", "terminationDate"}
	current = map[string][]string{
		"jobInfo": {"jobInformationEffectiveDate", "jobTitleName", "departmentName", "divisionName", "locationName", "reportsToId", "reportsToName"},
		"compensation": {"compensationEffectiveDate", "payRate", "payType", "paidPer", "compensationChangeReason",
			"compensationComment"},
		"employmentStatus": {"employmentStatusEffectiveDate", "employmentStatusName", "terminationType", "terminationReason", "employmentStatusComment"},
	}
)

// value is something from an answer in our form: nil, a string or a []string.
func value(from any) (any, bool) {
	switch from := from.(type) {
	case nil:
		return nil, true
	case string:
		// The second is how BambooHR writes a day that isn't there.
		if strings.TrimSpace(from) == "" || from == "0000-00-00" {
			return nil, true
		}
		return from, true
	case json.Number:
		return from.String(), true
	case bool:
		return strconv.FormatBool(from), true
	case []any:
		all := []string{}
		for _, one := range from {
			one, ok := value(one)
			if !ok {
				return nil, false
			}
			switch one := one.(type) {
			case string:
				all = append(all, one)
			case []string:
				return nil, false
			}
		}
		if len(all) == 0 {
			return nil, true
		}
		return all, true
	case map[string]any:
		amount, ok := value(from["value"])
		currency, _ := from["currency"].(string)
		text, isText := amount.(string)
		if !ok || amount != nil && !isText || len(from) != 2 {
			return nil, false
		}
		if amount == nil {
			return nil, true
		}
		return strings.TrimSpace(text + " " + currency), true
	}
	return nil, false
}

// text is an id or a name, which can be a number.
func text(from any) string {
	one, _ := value(from)
	text, _ := one.(string)
	return text
}

// readable makes a label from a name: employeeEducation is "Employee education".
func readable(name string) string {
	var label strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			label.WriteRune(' ')
			r = unicode.ToLower(r)
		} else if i == 0 {
			r = unicode.ToUpper(r)
		}
		label.WriteRune(r)
	}
	return label.String()
}

type described struct {
	ID    any    `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Alias any    `json:"alias"`
}

func (d described) field(options map[string][]Option) Field {
	f := Field{Key: text(d.ID), Name: text(d.Alias), Label: d.Name, Type: d.Type}
	if f.Name == "" {
		f.Name = f.Key
	}
	f.Options, f.Never = options[f.Key], NeverField(f.Name)
	return f
}

// layout reads what fields and tables there are.
func (c *Client) layout(ctx context.Context, site, key string) ([]Field, []Table, error) {
	var fieldList []described
	if err := c.get(ctx, site, key, "v1/meta/fields", nil, &fieldList); err != nil {
		return nil, nil, err
	}
	var tableList []struct {
		Alias  string      `json:"alias"`
		Fields []described `json:"fields"`
	}
	if err := c.get(ctx, site, key, "v1/meta/tables", nil, &tableList); err != nil {
		return nil, nil, err
	}
	var lists []struct {
		FieldID any `json:"fieldId"`
		Options []struct {
			ID       any `json:"id"`
			Name     any `json:"name"`
			Archived any `json:"archived"`
		} `json:"options"`
	}
	// Choices can do without: those that people have are in their values.
	if err := c.get(ctx, site, key, "v1/meta/lists", nil, &lists); err != nil && reasonOf(err) != "forbidden" && reasonOf(err) != "missing" {
		return nil, nil, err
	}
	options := map[string][]Option{}
	for _, l := range lists {
		all := []Option{}
		for _, o := range l.Options {
			archived := text(o.Archived)
			if name := text(o.Name); name != "" {
				all = append(all, Option{text(o.ID), name, archived == "yes" || archived == "true"})
			}
		}
		options[text(l.FieldID)] = all
	}
	all, tables := []Field{}, []Table{}
	for _, d := range fieldList {
		f := d.field(options)
		f.Listed = listName(f.Name) != ""
		all = append(all, f)
	}
	for _, d := range tableList {
		if d.Alias == "" {
			continue // Nothing could be asked for.
		}
		t := Table{Name: d.Alias, Label: readable(d.Alias), Columns: []Field{}, Never: NeverTable(d.Alias)}
		for _, column := range d.Fields {
			f := column.field(options)
			t.Dated = t.Dated || f.Name == "date"
			t.Columns = append(t.Columns, f)
		}
		tables = append(tables, t)
	}
	return all, tables, nil
}

// people reads a page of the list of people. total is how many there are on all pages.
func (c *Client) people(ctx context.Context, site, key string, names, tables []string, cursor string) (all []Person, next *string, total int, err error) {
	type wanted struct{ ours, theirs string }
	var want []wanted
	for _, name := range names {
		if theirs := listName(name); theirs != "" {
			want = append(want, wanted{name, theirs})
		}
	}
	more := slices.Clone(always)
	for _, table := range tables {
		more = append(more, current[table]...)
	}
	for _, name := range more {
		if !slices.ContainsFunc(want, func(w wanted) bool { return w.ours == name }) {
			want = append(want, wanted{name, name})
		}
	}
	var asked []string
	for _, w := range want {
		if !slices.Contains(asked, w.theirs) {
			asked = append(asked, w.theirs)
		}
	}
	query := url.Values{"fields": {strings.Join(asked, ",")}, "page[limit]": {"250"}}
	if cursor != "" {
		query.Set("page[after]", cursor)
	}
	var answer struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total json.Number `json:"total"`
			Page  struct {
				Next any `json:"nextCursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	if err := c.get(ctx, site, key, "v1/employees", query, &answer); err != nil {
		return nil, nil, 0, err
	}
	if answer.Data == nil {
		return nil, nil, 0, unreadable()
	}
	if total, err = strconv.Atoi(answer.Meta.Total.String()); err != nil {
		return nil, nil, 0, unreadable()
	}
	all = []Person{}
	for _, one := range answer.Data {
		p := Person{ID: text(one["employeeId"]), Values: map[string]any{}, Held: []string{}}
		held, _ := one["_restrictedFields"].([]any)
		for _, w := range want {
			from, came := one[w.theirs]
			if slices.Contains(held, any(w.theirs)) {
				p.Held = append(p.Held, w.ours)
				continue
			}
			if !came {
				continue
			}
			v, ok := value(from)
			if !ok || p.ID == "" {
				return nil, nil, 0, unreadable()
			}
			p.Values[w.ours] = v
		}
		all = append(all, p)
	}
	if text := text(answer.Meta.Page.Next); text != "" {
		next = &text
	}
	return all, next, total, nil
}

// some takes what was asked for out of an answer.
func some(from map[string]any, names []string) (map[string]any, error) {
	all := map[string]any{}
	for _, name := range names {
		one, came := from[name]
		if !came {
			continue
		}
		v, ok := value(one)
		if !ok {
			return nil, unreadable()
		}
		all[name] = v
	}
	return all, nil
}

// person reads fields that aren't in the list. hidden says that the key may not see the person.
func (c *Client) person(ctx context.Context, site, key, id string, names []string) (values map[string]any, hidden bool, err error) {
	var answer map[string]any
	err = c.get(ctx, site, key, "v1/employees/"+id, url.Values{"fields": {strings.Join(names, ",")}}, &answer)
	if reason := reasonOf(err); reason == "forbidden" || reason == "missing" {
		return map[string]any{}, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	values, err = some(answer, names)
	return values, false, err
}

// rows reads a table for everyone. more are the names of columns that came and weren't asked
// for: which ones a table really has isn't always as the list of tables says.
func (c *Client) rows(ctx context.Context, site, key, table string, columns []string) (all []Row, more []string, hidden bool, err error) {
	all, more = []Row{}, []string{}
	var answer []map[string]any
	err = c.get(ctx, site, key, "v1/employees/all/tables/"+table, nil, &answer)
	if reason := reasonOf(err); reason == "forbidden" || reason == "missing" {
		return all, more, true, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	columns = append(slices.Clone(columns), ManagerIDs...)
	columns = append(columns, "date")
	for _, one := range answer {
		row := Row{ID: text(one["id"]), Person: text(one["employeeId"])}
		if row.ID == "" || row.Person == "" {
			return nil, nil, false, unreadable()
		}
		if row.Values, err = some(one, columns); err != nil {
			return nil, nil, false, err
		}
		for name := range one {
			if name != "id" && name != "employeeId" && !slices.Contains(columns, name) && !slices.Contains(more, name) && !NeverField(name) {
				more = append(more, name)
			}
		}
		all = append(all, row)
	}
	slices.Sort(more)
	return all, more, false, nil
}
