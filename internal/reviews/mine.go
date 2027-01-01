package reviews

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// duty is something that the viewer has to write.
type duty struct {
	round *round
	about int64
	Duty
}

// atOnce is for reading what belongs together. All of it is of the same moment, so that nobody gets
// the questions of one and the people of another.
func (s *Service) atOnce(ctx context.Context, read func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, read)
}

// mine finds what the viewer has to write in rounds that run, and where somebody writes about
// them. It only works out the standings of people whom the viewer could have something to do with.
func mine(ctx context.Context, db querier, v *access.Viewer) (write []duty, rounds []*round, standings map[int64]*board, err error) {
	if v.Employee == 0 || v.NotHere() {
		return nil, nil, nil, nil
	}
	if rounds, err = load(ctx, db, "WHERE r.started_at IS NOT NULL AND r.ended_at IS NULL ORDER BY r.id"); err != nil || len(rounds) == 0 {
		return nil, nil, nil, err
	}
	rows, err := db.Query(ctx, `SELECT $1::bigint UNION SELECT employee_id FROM job_rows WHERE manager_id = $1
		UNION SELECT employee_id FROM review_people WHERE writer_id = $1 UNION SELECT employee_id FROM review_papers WHERE writer_id = $1`, v.Employee)
	if err != nil {
		return nil, nil, nil, err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, nil, nil, err
	}
	if standings, err = boards(ctx, db, rounds, v.Today, candidates); err != nil {
		return nil, nil, nil, err
	}
	for _, r := range rounds {
		for _, id := range candidates {
			for _, d := range standings[r.id].standings[id].Duties {
				if d.Writer == v.Employee {
					write = append(write, duty{r, id, d})
				}
			}
		}
	}
	return write, rounds, standings, nil
}

// Has says whether the viewer has anything on the page about reviews. Whoever has the permission
// but can't use it reads there what is missing.
func (s *Service) Has(ctx context.Context, v *access.Viewer) (bool, error) {
	if v.May(access.ManageReviews) && !v.Away() {
		return true, nil
	}
	has := false
	err := s.atOnce(ctx, func(tx pgx.Tx) error {
		write, rounds, standings, err := mine(ctx, tx, v)
		if err != nil {
			return err
		}
		has = len(write) > 0 || slices.ContainsFunc(rounds, func(r *round) bool { return standings[r.id].standings[v.Employee].In })
		if !has {
			before, err := pastOf(ctx, tx, v, nil, nil)
			has = len(before) > 0
			return err
		}
		return nil
	})
	return has, err
}

// due is the day on which something has to be final: the later one of the round's and the
// person's own. The manager's is never before the self-review's. Notes have the round's.
func (r *round) due(c *choice, kind Kind) string {
	if c == nil {
		c = &choice{}
	}
	switch kind {
	case Self:
		return max(r.selfDue, c.selfDue)
	case Manager:
		day := max(r.managerDue, c.managerDue)
		if c.self {
			day = max(day, c.selfDue)
		}
		return day
	}
	return r.selfDue
}

// form is what the writer is asked. A note is one text without questions.
func (d duty) form() form {
	f := form{Questions: []question{}, Levels: []level{}}
	if d.Kind == Note {
		return f
	}
	for i, q := range d.round.Questions {
		q.ID = d.round.questionIDs[i]
		if q.Asks == string(d.Kind) || q.Asks == "both" {
			f.Questions = append(f.Questions, q)
		}
	}
	f.Levels, f.Overall = d.round.Levels, d.round.Overall && d.Kind == Manager
	return f
}

type roundName struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
}

func nameOf(r *round) roundName { return roundName{text(r.id), r.name, r.starts, r.ends} }

