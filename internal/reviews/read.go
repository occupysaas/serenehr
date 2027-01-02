package reviews

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// reader is who asks for what somebody wrote about a person.
type reader struct {
	// employee is 0 for an account without one, which is nobody's writer and nobody's manager.
	employee int64
	// here is whether they work here.
	here bool
	// writes is whether the manager's review of the person is theirs to write now.
	writes bool
	// role is whether a role lets them read the open reviews of the person. It never does for
	// their own.
	role bool
}

// mayRead is the only place that decides who reads what. c is what is known about the person in
// the round, or nil.
func mayRead(x reader, about int64, p paper, c *choice) bool {
	me := x.employee != 0 && x.here
	if me && p.writer == x.employee {
		return true
	}
	if !p.done || p.aside {
		return false
	}
	if c == nil || !c.opened {
		return me && x.writes && p.kind == Note
	}
	if x.employee != 0 && x.employee == about {
		return me && p.kind != Note
	}
	return x.role || me && c.openedTo == x.employee
}

// readsByRole says whether a role lets the viewer read the open reviews of somebody.
func readsByRole(v *access.Viewer, about int64) bool {
	return about != v.Employee && !v.Away() && v.Field(about, fields.Reviews) >= access.View
}

func (b *board) readerOf(v *access.Viewer, about int64) reader {
	return reader{v.Employee, !v.NotHere(), v.Employee != 0 && slices.ContainsFunc(b.standings[about].Duties, func(d Duty) bool { return d.Kind == Manager && d.Writer == v.Employee }), readsByRole(v, about)}
}

// readable reads the papers about somebody that the viewer may read.
func (b *board) readable(ctx context.Context, db querier, v *access.Viewer, round, about int64) ([]*sheet, error) {
	all, err := sheets(ctx, db, "WHERE p.round_id = $1 AND p.employee_id = $2 ORDER BY p.id", round, about)
	x := b.readerOf(v, about)
	return slices.DeleteFunc(all, func(p *sheet) bool { return !mayRead(x, about, p.paper, b.choices[about]) }), err
}

var errNothingToRead = httpapi.Fail(http.StatusNotFound, "There is nothing to read here.")

// side is what one of both sides wrote.
type side struct {
	Writer  string     `json:"writer"`
	FinalAt *time.Time `json:"finalAt"`
	Answers []answer   `json:"answers"`
	Rating  *int       `json:"rating"`
}

// both shows what is open about somebody: to them, to who wrote the manager's review, and to
// those whose role lets them read it.
func (s *Service) both(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	round, one := httpapi.ParseID(req.PathValue("round"))
	about, two := httpapi.ParseID(req.PathValue("employee"))
	if !one || !two {
		return errNothingToRead
	}
	page := struct {
		Round roundName `json:"round"`
		About person    `json:"about"`
		form
		Self           *side      `json:"self"`
		SelfMissing    *string    `json:"selfMissing"`
		Manager        *side      `json:"manager"`
		ManagerMissing *string    `json:"managerMissing"`
		Notes          []noteText `json:"notes"`
	}{Notes: []noteText{}}
	ctx := req.Context()
	oneSide := false
	if err := s.atOnce(ctx, func(tx pgx.Tx) error {
		rounds, err := load(ctx, tx, "WHERE r.id = $1", round)
		if err != nil {
			return err
		}
		if len(rounds) == 0 {
			return errNothingToRead
		}
		r := rounds[0]
		b, err := boardFor(ctx, tx, r, v.Today, about)
		if err != nil {
			return err
		}
		c := b.choices[about]
		if c == nil || !c.opened {
			return errNothingToRead
		}
		oneSide = v.Employee != 0 && !v.NotHere() && (v.Employee == about || v.Employee == c.openedTo)
		if !oneSide && !readsByRole(v, about) {
			return errNothingToRead
		}
		found, err := b.readable(ctx, tx, v, round, about)
		if err != nil {
			return err
		}
		ids := []int64{about}
		for _, p := range found {
			ids = append(ids, p.writer)
		}
		names, err := named(ctx, tx, v.Today, ids)
		if err != nil {
			return err
		}
		page.Round, page.About, page.form = nameOf(r), names[about].person, r.toRead()
		for _, p := range found {
			text := &side{writerOf(names, p.writer), p.finalAt, p.answers, p.overall}
			switch {
			// A draft is only on the page where it is written.
			case !p.done || p.aside:
			case p.kind == Self:
				page.Self = text
			case p.kind == Manager:
				page.Manager = text
			case p.kind == Note:
				page.Notes = append(page.Notes, noteText{text.Writer, p.note})
			}
		}
		why := func(asked bool) *string {
			reason := "notAsked"
			if asked {
				reason = "notFinished"
			}
			return &reason
		}
		if page.Self == nil {
			page.SelfMissing = why(r.asks("self") && c.self)
		}
		if page.Manager == nil {
			page.ManagerMissing = why(r.asks("manager") && c.manager)
		}
		return nil
	}); err != nil {
		return err
	}
	if !oneSide {
		var opened access.Opened
		opened.Add(v, about, fields.Reviews)
		if err := opened.Save(ctx, s.DB, v); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusOK, page)
	return nil
}

