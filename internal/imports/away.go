package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/timeoff"
)

const (
	accruing      = "accruing"
	discretionary = "discretionary"
)

// AwaySnapshot is what the page read about time off and holidays. As a Snapshot, it is checked as
// if a stranger had sent it.
type AwaySnapshot struct {
	Site string `json:"site"`
	// Day is the one of the balances.
	Day string `json:"day"`
	// Notes says whether those of requests were asked for.
	Notes    bool                   `json:"notes"`
	Types    []bamboohr.AwayType    `json:"types"`
	Policies []bamboohr.AwayPolicy  `json:"policies"`
	People   []AwayPerson           `json:"people"`
	Requests []bamboohr.AwayRequest `json:"requests"`
	Holidays []bamboohr.Holiday     `json:"holidays"`
	// Read is what was asked for.
	Read struct {
		TimeOff  bool `json:"timeOff"`
		Holidays bool `json:"holidays"`
	} `json:"read"`
}

// AwayPerson is what somebody has. Hidden says that the key may not see it.
type AwayPerson struct {
	ID       string                  `json:"id"`
	Balances []bamboohr.AwayBalance  `json:"balances"`
	Policies []bamboohr.AwayAssigned `json:"policies"`
	Hidden   bool                    `json:"hidden"`
}

// balance is what somebody has of a category, or nil.
func (p *AwayPerson) balance(kind string) *bamboohr.AwayBalance {
	if at := slices.IndexFunc(p.Balances, func(b bamboohr.AwayBalance) bool { return b.Type == kind }); at >= 0 {
		return &p.Balances[at]
	}
	return nil
}

// has are the policies that somebody has there. A category with a balance has one, also if
// BambooHR's lists don't say which. That one is called t and the category's id, and its kind too if
// it isn't by hand, because people can have different ones.
func (s *AwaySnapshot) has(p *AwayPerson) (all []bamboohr.AwayPolicy) {
	seen := map[string]bool{}
	for _, a := range p.Policies {
		at := slices.IndexFunc(s.Policies, func(o bamboohr.AwayPolicy) bool { return o.ID == a.Policy && o.Type == a.Type })
		if at < 0 && p.balance(a.Type) != nil || seen[a.Type] {
			continue
		}
		seen[a.Type] = true
		if at < 0 {
			all = append(all, bamboohr.AwayPolicy{ID: "t" + a.Type, Type: a.Type, Kind: "manual"})
			continue
		}
		all = append(all, s.Policies[at])
	}
	for _, b := range p.Balances {
		if !seen[b.Type] {
			seen[b.Type] = true
			id := "t" + b.Type
			if b.Kind != "manual" {
				id += "-" + b.Kind
			}
			all = append(all, bamboohr.AwayPolicy{ID: id, Type: b.Type, Kind: b.Kind})
		}
	}
	return all
}

// AwayType is a category of the account. Deleted ones are only in requests and balances, and a
// balance doesn't say their name.
type AwayType struct {
	bamboohr.AwayType
	Deleted bool `json:"deleted"`
}

// kinds are all categories of the account.
func (s *AwaySnapshot) kinds() []AwayType {
	all := []AwayType{}
	seen := map[string]bool{}
	for _, one := range s.Types {
		seen[one.ID] = true
		all = append(all, AwayType{one, false})
	}
	for _, q := range s.Requests {
		if !seen[q.Type] {
			seen[q.Type] = true
			all = append(all, AwayType{bamboohr.AwayType{ID: q.Type, Name: q.TypeName, Units: q.Units}, true})
		}
	}
	for i := range s.People {
		for _, b := range s.People[i].Balances {
			amount, _ := timeoff.ParseAmount(b.Amount)
			used, _ := timeoff.ParseAmount(b.Used)
			if !seen[b.Type] && (amount != 0 || used != 0) {
				seen[b.Type] = true
				all = append(all, AwayType{bamboohr.AwayType{ID: b.Type, Units: b.Units}, true})
			}
		}
	}
	return all
}

