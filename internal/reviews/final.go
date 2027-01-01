package reviews

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// lacks says what has to be answered before the viewer can finalize, by field.
func (d *desk) lacks() map[string]string {
	const message = "It is missing."
	missing := map[string]string{}
	p := d.sheet
	if p == nil {
		p = &sheet{}
	}
	if d.duty.Kind == Note {
		if blank(p.note) {
			missing["note"] = message
		}
		return missing
	}
	f := d.duty.form()
	for _, q := range f.Questions {
		if q.Required && !slices.ContainsFunc(p.answers, func(a answer) bool { return a.Question == q.ID }) {
			missing["question."+q.ID] = message
		}
	}
	if f.Overall && p.overall == nil {
		missing["rating"] = message
	}
	if len(missing) == 0 && len(p.answers) == 0 && p.overall == nil {
		missing["answers"] = message
	}
	return missing
}

// finalize says that the viewer is done. When that is true of both sides, both can read.
func (s *Service) finalize(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	opened := false
	done, err := s.turn(w, req, v, func(tx pgx.Tx, d *desk, says turning) error {
		if missing := d.lacks(); len(missing) > 0 {
			missing["reason"] = "missing"
			return &httpapi.Error{Status: http.StatusConflict, Message: "Something has to be answered first.", Fields: missing}
		}
		if d.sheet.done {
			return errFinal
		}
		// What somebody else had got for a while is theirs again.
		if _, err := tx.Exec(req.Context(), "UPDATE review_papers SET done_at = now(), set_aside_at = NULL, version = version + 1 WHERE id = $1", d.sheet.id); err != nil {
			return err
		}
		var err error
		opened, err = openIfReady(req.Context(), tx, d.round, d.duty.about, v.Today)
		if err == nil && opened && says.Opens != nil && !*says.Opens {
			return errOpens
		}
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, struct {
		saved
		Opened bool `json:"opened"`
	}{done, opened})
	return nil
}

// takeBack lets the viewer go on with what was final, as long as the other side hasn't read it.
func (s *Service) takeBack(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	done, err := s.turn(w, req, v, func(tx pgx.Tx, d *desk, _ turning) error {
		if d.sheet == nil || !d.sheet.done {
			return errChanged
		}
		_, err := tx.Exec(req.Context(), "UPDATE review_papers SET done_at = NULL, version = version + 1 WHERE id = $1", d.sheet.id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, done)
	return nil
}

var errOpens = conflict("opens", "The other side is final now, so this opens at once.")

// turning is what the page knew when somebody finalized or took back.
type turning struct {
	Version *int   `json:"version"`
	Writer  string `json:"writer"`
	// Opens is false if the page said that it can still be taken back.
	Opens *bool `json:"opens"`
}

// turn does something with a paper that the viewer read as it is now, and says how it is after.
func (s *Service) turn(w http.ResponseWriter, req *http.Request, v *access.Viewer, do func(pgx.Tx, *desk, turning) error) (done saved, err error) {
	body, err := httpapi.Read[turning](w, req)
	if err != nil {
		return done, err
	}
	if body.Version == nil {
		return done, httpapi.Invalid(map[string]string{"version": "It is missing."})
	}
	return done, s.writing(req, v, body.Writer, func(tx pgx.Tx, d *desk) error {
		version := 0
		if d.sheet != nil {
			version = d.sheet.version
		}
		if *body.Version != version {
			return errChanged
		}
		if err := do(tx, d, body); err != nil {
			return err
		}
		done = saved{Duty{Begun: true, Done: !d.sheet.done}.state(), version + 1}
		return nil
	})
}

// final says whether a self-review or manager's review about somebody is final.
func (b *board) final(id int64, kind Kind) bool {
	return slices.ContainsFunc(b.papers[id], func(p paper) bool { return p.kind == kind && p.done && !p.aside })
}

// unfinished are the self-review and the manager's review that somebody is still to get, also if
// nobody can write them now. Nobody waits for a note.
func (b *board) unfinished(r *round, id int64) []Kind {
	s, c := b.standings[id], b.choices[id]
	all := []Kind{}
	if r.state() != running || !s.In || s.Stopped || s.Opened {
		return all
	}
	for _, kind := range []Kind{Self, Manager} {
		if !r.asks(string(kind)) || c != nil && !(kind == Self && c.self || kind == Manager && c.manager) {
			continue
		}
		if !b.final(id, kind) {
			all = append(all, kind)
		}
	}
	return all
}

// opensAtEnd says whether something final about somebody, also if they left, opens when the round ends.
func (b *board) opensAtEnd(id int64) bool {
	s := b.standings[id]
	return s.In && !s.Opened && (b.final(id, Self) || b.final(id, Manager))
}

// ready says whether everything that both sides wait for is final.
func (b *board) ready(r *round, id int64) bool {
	s := b.standings[id]
	return r.state() == running && s.In && !s.Stopped && !s.Opened && len(s.Asks) == 0 && len(b.unfinished(r, id)) == 0
}

// openIfReady opens what both sides wrote about somebody as soon as both are final. Whoever calls
// it has locked the person's row or the round.
func openIfReady(ctx context.Context, tx pgx.Tx, r *round, id int64, today string) (bool, error) {
	b, err := boardFor(ctx, tx, r, today, id)
	if err != nil || !b.ready(r, id) {
		return false, err
	}
	return true, b.open(ctx, tx, r, []int64{id}, today)
}

// open lets both sides read what is final about these people, for good, and tells them.
func (b *board) open(ctx context.Context, tx pgx.Tx, r *round, ids []int64, today string) error {
	to := []int64{}
	for _, id := range ids {
		to = append(to, b.reader(id, today))
	}
	rows, err := tx.Query(ctx, `UPDATE review_people p SET opened_at = now(), opened_to = e.id FROM unnest($2::bigint[], $3::bigint[]) x(id, reader) LEFT JOIN employees e ON e.id = x.reader
		WHERE p.round_id = $1 AND p.employee_id = x.id AND p.opened_at IS NULL RETURNING p.employee_id, coalesce(p.opened_to, 0)`, r.id, ids, to)
	if err != nil {
		return err
	}
	opened := map[int64]int64{}
	var id, reader int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &reader}, func() error {
		opened[id] = reader
		return nil
	}); err != nil {
		return err
	}
	return b.tellOpened(ctx, tx, r, opened)
}

// reader is who gets to read besides the person: whoever wrote or began the manager's review,
// or else today's manager.
func (b *board) reader(id int64, today string) int64 {
	for _, p := range b.papers[id] {
		if p.kind == Manager && !p.aside {
			return p.writer
		}
	}
	if jobs := b.facts.jobsUntil(id, today); len(jobs) > 0 {
		return jobs[len(jobs)-1].manager
	}
	return 0
}
