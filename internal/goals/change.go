package goals

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	mostMilestones = 10
	longTitle      = 1024
	longText       = 65536
	longMilestone  = 100
)

// problems are what is wrong with a request, by field.
type problems map[string]string

func (p problems) err() error {
	if len(p) > 0 {
		return httpapi.Invalid(p)
	}
	return nil
}

// words checks a text that someone has to write, and takes away the spaces around it.
func (p problems) words(name, value string, longest int) string {
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n == 0 || n > longest {
		p[name] = fmt.Sprintf("It must have 1 to %d characters.", longest)
	}
	return value
}

// progress checks a percentage with the day on which the goal was completed.
func (p problems) progress(percent int, on *string, today string) {
	if percent < 0 || percent > 100 {
		p["percentComplete"] = "It must be a whole number from 0 to 100."
	}
	if on == nil {
		return
	}
	if percent != 100 {
		p["completionDate"] = "Only a goal at 100 percent has one."
	} else if !fields.ValidDate(*on) || *on > today {
		p["completionDate"] = "It must be a day like 2026-12-31, and not after today."
	}
}

const ownerMissing = "It must have the id of the employee whose goal it is."

// basics are what every goal has.
type basics struct {
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Due         string  `json:"dueDate"`
	Shared      []int64 `json:"sharedWithEmployeeIds"`
}

func (b *basics) check(p problems, employee int64) {
	b.Title = p.words("title", b.Title, longTitle)
	if b.Description != nil && utf8.RuneCountInString(*b.Description) > longText {
		p["description"] = fmt.Sprintf("It can have at most %d characters.", longText)
	}
	if !fields.ValidDate(b.Due) {
		p["dueDate"] = "It must be a day like 2026-12-31."
	}
	if !contains(b.Shared, employee) {
		p["sharedWithEmployeeIds"] = ownerMissing
	}
}

