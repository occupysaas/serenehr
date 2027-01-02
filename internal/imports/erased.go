package imports

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Erased is how much an import leaves out because somebody deleted it here. It has no names,
// because nobody may find out from it who that was.
type Erased struct {
	// People are those who were deleted as a whole, and Parts those of whom something was.
	People int `json:"people"`
	Parts  int `json:"parts"`
}

// erasedSources are the people of an account of whom something was deleted here, by their
// numbers there. Whoever an administrator lets come again isn't in it.
type erasedSources struct {
	site string
	all  map[string]*erasedPerson
}

type erasedPerson struct {
	whole bool
	kinds map[string]bool
}

const stillErased = "FROM erased x JOIN erased_sources s ON s.erased_id = x.id WHERE x.allowed_at IS NULL AND s.site = $1"

func loadErased(ctx context.Context, db querier, site string) (*erasedSources, error) {
	e := &erasedSources{site, map[string]*erasedPerson{}}
	rows, err := db.Query(ctx, "SELECT s.source, x.whole, x.kinds "+stillErased, site)
	if err != nil {
		return nil, err
	}
	var source string
	var whole bool
	var kinds []string
	_, err = pgx.ForEachRow(rows, []any{&source, &whole, &kinds}, func() error {
		p := e.all[source]
		if p == nil {
			p = &erasedPerson{kinds: map[string]bool{}}
			e.all[source] = p
		}
		p.whole = p.whole || whole
		for _, kind := range kinds {
			p.kinds[kind] = true
		}
		return nil
	})
	return e, err
}

// whole says whether somebody was deleted with everything.
func (e *erasedSources) whole(source string) bool {
	p := e.all[source]
	return p != nil && p.whole
}

// kinds are those that were deleted about somebody.
func (e *erasedSources) kinds(source string) map[string]bool {
	if p := e.all[source]; p != nil {
		return p.kinds
	}
	return nil
}

// stale says whether somebody was deleted since this was read. Ask it when an import has locked
// everybody whom it is about: whoever deletes one of them later waits for the import.
func (e *erasedSources) stale(ctx context.Context, tx pgx.Tx) (bool, error) {
	now, err := loadErased(ctx, tx, e.site)
	return err == nil && !reflect.DeepEqual(now.all, e.all), err
}

// kindOfTable is the kind of the rows in a table of an employee's history, or "" for what only goes
// with the whole person.
func kindOfTable(t *fields.Table) string {
	switch {
	case t.Custom:
		return guard.Custom
	case t.Name == "compensation":
		return guard.Pay
	case t.Name == statusTable:
		return ""
	}
	return guard.Job
}

// kindOf is the kind of a field, as kindOfTable.
func kindOf(f *fields.Field) string {
	switch {
	case f.Custom:
		return guard.Custom
	case f.Table != nil:
		return kindOfTable(f.Table)
	case slices.Contains(guard.VoluntaryColumns, f.Column):
		return guard.Voluntary
	case slices.Contains(guard.JobColumns, f.Column):
		return guard.Job
	}
	return ""
}

// leaveOut takes out of what was read what was deleted here. It comes before anybody is matched,
// so that nobody else is taken for somebody who was deleted.
func (r *running) leaveOut(ctx context.Context) error {
	a := r.account
	var err error
	if a.erased, err = loadErased(ctx, r.tx, a.s.Site); err != nil {
		return err
	}
	r.result.Erased = &Erased{}
	tables := map[string]string{} // the kinds of theirs
	for _, t := range a.tables {
		tables[t.from.Name] = kindOfTable(r.v.Catalog.FindTable(t.to))
	}
	var people []bamboohr.Person
	parts := map[string]bool{}
	for _, p := range a.s.People {
		if a.erased.whole(p.ID) {
			a.gone = append(a.gone, p)
			continue
		}
		if kinds := a.erased.kinds(p.ID); len(kinds) > 0 {
			p.Values = maps.Clone(p.Values)
			for _, f := range a.s.Fields {
				to := a.c.Fields[f.Key]
				if to == makeNew {
					to = a.real["new:"+f.Key]
				}
				if ours := r.v.Catalog.Find(to); ours == nil || !kinds[kindOf(ours)] {
					continue
				}
				if p.Values[f.Name] != nil {
					parts[p.ID] = true
				}
				delete(p.Values, f.Name)
			}
			for _, t := range a.tables {
				if !kinds[tables[t.from.Name]] {
					continue
				}
				for _, name := range today[t.to].values {
					if p.Values[name] != nil {
						parts[p.ID] = true
					}
				}
			}
		}
		people = append(people, p)
	}
	for name, kind := range tables {
		a.s.Rows[name] = slices.DeleteFunc(a.s.Rows[name], func(row bamboohr.Row) bool {
			if a.erased.whole(row.Person) {
				return true
			}
			out := a.erased.kinds(row.Person)[kind]
			if out {
				parts[row.Person] = true
			}
			return out
		})
	}
	a.s.People, a.s.Total = people, a.s.Total-len(a.gone)
	*r.result.Erased = Erased{len(a.gone), len(parts)}
	return nil
}

// leaveOut takes out who was deleted here, and says how many that are. Otherwise they would be
// strangers, and somebody would have to look for what is missing.
func (s *AwaySnapshot) leaveOut(erased *erasedSources) int {
	out := map[string]bool{}
	gone := func(source string) bool {
		if erased.whole(source) {
			out[source] = true
		}
		return out[source]
	}
	s.People = slices.DeleteFunc(s.People, func(p AwayPerson) bool { return gone(p.ID) })
	s.Requests = slices.DeleteFunc(s.Requests, func(q bamboohr.AwayRequest) bool { return gone(q.Person) })
	return len(out)
}

// erasedName says whether somebody who was deleted here had this name there, in lower case.
func (a *account) erasedName(name string) bool {
	return slices.ContainsFunc(a.gone, func(p bamboohr.Person) bool {
		text := func(name string) string { return strings.ToLower(strings.TrimSpace(inOne(p.Values[name], " "))) }
		last := text("lastName")
		return name == text("firstName")+" "+last || name == text("preferredName")+" "+last
	})
}
