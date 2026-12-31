package imports

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/customfields"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// makeNew is the target of what isn't here yet.
const makeNew = "new"

// AccountChoices are what the person chose for a BambooHR account.
type AccountChoices struct {
	// Fields has a target of ours for each field's key, or makeNew. "" leaves it out.
	Fields map[string]string `json:"fields"`
	// Tables are by their names.
	Tables map[string]TableChoice `json:"tables"`
	// Values and SameName are as in Choices.
	Values   map[string]map[string]Value `json:"values"`
	SameName bool                        `json:"sameName"`
	// Gaps says to import although something is missing.
	Gaps bool `json:"gaps"`
	// SameSite is the former name of this account, or "-" if the ids here are of another one.
	SameSite string `json:"sameSite"`
	Seen     string `json:"seen"`
}

// TableChoice is what becomes of a table.
type TableChoice struct {
	// To is a table of ours, makeNew, or "" to leave it out.
	To string `json:"to"`
	// Label and Kind are for a new one.
	Label string `json:"label"`
	Kind  string `json:"kind"`
	// Columns has a column of ours for each column's key, "date" for the day, makeNew or "".
	Columns map[string]string `json:"columns"`
}

// Report says what was found and what is missing.
type Report struct {
	People int `json:"people"`
	// Left are those who are inactive.
	Left   int           `json:"left"`
	Fields []FieldReport `json:"fields"`
	Tables []TableReport `json:"tables"`
	// NoName are people whose name is held back, and NoStatus those of whom we can't know
	// whether they left.
	NoName   int `json:"noName"`
	NoStatus int `json:"noStatus"`
	// NotCame is how many more people BambooHR says there are.
	NotCame int `json:"notCame"`
	// Strangers are rows about somebody who didn't come.
	Strangers int `json:"strangers"`
	// NotHere is what an import never has.
	NotHere []string `json:"notHere"`
	// Gaps says whether anything that should have come is missing.
	Gaps      bool           `json:"gaps"`
	Suggested AccountChoices `json:"suggested"`
	// OtherSite is another account whose ids are here, or "".
	OtherSite string `json:"otherSite"`
	// Ours is what something can be matched with.
	Ours Ours `json:"ours"`
}

// Ours are the fields and tables that the person may change for everyone.
type Ours struct {
	// Fields are those of people. Columns are those of the tables, by the names of their fields.
	Fields  []OurField `json:"fields"`
	Columns []OurField `json:"columns"`
	Tables  []OurTable `json:"tables"`
	// CanAdd says whether the person may add choices.
	CanAdd bool `json:"canAdd"`
}

// OurTable is a table that one can be matched with.
type OurTable struct {
	Name string `json:"name"`
	// Label is only there for a table of the company's own.
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
	// Columns are their names with those of their fields.
	Columns []OurColumn `json:"columns"`
}

// OurColumn is a column of a table.
type OurColumn struct {
	Name  string `json:"name"`
	Field string `json:"field"`
}

func (s *Service) ours(ctx context.Context, v *access.Viewer) (Ours, error) {
	all := Ours{Tables: []OurTable{}, CanAdd: v.May(access.ManageLists)}
	var people, columns []*fields.Field
	for _, f := range v.Catalog.All() {
		if f.Table == nil && f.Writable() && mayMatch(v, f.Name) {
			people = append(people, f)
		}
	}
	for _, t := range v.Catalog.Tables() {
		if !editsTable(v, t) {
			continue
		}
		one := OurTable{Name: t.Name, Kind: t.Kind, Columns: []OurColumn{}}
		if t.Custom {
			one.Label = t.Label
		}
		for _, c := range t.Columns {
			one.Columns = append(one.Columns, OurColumn{c.Name, c.Field.Name})
			columns = append(columns, c.Field)
		}
		all.Tables = append(all.Tables, one)
	}
	name := func(f *fields.Field) string { return f.Name }
	var err error
	if all.Fields, err = s.describe(ctx, people, name); err != nil {
		return all, err
	}
	all.Columns, err = s.describe(ctx, columns, name)
	return all, err
}

// FieldReport is about a field or a column.
type FieldReport struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Label string `json:"label"`
	// People have a value. For a column it is rows.
	People int `json:"people"`
	// Missing didn't have it in the answer: the key can't see it, or it isn't there.
	Missing int `json:"missing"`
	// Out is why it isn't copied, or "": never, derived (it follows from others), table (it comes
	// with its table), type (we don't have it), place (our table has no such column), admin (only
	// an administrator can make it) or access.
	Out string `json:"out"`
}

// TableReport is about a table.
type TableReport struct {
	Name    string        `json:"name"`
	Label   string        `json:"label"`
	Rows    int           `json:"rows"`
	Out     string        `json:"out"`
	Columns []FieldReport `json:"columns"`
	// More are columns that came and that BambooHR didn't name in its list of tables.
	More []string `json:"more"`
}