type newGoal struct {
	basics
	Percent    int     `json:"percentComplete"`
	On         *string `json:"completionDate"`
	Aligned    *int64  `json:"alignsWithOptionId"`
	Milestones *[]struct {
		Title string `json:"title"`
	} `json:"milestones"`
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	if !maySet(v, employee) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to set goals for this employee.")
	}
	body, err := httpapi.ReadKnown[newGoal](w, r)
	if err != nil {
		return err
	}
	wrong := problems{}
	body.check(wrong, employee)
	if body.Milestones != nil {
		if n := len(*body.Milestones); n == 0 || n > mostMilestones {
			wrong["milestones"] = fmt.Sprintf("There must be 1 to %d.", mostMilestones)
		}
		for i := range *body.Milestones {
			one := &(*body.Milestones)[i]
			one.Title = wrong.words("milestones", one.Title, longMilestone)
		}
		// They decide the progress.
		body.Percent = 0
	}
	wrong.progress(body.Percent, body.On, v.Today)
	if body.Aligned != nil && *body.Aligned != 0 && !may(v, &goal{employee: employee}).Align {
		wrong["alignsWithOptionId"] = "Nobody aligns their own goals."
	}
	if err := wrong.err(); err != nil {
		return err
	}
	if body.Percent == 100 && body.On == nil {
		body.On = &v.Today
	}
	ctx := r.Context()
	var g *goal
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO goals (employee_id, title, description, due, percent, completed_on, with_milestones, created_by)
			VALUES ($1, $2, coalesce($3, ''), $4::text::date, $5, $6::text::date, $7, $8) RETURNING id`,
			employee, body.Title, body.Description, body.Due, body.Percent, body.On, body.Milestones != nil, v.User.ID).Scan(&id); err != nil {
			return err
		}
		if body.Milestones != nil {
			for _, one := range *body.Milestones {
				if err := addMilestone(ctx, tx, v, id, employee, one.Title); err != nil {
					return err
				}
			}
		}
		made := &goal{id: id, employee: employee}
		if err := setShares(ctx, tx, v, made, body.Shared); err != nil {
			return err
		}
		if err := align(ctx, tx, v, made, body.Aligned); err != nil {
			return err
		}
		g, err = again(ctx, tx, v, id)
		return err
	})
	if err != nil {
		return err
	}
	return answerGoal(w, http.StatusCreated, v, g)
}

func answerGoal(w http.ResponseWriter, status int, v *access.Viewer, g *goal) error {
	httpapi.JSON(w, status, map[string]any{"goal": asAnswer(v, g)})
	return nil
}

func addMilestone(ctx context.Context, tx pgx.Tx, v *access.Viewer, goal, employee int64, title string) error {
	_, err := tx.Exec(ctx, "INSERT INTO goal_milestones (goal_id, employee_id, title, changed_by) VALUES ($1, $2, $3, $4)", goal, employee, title, v.User.ID)
	return err
}

// again reads a goal that was just changed.
func again(ctx context.Context, tx pgx.Tx, v *access.Viewer, id int64) (*goal, error) {
	all, err := load(ctx, tx, v, "WHERE g.id = $1", id)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, errHidden
	}
	return all[0], nil
}

// change does something to the goal in the path, if allowed says that the viewer may, and
// answers with the goal as it is then.
func (s *Service) change(w http.ResponseWriter, r *http.Request, v *access.Viewer, status int, allowed func(Rights) bool, do func(context.Context, pgx.Tx, *goal) error) error {
	ctx := r.Context()
	var g *goal
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		found, rights, err := find(r, tx, v, true)
		if err != nil {
			return err
		}
		if !allowed(rights) {
			return cannot(found)
		}
		if err := do(ctx, tx, found); err != nil {
			return err
		}
		g, err = again(ctx, tx, v, found.id)
		return err
	}); err != nil {
		return err
	}
	return answerGoal(w, status, v, g)
}

func cannot(g *goal) error {
	if g.closed {
		return httpapi.Fail(http.StatusForbidden, "This goal is closed, or you don't have permission to change it.")
	}
	return httpapi.Fail(http.StatusForbidden, "You don't have permission to do this with the goal.")
}

type progress struct {
	Percent *int    `json:"percentComplete"`
	On      *string `json:"completionDate"`
}

func (s *Service) setProgress(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[progress](w, r)
	if err != nil {
		return err
	}
	wrong := problems{}
	if body.Percent == nil {
		wrong["percentComplete"] = "It is missing."
	} else if wrong.progress(*body.Percent, body.On, v.Today); *body.Percent == 100 && body.On == nil {
		wrong["completionDate"] = "A goal at 100 percent needs the day on which it was completed."
	}
	if err := wrong.err(); err != nil {
		return err
	}
	return s.change(w, r, v, http.StatusOK, func(may Rights) bool { return may.Progress }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		if g.steps {
			return errSteps
		}
		return setPercent(ctx, tx, g.id, *body.Percent, body.On)
	})
}

var errSteps = httpapi.Invalid(map[string]string{"percentComplete": "This goal has milestones, which decide its progress."})

func setPercent(ctx context.Context, tx pgx.Tx, id int64, percent int, on *string) error {
	_, err := tx.Exec(ctx, "UPDATE goals SET percent = $2, completed_on = $3::text::date, changed_at = now() WHERE id = $1", id, percent, on)
	return err
}

// recount works out the progress of a goal from its milestones. The day on which it was
// completed stays while all of them are done.
func recount(ctx context.Context, tx pgx.Tx, id int64, today string) error {
	_, err := tx.Exec(ctx, `UPDATE goals g SET percent = round(100.0 * m.done / m.n), completed_on = CASE WHEN m.done = m.n THEN coalesce(g.completed_on, $2::text::date) END, changed_at = now()
		FROM (SELECT count(*) AS n, count(done_at) AS done FROM goal_milestones WHERE goal_id = $1) m WHERE g.id = $1`, id, today)
	return err
}

func (s *Service) tick(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Complete *bool `json:"complete"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Complete == nil {
		return httpapi.Invalid(map[string]string{"complete": "It must be true or false."})
	}
	return s.change(w, r, v, http.StatusOK, func(may Rights) bool { return may.Progress }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		id, ok := httpapi.ParseID(r.PathValue("milestoneId"))
		at := slices.IndexFunc(g.milestones, func(m milestone) bool { return m.ID == id })
		if !ok || at < 0 {
			return httpapi.Fail(http.StatusNotFound, "There is no such milestone.")
		}
		if (g.milestones[at].DoneAt != nil) == *body.Complete {
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE goal_milestones SET done_at = CASE WHEN $2 THEN now() END, changed_by = $3, changed_at = now() WHERE id = $1", id, *body.Complete, v.User.ID); err != nil {
			return err
		}
		return recount(ctx, tx, g.id, v.Today)
	})
}

// sent is a value of which it matters whether the request has it at all.
type sent[T any] struct {
	is    bool
	value *T
}

// UnmarshalJSON is only called for what the request has.
func (s *sent[T]) UnmarshalJSON(data []byte) error {
	s.is = true
	return json.Unmarshal(data, &s.value)
}

