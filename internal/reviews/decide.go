package reviews

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// decision is what somebody says about one person of a round.
type decision struct {
	Do string `json:"do"`
	// Seen is the person's as it was read. It is empty for somebody who wasn't in the list.
	Seen   string `json:"seen"`
	Writer string `json:"writer"`
	// SelfDue and ManagerDue are for more time.
	SelfDue    *string `json:"selfDue"`
	ManagerDue *string `json:"managerDue"`
}

// ownWriter are the decisions about who writes and until when, which nobody makes about themselves.
var ownWriter = []string{"choose", "follow", "keep", "give", "selfOnly", "managerOnly", "both", "moreTime"}

var (
	errDone    = conflict("done", "It is written already, so this can't change anymore.")
	errNotHere = conflict("notHere", "This person doesn't work here.")
)

func wrongField(name, message string) error {
	return httpapi.Invalid(map[string]string{name: message})
}

// decide does what somebody decided about one person, if the person still stands where the page
// showed them.
func (s *Service) decide(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	body, err := httpapi.Read[decision](w, req)
	if err != nil {
		return err
	}
	none := httpapi.Fail(http.StatusNotFound, "There is no employee with this id.")
	id, ok := httpapi.ParseID(req.PathValue("employee"))
	if !ok {
		return none
	}
	if id == v.Employee && !v.User.Administrator && slices.Contains(ownWriter, body.Do) {
		return httpapi.Fail(http.StatusForbidden, "Somebody else has to decide who writes about you.")
	}
	ctx := req.Context()
	var now member
	old := false
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		r, err := find(req, tx, true)
		if err != nil {
			return err
		}
		if r.state() == ended {
			return errEnded
		}
		b, err := boardFor(ctx, tx, r, v.Today, id)
		if err != nil {
			return err
		}
		if _, known := b.facts.account[id]; !known {
			return none
		}
		old = body.Seen != b.standings[id].seen(b.choices[id]) && (body.Seen != "" || b.listed(r, id))
		if !old {
			if err := b.apply(ctx, tx, r, id, body, v.Today); err != nil {
				return err
			}
			if _, err := openIfReady(ctx, tx, r, id, v.Today); err != nil {
				return err
			}
			if b, err = boardFor(ctx, tx, r, v.Today, id); err != nil {
				return err
			}
		}
		now, err = b.alone(ctx, tx, r, id, v.Today)
		return err
	}); err != nil {
		return err
	}
	if old {
		type detail struct {
			Message string            `json:"message"`
			Fields  map[string]string `json:"fields"`
		}
		httpapi.JSON(w, http.StatusConflict, struct {
			Error  detail `json:"error"`
			Person member `json:"person"`
		}{detail{"Something about this person changed meanwhile.", map[string]string{"reason": "changed"}}, now})
		return nil
	}
	httpapi.JSON(w, http.StatusOK, now)
	return nil
}

// boardFor is a board with one person.
func boardFor(ctx context.Context, db querier, r *round, today string, id int64) (*board, error) {
	all, err := boards(ctx, db, []*round{r}, today, []int64{id})
	if err != nil {
		return nil, err
	}
	return all[r.id], nil
}

// alone is a person as in the list.
func (b *board) alone(ctx context.Context, db querier, r *round, id int64, today string) (member, error) {
	ids := []int64{}
	for other := range b.facts.account {
		ids = append(ids, other)
	}
	names, err := named(ctx, db, today, ids)
	if err != nil {
		return member{}, err
	}
	one := []member{b.member(r, id, names, today)}
	if err := b.absences(ctx, db, r, one, today); err != nil {
		return member{}, err
	}
	err = otherRounds(ctx, db, r.id, one)
	return one[0], err
}

