package reviews

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/away"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// person is somebody by name. Names are for everyone who works here, as in the directory.
type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type details struct {
	person
	job string
}

// named finds the names and today's job titles of employees. nil is everyone.
func named(ctx context.Context, db querier, today string, ids []int64) (map[int64]details, error) {
	all := map[int64]details{}
	records, err := employees.LoadAll(ctx, db, today, []*fields.Field{fields.Find("displayName"), fields.Find("jobTitle")}, ids)
	for _, e := range records {
		d := details{person: person{ID: text(e.ID)}}
		if name := e.Values["displayName"]; name != nil {
			d.Name = *name
		}
		if job := e.Values["jobTitle"]; job != nil {
			d.job = *job
		}
		all[e.ID] = d
	}
	return all, err
}

// writerOf is the name of who wrote something, also if they were deleted.
func writerOf(names map[int64]details, id int64) string {
	if id == 0 {
		return fields.Redacted
	}
	return names[id].Name
}

// who is nil for somebody who was deleted or never was.
func who(names map[int64]details, id int64) *person {
	if d, ok := names[id]; ok {
		return &d.person
	}
	return nil
}

func byName(a, b person) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(len(a.ID), len(b.ID)), cmp.Compare(a.ID, b.ID))
}

type dutyLine struct {
	Kind   Kind    `json:"kind"`
	Writer *person `json:"writer"`
	State  string  `json:"state"`
}

func (d Duty) state() string {
	switch {
	case d.Done:
		return "done"
	case d.Begun:
		return "begun"
	}
	return "open"
}

type omitted struct {
	person
	Reason string `json:"reason"`
}

// member is a person of a round for those who run it.
type member struct {
	person
	Job     string     `json:"jobTitle"`
	In      bool       `json:"in"`
	Stopped bool       `json:"stopped"`
	Duties  []dutyLine `json:"duties"`
	Asks    []Ask      `json:"asks"`
	// Manager is today's.
	Manager *person `json:"manager"`
	// ManagerCanWrite is whether they work here and have an account.
	ManagerCanWrite bool `json:"managerCanWrite"`
	// Gone is who began the review or was chosen for it, and can't write it anymore.
	Gone *person `json:"gone"`
	// GoneBegun is whether they had begun.
	GoneBegun     bool      `json:"goneBegun"`
	Chosen        bool      `json:"chosen"`
	SelfReview    bool      `json:"selfReview"`
	ManagerReview bool      `json:"managerReview"`
	Omitted       []omitted `json:"omitted"`
	OtherRounds   []string  `json:"otherRounds"`
	// Unfinished is what is still missing, and Late what of it should be there.
	Unfinished []Kind `json:"unfinished"`
	Late       []Kind `json:"late"`
	Opened     bool   `json:"opened"`
	SelfDue    string `json:"selfDue"`
	ManagerDue string `json:"managerDue"`
	// AwayUntil is the last day of who is away when something is due. Never why.
	AwayUntil struct {
		Self    *string `json:"self"`
		Manager *string `json:"manager"`
	} `json:"awayUntil"`
	Seen string `json:"seen"`
}

// late is what of the unfinished was due before today.
func (b *board) late(r *round, id int64, today string) []Kind {
	return slices.DeleteFunc(b.unfinished(r, id), func(k Kind) bool { return r.due(b.choices[id], k) >= today })
}

// absences finds out which writers are away on the day on which their text is due, or today if
// that is later.
func (b *board) absences(ctx context.Context, db querier, r *round, members []member, today string) error {
	type place struct {
		writer int64
		to     **string
	}
	days := map[string][]place{}
	for i := range members {
		m := &members[i]
		id, _ := httpapi.ParseID(m.ID)
		for _, d := range b.standings[id].Duties {
			if d.Kind == Note || !slices.Contains(m.Unfinished, d.Kind) {
				continue
			}
			to := &m.AwayUntil.Self
			if d.Kind == Manager {
				to = &m.AwayUntil.Manager
			}
			day := max(r.due(b.choices[id], d.Kind), today)
			days[day] = append(days[day], place{d.Writer, to})
		}
	}
	for day, all := range days {
		writers := []int64{}
		for _, one := range all {
			writers = append(writers, one.writer)
		}
		until, err := away.Until(ctx, db, writers, day)
		if err != nil {
			return err
		}
		for _, one := range all {
			if last, ok := until[one.writer]; ok {
				*one.to = &last
			}
		}
	}
	return nil
}

func (b *board) member(r *round, id int64, names map[int64]details, today string) member {
	s, c := b.standings[id], b.choices[id]
	if c == nil {
		c = &choice{self: true, manager: true}
	}
	m := member{person: names[id].person, Job: names[id].job, In: s.In, Stopped: s.Stopped, Duties: []dutyLine{}, Asks: append([]Ask{}, s.Asks...), Manager: who(names, s.Manager),
		ManagerCanWrite: b.facts.unable(s.Manager, today) == "", Chosen: c.chosen, SelfReview: c.self, ManagerReview: c.manager, Omitted: []omitted{}, OtherRounds: []string{}, Seen: s.seen(b.choices[id]),
		Unfinished: b.unfinished(r, id), Late: b.late(r, id, today), Opened: s.Opened, SelfDue: r.due(c, Self), ManagerDue: r.due(c, Manager)}
	for _, d := range s.Duties {
		m.Duties = append(m.Duties, dutyLine{d.Kind, who(names, d.Writer), d.state()})
	}
	for _, o := range s.Omitted {
		m.Omitted = append(m.Omitted, omitted{names[o.Writer].person, o.Reason})
	}
	if slices.Contains(s.Asks, writerGone) {
		m.Gone = who(names, c.writer)
		for _, p := range b.papers[id] {
			if p.kind == Manager && !p.aside {
				m.Gone, m.GoneBegun = who(names, p.writer), true
			}
		}
	}
	return m
}

