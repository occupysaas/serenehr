package imports

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/timeoff"
)

// AwayChoices are what the person chose for time off and holidays.
type AwayChoices struct {
	// Types has a category of ours for each of BambooHR's ids, makeNew, or "" to leave it out.
	Types    map[string]string       `json:"types"`
	Policies map[string]PolicyChoice `json:"policies"`
	Holidays bool                    `json:"holidays"`
	// Gaps says to import although something is missing.
	Gaps bool   `json:"gaps"`
	Seen string `json:"seen"`
}

// PolicyChoice is what becomes of a policy.
type PolicyChoice struct {
	// To is one of ours, makeNew, keepOnly, or "" if it isn't answered yet.
	To string `json:"to"`
	// Earning is the first day that time is earned here, for one of ours that accrues.
	Earning string `json:"earning"`
}

// keepOnly makes a policy by hand of one that accrues.
const keepOnly = "keep"

// AwayReport says what was found of time off and holidays, and what is missing.
type AwayReport struct {
	People int `json:"people"`
	// Requests are how many there are in each state.
	Requests map[string]int `json:"requests"`
	Holidays int            `json:"holidays"`
	Types    []AwayType     `json:"types"`
	// Policies are those that somebody has.
	Policies []PolicyReport `json:"policies"`
	// Strangers is how many people aren't here.
	Strangers int `json:"strangers"`
	// Hidden are people whose balances the key may not see, or that weren't read.
	Hidden []string `json:"hidden"`
	// Lacking are balances that didn't come although there is a policy.
	Lacking []AwayOf `json:"lacking"`
	// Unseen is time that somebody used this year without a request for it.
	Unseen []AwayOf `json:"unseen"`
	// Waiting are requests without an answer. They aren't copied.
	Waiting []AwayOf `json:"waiting"`
	// Odd are requests whose days aren't together what they take.
	Odd     []AwayOf `json:"odd"`
	NoNotes bool     `json:"noNotes"`
	// Gaps says whether anything that should have come is missing.
	Gaps      bool        `json:"gaps"`
	Suggested AwayChoices `json:"suggested"`
	Ours      AwayOurs    `json:"ours"`
}

// PolicyReport is a policy of the account and how many people have it.
type PolicyReport struct {
	bamboohr.AwayPolicy
	People int `json:"people"`
}

// AwayOf names somebody and a category. The days are only there for a request.
type AwayOf struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// AwayOurs are the categories and policies here.
type AwayOurs struct {
	Types    []OurAwayType   `json:"types"`
	Policies []OurAwayPolicy `json:"policies"`
	// CanAdd says whether the person may add some.
	CanAdd bool `json:"canAdd"`
}

// OurAwayType is a category.
type OurAwayType struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Units    string `json:"units"`
	Archived bool   `json:"archived"`
}

// OurAwayPolicy is a policy.
type OurAwayPolicy struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func (o *AwayOurs) kind(id string) *OurAwayType {
	if at := slices.IndexFunc(o.Types, func(t OurAwayType) bool { return t.ID == id }); at >= 0 {
		return &o.Types[at]
	}
	return nil
}

func (o *AwayOurs) policy(id string) *OurAwayPolicy {
	if at := slices.IndexFunc(o.Policies, func(p OurAwayPolicy) bool { return p.ID == id }); at >= 0 {
		return &o.Policies[at]
	}
	return nil
}

func awayOurs(ctx context.Context, db querier, v *access.Viewer) (o AwayOurs, err error) {
	o.CanAdd = v.May(access.ManageTimeOff)
	rows, err := db.Query(ctx, "SELECT id::text, name, units, archived FROM time_off_types ORDER BY lower(name), id")
	if err != nil {
		return o, err
	}
	if o.Types, err = pgx.AppendRows([]OurAwayType{}, rows, pgx.RowToStructByPos[OurAwayType]); err != nil {
		return o, err
	}
	rows, err = db.Query(ctx, "SELECT id::text, type_id::text, name, kind FROM time_off_policies ORDER BY lower(name), id")
	if err != nil {
		return o, err
	}
	o.Policies, err = pgx.AppendRows([]OurAwayPolicy{}, rows, pgx.RowToStructByPos[OurAwayPolicy])
	return o, err
}

// nextDay is the day after one that is a date.
func nextDay(day string) string {
	at, _ := time.Parse(time.DateOnly, day)
	return at.AddDate(0, 0, 1).Format(time.DateOnly)
}

// adds says whether the days of a request are together what it takes.
func adds(q *bamboohr.AwayRequest) bool {
	all, _ := timeoff.ParseAmount(q.Amount)
	for _, day := range q.Days {
		one, _ := timeoff.ParseAmount(day.Amount)
		all -= one
	}
	return all == 0
}