func readAwaySnapshot(data []byte) (*AwaySnapshot, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var s AwaySnapshot
	if decoder.Decode(&s) != nil {
		return nil, wrongSnapshot("What was read isn't valid JSON for this operation.")
	}
	if site, ok := bamboohr.Site(s.Site); !ok || site != s.Site {
		return nil, wrongSnapshot("There is no account with this name.")
	}
	if !fields.ValidDate(s.Day) {
		return nil, wrongSnapshot("The day of the balances isn't a date.")
	}
	if !s.Read.TimeOff && !s.Read.Holidays {
		return nil, wrongSnapshot("Nothing was read.")
	}
	if !s.Read.TimeOff {
		s.Types, s.Policies, s.People, s.Requests = nil, nil, nil, nil
	}
	if !s.Read.Holidays {
		s.Holidays = nil
	}
	if len(s.People) > mostInAnAccount {
		return nil, &httpapi.Error{Status: http.StatusBadRequest, Message: "An account can have at most 2,000 people.", Fields: map[string]string{"reason": "people"}}
	}
	keys := map[string]bool{}
	id := func(kind, id string) bool {
		key := kind + " " + id
		fresh := digits(id) && !keys[key]
		keys[key] = true
		return fresh
	}
	fine := func(texts ...string) bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(text, "\x00") })
	}
	units := func(text string) bool { return text == "hours" || text == "days" }
	kind := func(text string) bool { return text == accruing || text == discretionary || text == "manual" }
	number := func(text string) bool { _, ok := timeoff.ParseAmount(text); return ok }
	for _, t := range s.Types {
		if !id("type", t.ID) || t.Name == "" || !fine(t.Name) || !units(t.Units) {
			return nil, wrongSnapshot("A category can't be used, or is there twice.")
		}
	}
	for _, p := range s.Policies {
		if !id("policy", p.ID) || !digits(p.Type) || !fine(p.Name) || !kind(p.Kind) {
			return nil, wrongSnapshot("A policy can't be used, or is there twice.")
		}
	}
	for _, p := range s.People {
		if !id("person", p.ID) {
			return nil, wrongSnapshot("A person has no id, or is there twice.")
		}
		for _, b := range p.Balances {
			if !id("balance "+p.ID, b.Type) || !units(b.Units) || !kind(b.Kind) || !number(b.Amount) || !number(b.Used) {
				return nil, wrongSnapshot("A balance can't be used, or is there twice.")
			}
		}
		for _, a := range p.Policies {
			if !digits(a.Policy) || !digits(a.Type) {
				return nil, wrongSnapshot("A policy of a person has no id.")
			}
		}
	}
	for _, q := range s.Requests {
		if !id("request", q.ID) || !digits(q.Person) || !digits(q.Type) || !fine(q.TypeName, q.Note, q.Answer) || !units(q.Units) || !slices.Contains(bamboohr.States, q.State) ||
			!fields.ValidDate(q.Start) || !fields.ValidDate(q.End) || q.End < q.Start || !number(q.Amount) {
			return nil, wrongSnapshot("A request can't be used, or is there twice.")
		}
		if !s.Notes && q.Note+q.Answer != "" {
			return nil, wrongSnapshot("A request has a note, although none was asked for.")
		}
		before := ""
		for _, day := range q.Days {
			if !fields.ValidDate(day.Day) || day.Day <= before || day.Day < q.Start || day.Day > q.End || !number(day.Amount) || strings.HasPrefix(day.Amount, "-") {
				return nil, wrongSnapshot("A day of a request can't be used.")
			}
			before = day.Day
		}
	}
	for _, h := range s.Holidays {
		if !id("holiday", h.ID) || h.Name == "" || !fine(h.Name) || !fields.ValidDate(h.Start) || h.End != nil && !fields.ValidDate(*h.End) {
			return nil, wrongSnapshot("A holiday can't be used, or is there twice.")
		}
	}
	return &s, nil
}

// readAway reads the parts of a request about time off. The choices are nil if they are missing.
func readAway(w http.ResponseWriter, r *http.Request) (*AwaySnapshot, *AwayChoices, error) {
	found, err := readParts(w, r, part{"snapshot", mostSnapshot, errSnapshotTooLarge}, choicesPart)
	if err != nil {
		return nil, nil, err
	}
	if found["snapshot"] == nil {
		return nil, nil, httpapi.Invalid(map[string]string{"snapshot": "It is missing."})
	}
	s, err := readAwaySnapshot(found["snapshot"])
	if err != nil || found["choices"] == nil {
		return s, nil, err
	}
	c, err := readChoices[AwayChoices](found["choices"])
	return s, c, err
}