// guesses are names of columns that the description doesn't have. They only count in their table.
var guesses = map[string]map[string]string{
	"jobInfo":          {"effectiveDate": "date", "supervisor": "reportsTo"},
	"compensation":     {"effectiveDate": "date", "startDate": "date", "payRate": "rate", "payType": "type"},
	"employmentStatus": {"effectiveDate": "date", "status": "employmentStatus", "terminationTypeId": "terminationType", "terminationReasonId": "terminationReason"},
}

// followsFrom are fields whose value comes from others.
var followsFrom = []string{"age", "tenure", "isManager", "firstNameLastName", "firstNameMiddleInitial", "preferredNameLastName", "middleInitial", "status", "terminationDate", "fullName1", "fullName2", "fullName3", "fullName4", "fullName5"}

// about says which field of ours a field is, or why it isn't copied. Both are "" for a new one.
func about(f bamboohr.Field, names []string) (to, out string) {
	if f.Never || bamboohr.NeverField(f.Name) {
		return "", "never"
	}
	if slices.Contains(followsFrom, f.Name) {
		return "", "derived"
	}
	if ours := fields.Find(f.Name); ours != nil && f.Name != f.Key {
		switch {
		case ours.Table != nil:
			return "", "table"
		case !ours.Writable():
			return "", "derived"
		}
		return ours.Name, ""
	}
	if before, ok := strings.CutSuffix(f.Name, "Id"); ok && (slices.Contains(names, before) || slices.Contains(names, before+"Name")) {
		return "", "derived"
	}
	return "", ""
}

// ourType is the type that we have for one of BambooHR's.
func ourType(theirs string, forTable bool) (string, bool) {
	switch strings.ToLower(theirs) {
	case "email", "url":
		if forTable {
			return fields.Text, true
		}
	case "country", "employee_number", "contact_url", "relationship":
		return fields.Text, true
	case "bool", "boolean", "yes_no":
		return fields.Checkbox, true
	case "percent":
		return fields.Percentage, true
	}
	return customfields.NormalizeType(theirs, forTable)
}

// editsTable says whether v may write every column of a table for everyone.
func editsTable(v *access.Viewer, t *fields.Table) bool {
	if t.Custom && !t.AllowEdits && !v.User.Administrator {
		return false
	}
	return !slices.ContainsFunc(t.Columns, func(c fields.Column) bool { return v.Field(0, c.Field) != access.Edit })
}

// ourTable is the table of ours with the same meaning, or nil.
func ourTable(cat *fields.Catalog, name string, noted func(kind, source string) string) *fields.Table {
	if t := fields.FindTable(name); t != nil {
		return t
	}
	if ours := noted("table", name); ours != "" {
		return cat.FindTable(ours)
	}
	return nil
}

// report compares what was asked for with what came. noted says what became of something in an
// earlier import, by its kind and BambooHR's id. It can be nil.
func report(v *access.Viewer, s *Snapshot, noted func(kind, source string) string) Report {
	if noted == nil {
		noted = func(string, string) string { return "" }
	}
	r := Report{People: len(s.People), NotCame: max(0, s.Total-len(s.People)), Strangers: s.strangers, NotHere: []string{"timeOff", "files"}, Fields: []FieldReport{}, Tables: []TableReport{},
		Suggested: AccountChoices{Fields: map[string]string{}, Tables: map[string]TableChoice{}, Values: map[string]map[string]Value{}}}
	for _, p := range s.People {
		if state, came := p.Values["status"]; !came {
			r.NoStatus++
		} else if state, _ := state.(string); strings.EqualFold(state, "Inactive") {
			r.Left++
		}
		if nameless(p) {
			r.NoName++
		}
	}
	var names []string
	for _, f := range s.Fields {
		names = append(names, f.Name)
	}
	newOne := func(kind string, forTable bool) (to, out string) {
		if _, ok := ourType(kind, forTable); !ok {
			return "", "type"
		}
		if !v.User.Administrator {
			return "", "admin"
		}
		return makeNew, ""
	}
	taken := map[string]bool{}
	for _, f := range s.Fields {
		one := FieldReport{Key: f.Key, Name: f.Name, Label: f.Label}
		to, out := about(f, names)
		if to == "" && out == "" {
			if ours := v.Catalog.Find(noted("field", f.Key)); ours != nil && ours.Custom && ours.Table == nil {
				to = ours.Name
			} else {
				to, out = newOne(f.Type, false)
			}
		}
		if to != "" && to != makeNew {
			switch {
			case !mayMatch(v, to):
				to, out = "", "access"
			case taken[to]:
				to = "" // The first one counts, and the person can choose.
			}
			taken[to] = true
		}
		if out != "never" && out != "derived" && out != "table" {
			for _, p := range s.People {
				value, came := p.Values[f.Name]
				if !came {
					one.Missing++
				} else if value != nil {
					one.People++
				}
			}
			r.Gaps = r.Gaps || out == "" && one.Missing > 0
		}
		one.Out = out
		r.Fields = append(r.Fields, one)
		r.Suggested.Fields[f.Key] = to
	}
	for _, t := range s.Tables {
		one, choice := tableReport(v, s, t, noted, newOne)
		r.Gaps = r.Gaps || one.Out == "" && (one.Rows == 0 || len(one.More) > 0 ||
			slices.ContainsFunc(one.Columns, func(c FieldReport) bool { return c.Out == "" && c.Missing > 0 }))
		r.Tables = append(r.Tables, one)
		r.Suggested.Tables[t.Name] = choice
	}
	r.Gaps = r.Gaps || r.NoName+r.NoStatus+r.NotCame+r.Strangers > 0
	return r
}