// apply changes what is known about a person, and moves begun reviews to and from their place.
func (b *board) apply(ctx context.Context, tx pgx.Tx, r *round, id int64, body decision, today string) error {
	was := b.standings[id]
	c := choice{self: true, manager: true}
	if known := b.choices[id]; known != nil {
		c = *known
	}
	impossible := wrongField("do", "This isn't possible for this person.")
	if c.opened && !slices.Contains([]string{"add", "takeOut", "leaveOut"}, body.Do) {
		return errOpened
	}
	yes, no := true, false
	follow := func() { c.manager, c.chosen, c.writer, c.keptFor = true, false, 0, 0 }
	_, _, left := b.facts.stay(id, today)
	switch body.Do {
	case "add":
		if !b.facts.here(id, today) {
			return errNotHere
		}
		if r.state() == running && !was.In {
			var full bool
			if err := tx.QueryRow(ctx, "SELECT count(*) >= $2 FROM review_people WHERE round_id = $1 AND taken", r.id, mostPeople).Scan(&full); err != nil {
				return err
			}
			if full {
				return errTooMany
			}
			c.taken, c.addedOn, c.askedOn = &yes, today, ""
			if left >= today {
				c.returnedFor = left
			}
		}
		c.single = &yes
	case "takeOut", "leaveOut":
		c.single = &no
		if r.state() == running {
			c.taken, c.addedOn, c.askedOn = &no, "", today
		}
	default:
		if !was.In {
			return impossible
		}
		switch body.Do {
		case "goOn":
			if !slices.Contains(was.Asks, returned) {
				return impossible
			}
			c.returnedFor = left
		case "keep":
			if !slices.Contains(was.Asks, newManager) {
				return impossible
			}
			c.keptFor = was.Manager
		case "give":
			if b.facts.unable(was.Manager, today) != "" {
				return impossible
			}
			follow()
		case "follow":
			follow()
		case "choose":
			writer, ok := httpapi.ParseID(body.Writer)
			if !ok || writer == id {
				return wrongField("writer", "It must be somebody else who works here.")
			}
			f, err := loadFacts(ctx, tx, []int64{}, []int64{writer})
			if err != nil {
				return err
			}
			if _, known := f.account[writer]; !known || f.unable(writer, today) != "" {
				return wrongField("writer", "It must be somebody who works here and has an account.")
			}
			follow()
			c.chosen, c.writer = true, writer
		case "selfOnly":
			if !r.asks("self") {
				return impossible
			}
			follow()
			c.self, c.manager = true, false
		case "managerOnly":
			if !r.asks("manager") {
				return impossible
			}
			c.self, c.manager = false, true
		case "both":
			c.self, c.manager = true, true
		case "moreTime":
			if err := b.moreTime(r, id, &c, body, today); err != nil {
				return err
			}
		default:
			return wrongField("do", "Nobody can do this.")
		}
	}
	// The log names who writes now, also if the decision only says "today's manager".
	writes := ""
	switch body.Do {
	case "give", "follow":
		if was.Manager != 0 {
			writes = text(was.Manager)
		}
	case "keep":
		for _, d := range was.Duties {
			if d.Kind == Manager {
				writes = text(d.Writer)
			}
		}
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('serenehr.review_writer', $1, true)", writes); err != nil {
		return err
	}
	if err := b.move(ctx, tx, id, &c, was.Manager, body.Do); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO review_people (round_id, employee_id, single, taken, self, manager, chosen, writer_id, kept_for_id, added_on, asked_on, returned_for, self_due, manager_due)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8::bigint, 0), nullif($9::bigint, 0), nullif($10, '')::date, nullif($11, '')::date, nullif($12, '')::date, nullif($13, '')::date, nullif($14, '')::date)
		ON CONFLICT (round_id, employee_id) DO UPDATE SET single = excluded.single, taken = excluded.taken, self = excluded.self, manager = excluded.manager, chosen = excluded.chosen,
			writer_id = excluded.writer_id, kept_for_id = excluded.kept_for_id, added_on = excluded.added_on, asked_on = excluded.asked_on, returned_for = excluded.returned_for,
			self_due = excluded.self_due, manager_due = excluded.manager_due`,
		r.id, id, c.single, c.taken, c.self, c.manager, c.chosen, c.writer, c.keptFor, c.addedOn, c.askedOn, c.returnedFor, c.selfDue, c.managerDue)
	return err
}

// moreTime gives somebody a later date for what is still missing about them.
func (b *board) moreTime(r *round, id int64, c *choice, body decision, today string) error {
	wrong, missing := map[string]string{}, b.unfinished(r, id)
	days := map[Kind]string{}
	for _, one := range []struct {
		name string
		kind Kind
		day  *string
	}{{"selfDue", Self, body.SelfDue}, {"managerDue", Manager, body.ManagerDue}} {
		switch {
		case one.day == nil:
		case !slices.Contains(missing, one.kind):
			wrong[one.name] = "Nobody has to write this now."
		case !isDay(*one.day):
			wrong[one.name] = "It must be a day such as 2026-12-31."
		case *one.day <= r.due(c, one.kind) || *one.day < today:
			wrong[one.name] = "It must be later than the day that counts now, and not in the past."
		default:
			days[one.kind] = *one.day
		}
	}
	if len(wrong) == 0 && len(days) == 0 {
		wrong["selfDue"] = "It is missing."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	c.selfDue, c.managerDue = max(c.selfDue, days[Self]), max(c.managerDue, days[Manager])
	if c.selfDue > r.due(&choice{managerDue: c.managerDue}, Manager) {
		c.managerDue = c.selfDue
	}
	return nil
}

// move sets a begun review aside that somebody else gets, and brings back what the one who gets
// it had begun before. What is done never moves.
func (b *board) move(ctx context.Context, tx pgx.Tx, id int64, c *choice, manager int64, do string) error {
	if !slices.Contains([]string{"give", "follow", "choose", "selfOnly", "managerOnly", "both"}, do) {
		return nil
	}
	writer := manager
	if c.chosen {
		writer = c.writer
	}
	if !c.manager {
		writer = 0
	}
	var begun, before *paper
	for i, p := range b.papers[id] {
		switch {
		case p.kind == Self && p.done && !c.self:
			return errDone
		case p.kind == Manager && !p.aside:
			begun = &b.papers[id][i]
		case p.kind == Manager && p.aside && p.writer == writer && writer != 0:
			before = &b.papers[id][i]
		}
	}
	if begun != nil && do != "managerOnly" && do != "both" && (begun.writer != writer || !c.manager) {
		if begun.done {
			return errDone
		}
		if _, err := tx.Exec(ctx, "UPDATE review_papers SET set_aside_at = now() WHERE id = $1", begun.id); err != nil {
			return err
		}
		begun = nil
	}
	if begun == nil && before != nil {
		_, err := tx.Exec(ctx, "UPDATE review_papers SET set_aside_at = NULL WHERE id = $1", before.id)
		return err
	}
	return nil
}