// toRead is the whole form with the ids of its questions.
func (r *round) toRead() form {
	f := form{Questions: slices.Clone(r.Questions), Levels: r.Levels, Overall: r.Overall}
	for i := range f.Questions {
		f.Questions[i].ID = r.questionIDs[i]
	}
	return f
}

// ofPerson lists the open reviews of somebody for those whose role lets them read these.
func (s *Service) ofPerson(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(req)
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	about, ok := httpapi.ParseID(req.PathValue("id"))
	if !ok || !readsByRole(v, about) {
		return errNothingToRead
	}
	rows, err := s.DB.Query(req.Context(), `SELECT r.id::text, r.name, r.starts::text, r.ends::text, p.opened_at FROM review_people p JOIN review_rounds r ON r.id = p.round_id
		WHERE p.employee_id = $1 AND p.opened_at IS NOT NULL ORDER BY r.id DESC LIMIT $2 OFFSET $3`, about, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return err
	}
	type open struct {
		Round    roundName `json:"round"`
		OpenedAt time.Time `json:"openedAt"`
	}
	all, err := pgx.AppendRows([]open{}, rows, func(row pgx.CollectableRow) (o open, err error) {
		return o, row.Scan(&o.Round.ID, &o.Round.Name, &o.Round.Starts, &o.Round.Ends, &o.OpenedAt)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"reviews": all[:min(len(all), pageSize)], "hasMore": len(all) > pageSize})
	return nil
}

// past is something that the viewer can read, or wrote, besides what is to do now.
type past struct {
	round, about int64
	kind         Kind
	state        string
	// readable says that both sides are open. Otherwise it is only the viewer's own text.
	readable bool
}

// mostEarlier is enough for ten years of a manager with ten people.
const mostEarlier = 200

// pastOf finds what the viewer can read besides what mine has: reviews that are open for them,
// and what they wrote themselves.
func pastOf(ctx context.Context, db querier, v *access.Viewer, write []duty, about map[int64]bool) ([]past, error) {
	if v.Employee == 0 || v.NotHere() {
		return nil, nil
	}
	type key struct {
		round, about int64
		kind         Kind
	}
	known := map[key]bool{}
	for _, d := range write {
		known[key{d.round.id, d.about, d.Kind}] = true
	}
	all := []past{}
	rows, err := db.Query(ctx, `SELECT p.round_id, p.employee_id, k.kind, CASE WHEN w.id IS NULL THEN 'open' WHEN w.done_at IS NULL THEN 'begun' ELSE 'done' END, true
		FROM review_people p CROSS JOIN LATERAL (SELECT CASE WHEN p.employee_id = $1 THEN 'self' ELSE 'manager' END AS kind) k
		LEFT JOIN review_papers w ON w.round_id = p.round_id AND w.employee_id = p.employee_id AND w.kind = k.kind AND w.writer_id = $1
		WHERE p.opened_at IS NOT NULL AND (p.employee_id = $1 OR p.opened_to = $1)
		UNION ALL SELECT round_id, employee_id, kind, CASE WHEN done_at IS NULL THEN 'begun' ELSE 'done' END, false FROM review_papers WHERE writer_id = $1
		ORDER BY 1 DESC, 5 DESC`, v.Employee)
	if err != nil {
		return nil, err
	}
	var one past
	_, err = pgx.ForEachRow(rows, []any{&one.round, &one.about, &one.kind, &one.state, &one.readable}, func() error {
		k := key{one.round, one.about, one.kind}
		if !known[k] && !(one.readable && one.kind == Self && about[one.round]) && len(all) < mostEarlier {
			known[k] = true
			all = append(all, one)
		}
		return nil
	})
	return all, err
}

type earlierLine struct {
	Round    roundName `json:"round"`
	Kind     Kind      `json:"kind"`
	About    person    `json:"about"`
	State    string    `json:"state"`
	Readable bool      `json:"readable"`
}

func sortEarlier(all []earlierLine) {
	slices.SortStableFunc(all, func(a, b earlierLine) int {
		return cmp.Or(cmp.Compare(b.Round.Starts, a.Round.Starts), cmp.Compare(len(b.Round.ID), len(a.Round.ID)), cmp.Compare(b.Round.ID, a.Round.ID), byName(a.About, b.About))
	})
}