// nameless says whether somebody's name didn't come. A person can't be imported without.
func nameless(p bamboohr.Person) bool {
	first, _ := p.Values["firstName"].(string)
	last, _ := p.Values["lastName"].(string)
	return first == "" || last == ""
}

func tableReport(v *access.Viewer, s *Snapshot, t bamboohr.Table, noted func(kind, source string) string, newOne func(string, bool) (string, string)) (TableReport, TableChoice) {
	rows := s.Rows[t.Name]
	one := TableReport{Name: t.Name, Label: t.Label, Rows: len(rows), Columns: []FieldReport{}, More: append([]string{}, s.More[t.Name]...)}
	choice := TableChoice{Columns: map[string]string{}}
	if t.Never || bamboohr.NeverTable(t.Name) {
		one.Out = "never"
		return one, choice
	}
	ours := ourTable(v.Catalog, t.Name, noted)
	switch {
	case ours != nil && !editsTable(v, ours):
		one.Out = "access"
	case ours != nil:
		choice.To = ours.Name
	case !v.User.Administrator:
		one.Out = "admin"
	default:
		choice.To, choice.Label, choice.Kind = makeNew, t.Label, fields.GridTable
		if t.Dated {
			choice.Kind = fields.HistoryTable
		}
	}
	taken := map[string]bool{}
	for _, c := range t.Columns {
		column := FieldReport{Key: c.Key, Name: c.Name, Label: c.Label}
		to := ""
		switch {
		case c.Never || bamboohr.NeverField(c.Name):
			column.Out = "never"
		case ours == nil:
			if to = "date"; c.Name != "date" || choice.Kind == fields.GridTable {
				to, column.Out = newOne(c.Type, true)
			}
		default:
			to = ourColumn(ours, t.Name, c, noted)
			if to == "" && ours.Custom && !(c.Name == "date" && ours.IsGrid()) {
				to, column.Out = newOne(c.Type, true)
			} else if to == "" && !ours.Custom {
				column.Out = "place"
				if slices.Contains(bamboohr.ManagerIDs, c.Name) {
					column.Out = "derived"
				}
			}
		}
		if to != makeNew && taken[to] {
			to = ""
		}
		taken[to] = true
		if column.Out != "never" {
			for _, row := range rows {
				value, came := row.Values[c.Name]
				if !came {
					column.Missing++
				} else if value != nil {
					column.People++
				}
			}
		}
		one.Columns = append(one.Columns, column)
		if one.Out == "" {
			choice.Columns[c.Key] = to
		}
	}
	return one, choice
}

// ourColumn is the name of our column with the same meaning, "date", or "".
func ourColumn(ours *fields.Table, table string, c bamboohr.Field, noted func(kind, source string) string) string {
	if ours.Custom {
		if to := noted("column", table+"/"+c.Key); to == "date" || to != "" && ours.Find(to) != nil {
			return to
		}
		if c.Name == "date" && !ours.IsGrid() {
			return "date"
		}
		return ""
	}
	if c.Name == "date" {
		return "date"
	}
	if to := guesses[table][c.Name]; to != "" {
		return to
	}
	if found := ours.Find(c.Name); found != nil && c.Name != c.Key {
		return found.Name
	}
	return ""
}

var errSnapshotTooLarge = httpapi.Fail(http.StatusRequestEntityTooLarge, "The account is too large. What was read can have at most 32 MB.")

// readAccount reads the parts of a request about an account. The choices are nil if they are missing.
func readAccount(w http.ResponseWriter, r *http.Request) (*Snapshot, *AccountChoices, error) {
	found, err := readParts(w, r, part{"snapshot", mostSnapshot, errSnapshotTooLarge}, choicesPart)
	if err != nil {
		return nil, nil, err
	}
	if found["snapshot"] == nil {
		return nil, nil, httpapi.Invalid(map[string]string{"snapshot": "It is missing."})
	}
	s, err := readSnapshot(found["snapshot"])
	if err != nil || found["choices"] == nil {
		return s, nil, err
	}
	c, err := readChoices[AccountChoices](found["choices"])
	return s, c, err
}

func (s *Service) report(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := may(v); err != nil {
		return err
	}
	snapshot, choices, err := readAccount(w, r)
	if err != nil {
		return err
	}
	other, err := otherSite(r.Context(), s.DB, snapshot.Site)
	if err != nil {
		return err
	}
	// Until the person says otherwise, it is the same company under a new name.
	site := snapshot.Site
	if other != "" && (choices == nil || choices.SameSite != "-") {
		site = other
	}
	known, err := loadIDs(r.Context(), s.DB, site)
	if err != nil {
		return err
	}
	answer := report(v, snapshot, known.find)
	answer.OtherSite = other
	if answer.Ours, err = s.ours(r.Context(), v); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}