// changesTimeOff says whether v may change the time off of everyone.
func changesTimeOff(v *access.Viewer) bool { return v.Field(0, fields.TimeOff) == access.Edit }

// mayAway says whether v may import what was read.
func mayAway(v *access.Viewer, s *AwaySnapshot) error {
	if s.Read.TimeOff && !changesTimeOff(v) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to change the time off of everyone.")
	}
	if s.Read.Holidays && !v.May(access.ManageHolidays) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to change holidays.")
	}
	return nil
}

// them are the people of an account who are here.
type them struct {
	ids map[string]int64
	// names are shown ones, by our ids. Without access to a name it is BambooHR's id.
	names map[int64]string
}

func loadThem(ctx context.Context, db querier, v *access.Viewer, known *ids) (*them, error) {
	t := &them{map[string]int64{}, map[int64]string{}}
	var all []int64
	for what, n := range known.all {
		if what.kind == "person" {
			t.ids[what.source] = n.employee
			if v.Field(n.employee, v.Catalog.Find("displayName")) < access.View {
				t.names[n.employee] = "#" + what.source
				continue
			}
			all = append(all, n.employee)
		}
	}
	rows, err := db.Query(ctx, "SELECT id, coalesce(nullif(preferred_name, ''), first_name) || ' ' || last_name FROM employees WHERE id = ANY($1)", all)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		t.names[id] = name
	}
	return t, rows.Err()
}

var errNobody = &httpapi.Error{Status: http.StatusConflict, Message: "Nobody came from this account yet. Import its people first.", Fields: map[string]string{"reason": "people"}}

// parts says what the page can read from an account, and when each part was imported.
func (s *Service) parts(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := may(v); err != nil {
		return err
	}
	ctx := r.Context()
	var answer struct {
		// People are BambooHR's ids of those who came.
		People []string `json:"people"`
		// Today is the day for balances, where the company is.
		Today string `json:"today"`
		// From is the year of the earliest day that one of them was hired.
		From int `json:"from"`
		Last struct {
			People  *time.Time `json:"people"`
			TimeOff *time.Time `json:"timeOff"`
			Files   *time.Time `json:"files"`
		} `json:"last"`
		Can struct {
			TimeOff  bool `json:"timeOff"`
			NewTypes bool `json:"newTypes"`
			Holidays bool `json:"holidays"`
			Files    bool `json:"files"`
		} `json:"can"`
	}
	answer.People, answer.Today = []string{}, v.Today
	answer.Can.TimeOff, answer.Can.NewTypes, answer.Can.Holidays, answer.Can.Files = changesTimeOff(v), v.May(access.ManageTimeOff), v.May(access.ManageHolidays), v.User.Administrator
	answer.From, _ = strconv.Atoi(v.Today[:4])
	if given := r.URL.Query().Get("site"); given != "" {
		site, ok := bamboohr.Site(given)
		if !ok {
			return httpapi.Invalid(map[string]string{"site": "It must be the name of an account, or its address."})
		}
		var hired *int
		if err := s.DB.QueryRow(ctx, `SELECT coalesce(array_agg(i.source ORDER BY i.source::bigint), '{}'), extract(year FROM min(least(e.hire_date, e.original_hire_date)))::int
			FROM imported_ids i JOIN employees e ON e.id = i.employee_id WHERE i.site = $1 AND i.kind = 'person'`, site).Scan(&answer.People, &hired); err != nil {
			return err
		}
		if hired != nil {
			answer.From = min(answer.From, max(*hired, 1950))
		}
	}
	if err := s.DB.QueryRow(ctx, "SELECT max(at) FILTER (WHERE source = 'bamboohr'), max(at) FILTER (WHERE source = 'timeOff'), max(at) FILTER (WHERE source = 'files') FROM imports").
		Scan(&answer.Last.People, &answer.Last.TimeOff, &answer.Last.Files); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}