// own has what the viewer writes, and who writes about them. Writing about somebody shows their
// name and job title, and nothing else of them.
func (s *Service) own(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	type subject struct {
		person
		Job string `json:"jobTitle"`
	}
	type toWrite struct {
		Round roundName `json:"round"`
		Kind  Kind      `json:"kind"`
		About subject   `json:"about"`
		Due   string    `json:"due"`
		State string    `json:"state"`
		// OtherFinal is nil if there is no other side.
		OtherFinal *bool `json:"otherFinal"`
		Opened     bool  `json:"opened"`
		form
	}
	type aboutMe struct {
		Round         roundName `json:"round"`
		SelfDue       string    `json:"selfDue"`
		ManagerDue    string    `json:"managerDue"`
		ManagerReview bool      `json:"managerReview"`
		// Writer is nil while somebody has to decide.
		Writer *person  `json:"writer"`
		Notes  []string `json:"notes"`
		// SelfFinal and ManagerFinal are all that is told before both are open.
		SelfFinal    bool `json:"selfFinal"`
		ManagerFinal bool `json:"managerFinal"`
		Opened       bool `json:"opened"`
	}
	answer := struct {
		Write   []toWrite     `json:"write"`
		About   []aboutMe     `json:"about"`
		Earlier []earlierLine `json:"earlier"`
	}{[]toWrite{}, []aboutMe{}, []earlierLine{}}
	ctx := req.Context()
	var write []duty
	var rounds []*round
	var standings map[int64]*board
	var names map[int64]details
	if err := s.atOnce(ctx, func(tx pgx.Tx) (err error) {
		if write, rounds, standings, err = mine(ctx, tx, v); err != nil {
			return err
		}
		ids := []int64{}
		for _, d := range write {
			ids = append(ids, d.about)
		}
		for _, r := range rounds {
			for _, d := range standings[r.id].standings[v.Employee].Duties {
				ids = append(ids, d.Writer)
			}
		}
		in := map[int64]bool{}
		for _, r := range rounds {
			in[r.id] = standings[r.id].standings[v.Employee].In
		}
		before, err := pastOf(ctx, tx, v, write, in)
		if err != nil {
			return err
		}
		wanted, old := []int64{}, map[int64]*round{}
		for _, one := range before {
			ids, wanted = append(ids, one.about), append(wanted, one.round)
		}
		them, err := load(ctx, tx, "WHERE r.id = ANY ($1)", wanted)
		if err != nil {
			return err
		}
		for _, r := range them {
			old[r.id] = r
		}
		if names, err = named(ctx, tx, v.Today, ids); err != nil {
			return err
		}
		for _, one := range before {
			answer.Earlier = append(answer.Earlier, earlierLine{nameOf(old[one.round]), one.kind, names[one.about].person, one.state, one.readable})
		}
		sortEarlier(answer.Earlier)
		return nil
	}); err != nil {
		return err
	}
	due := func(d duty) string { return d.round.due(standings[d.round.id].choices[d.about], d.Kind) }
	slices.SortStableFunc(write, func(a, b duty) int {
		later := func(d duty) int {
			if d.Done {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(later(a), later(b)), cmp.Compare(due(a), due(b)), byName(names[a.about].person, names[b.about].person))
	})
	for _, d := range write {
		b := standings[d.round.id]
		answer.Write = append(answer.Write, toWrite{nameOf(d.round), d.Kind, subject{names[d.about].person, names[d.about].job}, due(d), d.state(),
			(&desk{round: d.round, board: b, duty: d, has: true}).otherFinal(), b.standings[d.about].Opened, d.form()})
	}
	for _, r := range rounds {
		b := standings[r.id]
		one := b.standings[v.Employee]
		if !one.In {
			continue
		}
		c := b.choices[v.Employee]
		me := aboutMe{Round: nameOf(r), SelfDue: r.due(c, Self), ManagerDue: r.due(c, Manager), ManagerReview: r.asks("manager") && (c == nil || c.manager), Notes: []string{},
			SelfFinal: b.final(v.Employee, Self), ManagerFinal: b.final(v.Employee, Manager), Opened: one.Opened}
		for _, d := range one.Duties {
			switch d.Kind {
			case Manager:
				me.Writer = who(names, d.Writer)
			case Note:
				if n := who(names, d.Writer); n != nil {
					me.Notes = append(me.Notes, n.Name)
				}
			}
		}
		answer.About = append(answer.About, me)
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}