// otherRounds adds the names of other rounds that run and have these people.
func otherRounds(ctx context.Context, db querier, round int64, members []member) error {
	ids, at := []string{}, map[string]*member{}
	for i := range members {
		ids, at[members[i].ID] = append(ids, members[i].ID), &members[i]
	}
	rows, err := db.Query(ctx, `SELECT p.employee_id::text, r.name FROM review_people p JOIN review_rounds r ON r.id = p.round_id
		WHERE p.taken AND r.id <> $1 AND r.started_at IS NOT NULL AND r.ended_at IS NULL AND p.employee_id = ANY ($2::text[]::bigint[]) ORDER BY r.id`, round, ids)
	if err != nil {
		return err
	}
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		at[id].OtherRounds = append(at[id].OtherRounds, name)
		return nil
	})
	return err
}

// listed says whether the page has somebody: who is in the round or was taken out, and about whom
// somebody has to decide.
func (b *board) listed(r *round, id int64) bool {
	s, c := b.standings[id], b.choices[id]
	return s.In || len(s.Asks) > 0 || c != nil && c.single != nil && !*c.single && r.state() != ended
}

const peoplePage = 100

// people has who is in a round, who was taken out, and about whom somebody has to decide. Those
// come first.
func (s *Service) people(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(req)
	page := q.Int("page", 1, 1, 1_000_000)
	search := strings.ToLower(strings.TrimSpace(q.Text("search")))
	show := q.OneOf("show", "all", "decisions", "unfinished")
	if err := q.Err(); err != nil {
		return err
	}
	ctx := req.Context()
	r, err := find(req, s.DB, false)
	if err != nil {
		return err
	}
	all, err := boards(ctx, s.DB, []*round{r}, v.Today, nil)
	if err != nil {
		return err
	}
	names, err := named(ctx, s.DB, v.Today, nil)
	if err != nil {
		return err
	}
	b := all[r.id]
	found := []int64{}
	for id, one := range b.standings {
		if b.listed(r, id) && (show != "decisions" || len(one.Asks) > 0) && (show != "unfinished" || len(b.unfinished(r, id)) > 0) && strings.Contains(strings.ToLower(names[id].Name), search) {
			found = append(found, id)
		}
	}
	later := func(id int64) int {
		if len(b.standings[id].Asks) > 0 {
			return 0
		}
		return 1
	}
	slices.SortFunc(found, func(x, y int64) int {
		return cmp.Or(cmp.Compare(later(x), later(y)), byName(names[x].person, names[y].person))
	})
	from := min((page-1)*peoplePage, len(found))
	until := min(from+peoplePage, len(found))
	members := []member{}
	for _, id := range found[from:until] {
		members = append(members, b.member(r, id, names, v.Today))
	}
	if err := b.absences(ctx, s.DB, r, members, v.Today); err != nil {
		return err
	}
	if err := otherRounds(ctx, s.DB, r.id, members); err != nil {
		return err
	}
	n := b.count()
	unfinished, late := 0, 0
	for id := range b.standings {
		if len(b.unfinished(r, id)) > 0 {
			unfinished++
		}
		if len(b.late(r, id, v.Today)) > 0 {
			late++
		}
	}
	httpapi.JSON(w, http.StatusOK, struct {
		People    []member `json:"people"`
		Count     int      `json:"count"`
		Decisions int      `json:"decisions"`
		// Unfinished and Late count people.
		Unfinished int  `json:"unfinished"`
		Late       int  `json:"late"`
		More       bool `json:"hasMore"`
	}{members, n.People, n.Decisions, unfinished, late, until < len(found)})
	return nil
}

// findPeople finds who can be added to a round or write a review.
func (s *Service) findPeople(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(req)
	search := strings.ToLower(strings.TrimSpace(q.Text("search")))
	if err := q.Err(); err != nil {
		return err
	}
	f, err := loadFacts(req.Context(), s.DB, nil, nil)
	if err != nil {
		return err
	}
	names, err := named(req.Context(), s.DB, v.Today, nil)
	if err != nil {
		return err
	}
	type one struct {
		person
		Account bool `json:"account"`
	}
	found := []one{}
	for id, d := range names {
		if f.here(id, v.Today) && strings.Contains(strings.ToLower(d.Name), search) {
			found = append(found, one{d.person, f.account[id]})
		}
	}
	slices.SortFunc(found, func(a, b one) int { return byName(a.person, b.person) })
	const most = 20
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": found[:min(len(found), most)], "more": len(found) > most})
	return nil
}

// options are what a round can be for. Archived ones are only for rounds that have them.
func (s *Service) options(w http.ResponseWriter, req *http.Request, _ *access.Viewer) error {
	type option struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Archived bool   `json:"archived"`
	}
	all := map[string][]option{"departments": {}, "divisions": {}, "locations": {}}
	rows, err := s.DB.Query(req.Context(), "SELECT list || 's', id::text, name, archived FROM list_options WHERE list IN ('department', 'division', 'location') ORDER BY lower(name)")
	if err != nil {
		return err
	}
	var list string
	var o option
	if _, err := pgx.ForEachRow(rows, []any{&list, &o.ID, &o.Name, &o.Archived}, func() error { all[list] = append(all[list], o); return nil }); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}
