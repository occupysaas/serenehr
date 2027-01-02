package goals

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// These operations are for the browser: they have pages, names and what the viewer may do.

// ownStates are the names of the states here.
var ownStates = map[string]string{"in_progress": "inProgress", "completed": "completed", "closed": "closed"}

// Line is a goal in a list.
type Line struct {
	ID        string  `json:"id"`
	Employee  string  `json:"employeeId"`
	Name      string  `json:"employeeName"`
	Title     string  `json:"title"`
	Due       string  `json:"dueDate"`
	Percent   int     `json:"percentComplete"`
	State     string  `json:"state"`
	Completed *string `json:"completedOn"`
	Steps     int     `json:"milestones"`
	Done      int     `json:"milestonesDone"`
	Comments  int     `json:"comments"`
}

// lines adds the names of the owners and the number of comments.
func asLines(ctx context.Context, db querier, v *access.Viewer, goals []*goal) ([]Line, error) {
	owners := []int64{}
	for _, g := range goals {
		owners = append(owners, g.employee)
	}
	people, err := named(ctx, db, v, owners)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, p := range people {
		names[*p.Employee] = p.name
	}
	comments, err := countComments(ctx, db, goals)
	if err != nil {
		return nil, err
	}
	all := []Line{}
	for _, g := range goals {
		one := Line{ID: text(g.id), Employee: text(g.employee), Name: names[g.employee], Title: g.title, Due: g.due, Percent: g.percent, State: ownStates[g.state()],
			Completed: g.completedOn, Steps: len(g.milestones), Comments: comments[g.id]}
		for _, m := range g.milestones {
			if m.DoneAt != nil {
				one.Done++
			}
		}
		all = append(all, one)
	}
	return all, nil
}

// page answers with a page of the goals for which where is true, and how many there are in each
// state. where has one parameter, $1. more goes into the answer too.
func (s *Service) page(w http.ResponseWriter, r *http.Request, v *access.Viewer, where string, arg int64, more map[string]any) error {
	ctx := r.Context()
	q := httpapi.ReadQuery(r)
	state, page := q.OneOf("state", "inProgress", "completed", "closed"), q.Int("page", 1, 1, 100000)
	if err := q.Err(); err != nil {
		return err
	}
	wanted := []string{}
	for theirs, own := range ownStates {
		if state == "" || state == own {
			wanted = append(wanted, theirs)
		}
	}
	all, err := load(ctx, s.DB, v, "WHERE "+where+" AND "+stateSQL+" = ANY ($2) ORDER BY g.due, g.id LIMIT $3 OFFSET $4", arg, wanted, most+1, (page-1)*most)
	if err != nil {
		return err
	}
	lines, err := asLines(ctx, s.DB, v, all[:min(len(all), most)])
	if err != nil {
		return err
	}
	counts, err := s.count(ctx, where, arg)
	if err != nil {
		return err
	}
	answer := map[string]any{"goals": lines, "hasMore": len(all) > most,
		"counts": map[string]int{"inProgress": counts["in_progress"], "completed": counts["completed"], "closed": counts["closed"]}}
	for name, value := range more {
		answer[name] = value
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// Of has the goals of somebody that matter for a time, as far as the viewer may see
// them: those still open, and those that were due, reached or closed then.
func Of(ctx context.Context, db querier, v *access.Viewer, employee int64, first, last string) ([]Line, error) {
	all := v.Field(employee, fields.Goals) >= access.View
	found, err := load(ctx, db, v, "WHERE "+ofOne+` AND ($5 OR EXISTS (SELECT FROM goal_shares x WHERE x.goal_id = g.id AND x.shared_with = $6)) AND (`+stateSQL+` = 'in_progress' OR g.due BETWEEN $2::text::date AND $3::text::date
		OR g.completed_on BETWEEN $2::text::date AND $3::text::date OR g.closed_at::date BETWEEN $2::text::date AND $3::text::date) ORDER BY g.due, g.id LIMIT $4`, employee, first, last, most, all, v.Employee)
	if err != nil {
		return nil, err
	}
	return asLines(ctx, db, v, slices.DeleteFunc(found, func(g *goal) bool { return !all && !may(v, g).See }))
}

const ofOne = "g.employee_id = $1"

func (s *Service) pageOf(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	r.SetPathValue("employeeId", r.PathValue("id"))
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	return s.page(w, r, v, ofOne, employee, map[string]any{"canCreate": maySet(v, employee), "canAlign": may(v, &goal{employee: employee}).Align})
}

func (s *Service) shared(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	me := v.Employee
	if v.Away() {
		// Nothing is shared with those who aren't here.
		me = 0
	}
	return s.page(w, r, v, "EXISTS (SELECT FROM goal_shares x WHERE x.goal_id = g.id AND x.shared_with = $1)", me, nil)
}

// own finds the goal in a path that has only its id. A hidden one is like one that doesn't exist.
func own(r *http.Request, db querier, v *access.Viewer) (*goal, Rights, error) {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return nil, Rights{}, errNone
	}
	all, err := load(r.Context(), db, v, "WHERE g.id = $1", id)
	if err == nil && len(all) == 0 {
		err = errNone
	}
	if err != nil {
		return nil, Rights{}, err
	}
	return all[0], may(v, all[0]), nil
}

func (s *Service) details(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	g, rights, err := own(r, s.DB, v)
	if err != nil {
		return err
	}
	lines, err := asLines(ctx, s.DB, v, []*goal{g})
	if err != nil {
		return err
	}
	type step struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Done  bool   `json:"done"`
	}
	type sharer struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	answer := struct {
		Line
		Description string   `json:"description"`
		Steps       []step   `json:"steps"`
		Shared      []sharer `json:"sharedWith"`
		Aligned     *sharer  `json:"alignedWith"`
		Rights      Rights   `json:"rights"`
	}{Line: lines[0], Description: g.description, Steps: []step{}, Shared: []sharer{}, Rights: rights}
	for _, m := range g.milestones {
		answer.Steps = append(answer.Steps, step{text(m.ID), m.Title, m.DoneAt != nil})
	}
	if len(g.shared) > 0 {
		people, err := named(ctx, s.DB, v, g.shared)
		if err != nil {
			return err
		}
		for _, p := range people {
			answer.Shared = append(answer.Shared, sharer{text(*p.Employee), p.name})
		}
	}
	if g.aligned != nil {
		answer.Aligned = &sharer{text(g.aligned.ID), g.aligned.Title}
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) pageOfComments(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page := q.Int("page", 1, 1, 100000)
	if err := q.Err(); err != nil {
		return err
	}
	var all []comment
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		g, _, err := own(r, tx, v)
		if err == nil {
			all, err = comments(r.Context(), tx, v, g, "ORDER BY c.id DESC LIMIT $4 OFFSET $5", most+1, (page-1)*most)
		}
		return err
	}); err != nil {
		return err
	}
	type written struct {
		ID     string  `json:"id"`
		Author *string `json:"author"`
		At     string  `json:"at"`
		Text   string  `json:"text"`
		Edit   bool    `json:"canEdit"`
		Delete bool    `json:"canDelete"`
	}
	shown := []written{}
	for _, c := range all[:min(len(all), most)] {
		shown = append(shown, written{c.ID, c.name, c.Created, c.Text, c.Edit, c.Delete})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"comments": shown, "hasMore": len(all) > most})
	return nil
}