// awayReport compares what was read with what is here.
func awayReport(s *AwaySnapshot, known *ids, here *them, ours AwayOurs) *AwayReport {
	r := &AwayReport{Requests: map[string]int{}, Holidays: len(s.Holidays), Types: s.kinds(), Policies: []PolicyReport{}, Hidden: []string{}, Lacking: []AwayOf{}, Unseen: []AwayOf{}, Waiting: []AwayOf{}, Odd: []AwayOf{},
		NoNotes: s.Read.TimeOff && !s.Notes, Suggested: AwayChoices{Types: map[string]string{}, Policies: map[string]PolicyChoice{}, Holidays: s.Read.Holidays}, Ours: ours}
	names, units := map[string]string{}, map[string]string{}
	for _, t := range r.Types {
		names[t.ID], units[t.ID] = t.Name, t.Units
	}
	type used struct{ person, kind string }
	away, strangers := map[used]bool{}, map[string]bool{}
	for i := range s.Requests {
		q := &s.Requests[i]
		id, ok := here.ids[q.Person]
		if !ok {
			strangers[q.Person] = true
			continue
		}
		r.Requests[q.State]++
		one := AwayOf{here.names[id], names[q.Type], q.Start, q.End}
		if q.State == "requested" {
			r.Waiting = append(r.Waiting, one)
		} else if !adds(q) || q.Units != units[q.Type] {
			r.Odd = append(r.Odd, one)
		}
		if q.State == "approved" && slices.ContainsFunc(q.Days, func(d bamboohr.AwayDay) bool { return d.Day[:4] == s.Day[:4] && d.Day <= s.Day }) {
			away[used{q.Person, q.Type}] = true
		}
	}
	people, more, read := map[string]int{}, []bamboohr.AwayPolicy{}, map[string]bool{}
	for i := range s.People {
		p := &s.People[i]
		id, ok := here.ids[p.ID]
		if !ok {
			strangers[p.ID] = true
			continue
		}
		r.People++
		read[p.ID] = true
		name := here.names[id]
		if p.Hidden {
			r.Hidden = append(r.Hidden, name)
			continue
		}
		for _, policy := range s.has(p) {
			if people[policy.ID]++; people[policy.ID] == 1 && strings.HasPrefix(policy.ID, "t") {
				more = append(more, policy)
			}
			if policy.Kind != discretionary && p.balance(policy.Type) == nil {
				r.Lacking = append(r.Lacking, AwayOf{Name: name, Type: names[policy.Type]})
			}
		}
		for _, b := range p.Balances {
			if n, _ := timeoff.ParseAmount(b.Used); n > 0 && !away[used{p.ID, b.Type}] {
				r.Unseen = append(r.Unseen, AwayOf{Name: name, Type: names[b.Type]})
			}
		}
	}
	if s.Read.TimeOff {
		for source, id := range here.ids {
			if !read[source] {
				r.Hidden = append(r.Hidden, here.names[id])
			}
		}
		slices.Sort(r.Hidden)
	}
	r.Strangers = len(strangers)
	r.Gaps = r.Strangers+len(r.Hidden)+len(r.Lacking)+len(r.Unseen)+len(r.Odd) > 0

	for _, t := range r.Types {
		r.Suggested.Types[t.ID] = suggestType(t, known, &ours)
	}
	for _, p := range append(slices.Clone(s.Policies), more...) {
		if people[p.ID] > 0 {
			r.Policies = append(r.Policies, PolicyReport{p, people[p.ID]})
			r.Suggested.Policies[p.ID] = suggestPolicy(p, r.Suggested.Types[p.Type], s.Day, known, &ours)
		}
	}
	return r
}

// suggestType finds the category that became of one, or that has its name. Hours and days never mix.
func suggestType(t AwayType, known *ids, ours *AwayOurs) string {
	if was := ours.kind(known.find("timeOffType", t.ID)); was != nil && was.Units == t.Units {
		return was.ID
	}
	for _, o := range ours.Types {
		if strings.EqualFold(o.Name, strings.TrimSpace(t.Name)) && o.Units == t.Units {
			return o.ID
		}
	}
	if ours.CanAdd {
		return makeNew
	}
	return ""
}

func suggestPolicy(p bamboohr.AwayPolicy, kind, day string, known *ids, ours *AwayOurs) (c PolicyChoice) {
	if p.Kind == accruing {
		c.Earning = nextDay(day)
	}
	if was := ours.policy(known.find("timeOffPolicy", p.ID)); was != nil && was.Type == kind {
		c.To = was.ID
		return c
	}
	for _, o := range ours.Policies {
		if o.Type == kind && o.Kind == p.Kind && p.Name != "" && strings.EqualFold(o.Name, strings.TrimSpace(p.Name)) {
			c.To = o.ID
			return c
		}
	}
	// One that accrues needs a schedule, so somebody has to say what becomes of it.
	if kind != "" && p.Kind != accruing && ours.CanAdd {
		c.To = makeNew
	}
	return c
}

func (s *Service) reportAway(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := may(v); err != nil {
		return err
	}
	snapshot, _, err := readAway(w, r)
	if err != nil {
		return err
	}
	if err := mayAway(v, snapshot); err != nil {
		return err
	}
	known, err := loadIDs(r.Context(), s.DB, snapshot.Site)
	if err != nil {
		return err
	}
	here, err := loadThem(r.Context(), s.DB, v, known)
	if err != nil {
		return err
	}
	if len(here.ids) == 0 {
		return errNobody
	}
	ours, err := awayOurs(r.Context(), s.DB, v)
	if err != nil {
		return err
	}
	erased, err := loadErased(r.Context(), s.DB, snapshot.Site)
	if err != nil {
		return err
	}
	snapshot.leaveOut(erased)
	httpapi.JSON(w, http.StatusOK, awayReport(snapshot, known, here, ours))
	return nil
}
