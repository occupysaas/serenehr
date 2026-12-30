package goals

import (
	"context"
	"fmt"
	"net/http"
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
		p["sharedWithEmployeeIds"] = "It must have the id of the employee whose goal it is."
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