type changedGoal struct {
	basics
	Description sent[string] `json:"description"`
	Percent     *int         `json:"percentComplete"`
	On          *string      `json:"completionDate"`
	Aligned     sent[int64]  `json:"alignsWithOptionId"`
	Enabled     *bool        `json:"milestonesEnabled"`
	Removed     []int64      `json:"deletedMilestoneIds"`
	Milestones  []struct {
		ID    *int64 `json:"id"`
		Title string `json:"title"`
	} `json:"milestones"`
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[changedGoal](w, r)
	if err != nil {
		return err
	}
	return s.change(w, r, v, http.StatusOK, func(may Rights) bool { return may.Edit }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		wrong := problems{}
		body.basics.Description = body.Description.value
		if body.Shared == nil {
			// Not sent. Our own page does so, because the list may have changed since it was read.
			body.Shared = append([]int64{g.employee}, g.shared...)
		}
		body.check(wrong, g.employee)
		steps := g.steps
		if body.Enabled != nil {
			steps = *body.Enabled
		}
		if !steps && body.Enabled != nil && body.Percent == nil {
			body.Percent = new(int)
		}
		switch {
		case steps && body.Enabled == nil && body.Percent != nil:
			return errSteps
		case steps:
			// The milestones decide.
			body.Percent = nil
		case body.Percent != nil:
			wrong.progress(*body.Percent, body.On, v.Today)
		case body.On != nil:
			wrong["completionDate"] = "Send it together with a progress of 100 percent."
		}
		if body.Enabled != nil && steps {
			body.checkMilestones(wrong, g)
		}
		if err := wrong.err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE goals SET title = $2, description = CASE WHEN $3 THEN coalesce($4, '') ELSE description END, due = $5::text::date, with_milestones = $6, changed_at = now()
			WHERE id = $1`, g.id, body.Title, body.Description.is, body.Description.value, body.Due, steps); err != nil {
			return err
		}
		if err := setShares(ctx, tx, v, g, body.Shared); err != nil {
			return err
		}
		// The owner's own wish is left out, as the description says.
		if body.Aligned.is && may(v, g).Align {
			if err := align(ctx, tx, v, g, body.Aligned.value); err != nil {
				return err
			}
		}
		if body.Percent != nil {
			if *body.Percent == 100 && body.On == nil {
				if body.On = g.completedOn; body.On == nil {
					body.On = &v.Today
				}
			}
			if err := setPercent(ctx, tx, g.id, *body.Percent, body.On); err != nil {
				return err
			}
		}
		if body.Enabled == nil {
			return nil
		}
		return s.setMilestones(ctx, tx, v, g, &body)
	})
}

func (body *changedGoal) checkMilestones(wrong problems, g *goal) {
	left := map[int64]bool{}
	for _, m := range g.milestones {
		left[m.ID] = true
	}
	for _, id := range body.Removed {
		if !left[id] {
			wrong["deletedMilestoneIds"] = "Each must be a milestone of this goal, once."
		}
		delete(left, id)
	}
	count := len(left)
	for i := range body.Milestones {
		one := &body.Milestones[i]
		one.Title = wrong.words("milestones", one.Title, longMilestone)
		if one.ID == nil {
			count++
		} else if !left[*one.ID] {
			wrong["milestones"] = "An id must be of a milestone of this goal that stays."
		}
	}
	if count == 0 || count > mostMilestones {
		wrong["milestones"] = fmt.Sprintf("In the end there must be 1 to %d.", mostMilestones)
	}
}

func (s *Service) setMilestones(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, body *changedGoal) error {
	if !*body.Enabled && len(g.milestones) > 0 || len(body.Removed) > 0 {
		if err := s.mayGo(ctx, tx, v, g, goalMade, g.id); err != nil {
			return err
		}
	}
	if !*body.Enabled {
		_, err := tx.Exec(ctx, "DELETE FROM goal_milestones WHERE goal_id = $1", g.id)
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM goal_milestones WHERE goal_id = $1 AND id = ANY ($2)", g.id, body.Removed); err != nil {
		return err
	}
	for _, one := range body.Milestones {
		if one.ID == nil {
			if err := addMilestone(ctx, tx, v, g.id, g.employee, one.Title); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, "UPDATE goal_milestones SET title = $3, changed_by = $4, changed_at = now() WHERE goal_id = $1 AND id = $2 AND title <> $3", g.id, *one.ID, one.Title, v.User.ID); err != nil {
			return err
		}
	}
	return recount(ctx, tx, g.id, v.Today)
}

// end closes a goal. The body can have a comment, or be missing.
func (s *Service) end(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	var body struct {
		Comment *string `json:"comment"`
	}
	start := bufio.NewReader(r.Body)
	if _, err := start.Peek(1); !errors.Is(err, io.EOF) {
		r.Body = struct {
			io.Reader
			io.Closer
		}{start, r.Body}
		if body, err = httpapi.ReadKnown[struct {
			Comment *string `json:"comment"`
		}](w, r); err != nil {
			return err
		}
	}
	if body.Comment != nil && strings.TrimSpace(*body.Comment) == "" {
		body.Comment = nil
	}
	if body.Comment != nil {
		wrong := problems{}
		*body.Comment = wrong.words("comment", *body.Comment, longComment)
		if err := wrong.err(); err != nil {
			return err
		}
	}
	return s.change(w, r, v, http.StatusCreated, func(may Rights) bool { return may.Edit }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		if body.Comment != nil {
			if _, err := addComment(ctx, tx, v, g, *body.Comment); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "UPDATE goals SET closed_at = now(), changed_at = now() WHERE id = $1", g.id)
		return err
	})
}

func (s *Service) reopen(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.change(w, r, v, http.StatusCreated, func(may Rights) bool { return may.Reopen }, func(ctx context.Context, tx pgx.Tx, g *goal) error {
		_, err := tx.Exec(ctx, "UPDATE goals SET closed_at = NULL, changed_at = now() WHERE id = $1", g.id)
		return err
	})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		g, may, err := find(r, tx, v, true)
		if err != nil {
			return err
		}
		if !may.Delete {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to delete this goal. Whoever has a goal that someone else set can close it.")
		}
		if err := s.mayGo(r.Context(), tx, v, g, goalMade, g.id); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), "DELETE FROM goals WHERE id = $1", g.id)
		return err
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
