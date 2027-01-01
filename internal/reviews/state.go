package reviews

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const mostPeople = 2000

var (
	errDraft   = conflict("draft", "The round hasn't started.")
	errTooMany = conflict("tooMany", "A round can have at most "+strconv.Itoa(mostPeople)+" people.")
)

// step is a change of a round's state.
type step func(ctx context.Context, tx pgx.Tx, r *round, today string) error

// stepping does a step for whoever read the round as it is now.
func (s *Service) stepping(do step) access.Handler {
	return func(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
		body, err := httpapi.Read[struct {
			Version *int `json:"version"`
		}](w, req)
		if err != nil {
			return err
		}
		return s.changing(w, req, body.Version, func(tx pgx.Tx, r *round) error { return do(req.Context(), tx, r, v.Today) })
	}
}

func boardOf(ctx context.Context, db querier, r *round, today string) (*board, error) {
	all, err := boards(ctx, db, []*round{r}, today, nil)
	if err != nil {
		return nil, err
	}
	return all[r.id], nil
}

// start turns the rule of a draft into a list of people.
func start(ctx context.Context, tx pgx.Tx, r *round, today string) error {
	switch r.state() {
	case running:
		return errStarted
	case ended:
		return errEnded
	}
	if len(r.Questions) == 0 || !r.asks("self") && !r.asks("manager") {
		return conflict("form", "There is no question yet.")
	}
	b, err := boardOf(ctx, tx, r, today)
	if err != nil {
		return err
	}
	n := b.count()
	switch {
	case n.People == 0:
		return conflict("empty", "Nobody is in the round.")
	case n.People > mostPeople:
		return errTooMany
	case n.Decisions > 0:
		return &httpapi.Error{Status: http.StatusConflict, Message: "Somebody has to decide about some people first.", Fields: map[string]string{"reason": "decisions", "count": strconv.Itoa(n.Decisions)}}
	}
	// Whoever could be in it and isn't has a row too. Otherwise they would look as if they had
	// just joined.
	ids, taken := []int64{}, []bool{}
	for id, one := range b.standings {
		could, _ := r.inPlaces(b.facts, id, today)
		if one.In || b.choices[id] != nil || could && b.facts.here(id, today) {
			ids, taken = append(ids, id), append(taken, one.In)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO review_people AS p (round_id, employee_id, taken, added_on, asked_on)
		SELECT $1, e.id, x.taken, CASE WHEN x.taken THEN $4::text::date END, CASE WHEN NOT x.taken THEN $4::text::date END
		FROM unnest($2::bigint[], $3::boolean[]) x(id, taken) JOIN employees e ON e.id = x.id
		ON CONFLICT (round_id, employee_id) DO UPDATE SET taken = excluded.taken, added_on = excluded.added_on, asked_on = excluded.asked_on`, r.id, ids, taken, today); err != nil {
		return err
	}
	return r.set(ctx, tx, "started_at = now()")
}

func (r *round) set(ctx context.Context, tx pgx.Tx, what string) error {
	_, err := tx.Exec(ctx, "UPDATE review_rounds SET "+what+", version = version + 1, changed_at = now() WHERE id = $1", r.id)
	return err
}

// withdraw makes a draft of a round in which nobody ever began to write. What somebody decided
// about single people stays.
func withdraw(ctx context.Context, tx pgx.Tx, r *round, _ string) error {
	switch r.state() {
	case draft:
		return errDraft
	case ended:
		return errEnded
	}
	var begun bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM review_papers WHERE round_id = $1)", r.id).Scan(&begun); err != nil {
		return err
	}
	if begun {
		return conflict("begun", "Somebody has begun to write.")
	}
	if _, err := tx.Exec(ctx, "DELETE FROM review_people WHERE round_id = $1 AND single IS NULL AND self AND manager AND NOT chosen", r.id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE review_people SET taken = NULL, added_on = NULL, asked_on = NULL, returned_for = NULL, kept_for_id = NULL WHERE round_id = $1", r.id); err != nil {
		return err
	}
	return r.set(ctx, tx, "started_at = NULL")
}

// end keeps who wrote what as it is now, and opens what is final.
func end(ctx context.Context, tx pgx.Tx, r *round, today string) error {
	switch r.state() {
	case draft:
		return errDraft
	case ended:
		return errEnded
	}
	b, err := boardOf(ctx, tx, r, today)
	if err != nil {
		return err
	}
	people, duties := [][]any{}, [][]any{}
	for id, one := range b.standings {
		if !one.In {
			continue
		}
		people = append(people, []any{r.id, id, one.Stopped})
		for _, d := range one.Duties {
			writer := &d.Writer
			if d.Writer == 0 {
				writer = nil
			}
			duties = append(duties, []any{r.id, id, string(d.Kind), writer, d.Begun, d.Done})
		}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"review_ended_people"}, []string{"round_id", "employee_id", "stopped"}, pgx.CopyFromRows(people)); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"review_ended"}, []string{"round_id", "employee_id", "kind", "writer_id", "begun", "done"}, pgx.CopyFromRows(duties)); err != nil {
		return err
	}
	// Nobody waits any longer. What is final can be read, also about those who left.
	final := []int64{}
	for id, one := range b.standings {
		if one.In && !one.Opened && slices.ContainsFunc(b.papers[id], func(p paper) bool { return p.kind != Note && p.done && !p.aside }) {
			final = append(final, id)
		}
	}
	if err := b.open(ctx, tx, r, final, today); err != nil {
		return err
	}
	return r.set(ctx, tx, "ended_at = now()")
}

// reopen lets a round that ended go on with today's managers.
func reopen(ctx context.Context, tx pgx.Tx, r *round, _ string) error {
	switch r.state() {
	case draft:
		return errDraft
	case running:
		return errStarted
	}
	for _, table := range []string{"review_ended", "review_ended_people"} {
		if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE round_id = $1", r.id); err != nil {
			return err
		}
	}
	return r.set(ctx, tx, "ended_at = NULL")
}
