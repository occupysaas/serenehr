// Package goals has what people want to reach, how far it is, and who talks about it.
package goals

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Service answers the operations on goals.
type Service struct {
	DB      *pgxpool.Pool
	Company *company.Company
}

// mayGo asks whether something of a goal can be deleted now. The goal counts from its own day
// and from that of its last comment.
func (s *Service) mayGo(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, made string, id int64) error {
	return guard.At(s.Company, v.Today).Allow(ctx, tx, g.employee, guard.Made{SQL: made, Args: []any{id}}, guard.Reviews)
}

const (
	goalMade    = "greatest((SELECT {created_at} FROM goals WHERE id = $1), (SELECT max({created_at}) FROM goal_comments WHERE goal_id = $1))"
	commentMade = "(SELECT {created_at} FROM goal_comments WHERE id = $1)"
)

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals", as(s.list))
	mux.HandleFunc("POST /api/v1/performance/employees/{employeeId}/goals", as(s.create))
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals/canCreateGoals", as(s.canCreate))
	mux.HandleFunc("GET /api/v1_2/performance/employees/{employeeId}/goals/filters", as(s.filters))
	mux.HandleFunc("PUT /api/v1_1/performance/employees/{employeeId}/goals/{goalId}", as(s.update))
	mux.HandleFunc("DELETE /api/v1/performance/employees/{employeeId}/goals/{goalId}", as(s.remove))
	mux.HandleFunc("PUT /api/v1/performance/employees/{employeeId}/goals/{goalId}/progress", as(s.setProgress))
	mux.HandleFunc("PUT /api/v1/performance/employees/{employeeId}/goals/{goalId}/milestones/{milestoneId}/progress", as(s.tick))
	mux.HandleFunc("POST /api/v1/performance/employees/{employeeId}/goals/{goalId}/close", as(s.end))
	mux.HandleFunc("POST /api/v1/performance/employees/{employeeId}/goals/{goalId}/reopen", as(s.reopen))
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals/shareOptions", as(s.shareOptions))
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals/alignmentOptions", as(s.alignmentOptions))
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals/{goalId}/aggregate", as(s.one))
	mux.HandleFunc("GET /api/v1_2/performance/employees/{employeeId}/goals/aggregate", as(s.dashboard))
	mux.HandleFunc("PUT /api/v1/performance/employees/{employeeId}/goals/{goalId}/sharedWith", as(s.share))
	mux.HandleFunc("GET /api/v1/performance/employees/{employeeId}/goals/{goalId}/comments", as(s.listComments))
	mux.HandleFunc("POST /api/v1/performance/employees/{employeeId}/goals/{goalId}/comments", as(s.comment))
	mux.HandleFunc("PUT /api/v1/performance/employees/{employeeId}/goals/{goalId}/comments/{commentId}", as(s.changeComment))
	mux.HandleFunc("DELETE /api/v1/performance/employees/{employeeId}/goals/{goalId}/comments/{commentId}", as(s.removeComment))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/goals", as(s.pageOf))
	mux.HandleFunc("GET "+auth.Path+"/goals/shared", as(s.shared))
	mux.HandleFunc("GET "+auth.Path+"/goals/{id}", as(s.details))
	mux.HandleFunc("GET "+auth.Path+"/goals/{id}/comments", as(s.pageOfComments))
}

// most is how many goals or comments BambooHR's lists have, and a page of ours.
const most = 50

type goal struct {
	id, employee int64
	title        string
	description  string
	due          string
	percent      int
	completedOn  *string
	closed       bool
	// steps says whether progress comes from milestones.
	steps      bool
	createdBy  *string
	changedAt  time.Time
	milestones []milestone
	// shared are the people besides the owner.
	shared []int64
	// aligned is nil without one, and also if the viewer may not see it: hiddenAligned tells.
	aligned       *aligned
	hiddenAligned bool
}

type aligned struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type milestone struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	DoneAt    *time.Time `json:"done"`
	ChangedAt time.Time  `json:"changed"`
	ChangedBy *int64     `json:"by"`
}

// state is one of the three that a goal can be in.
func (g *goal) state() string {
	switch {
	case g.closed:
		return "closed"
	case g.percent == 100:
		return "completed"
	}
	return "in_progress"
}

// inState is the same in SQL, with the state as a parameter; an empty one is every state.
const (
	stateSQL = "CASE WHEN g.closed_at IS NOT NULL THEN 'closed' WHEN g.percent = 100 THEN 'completed' ELSE 'in_progress' END"
	sharesOf = "ARRAY(SELECT s.shared_with FROM goal_shares s WHERE s.goal_id = "
)

// load reads goals with what belongs to them. It leaves out what the viewer may not see.
func load(ctx context.Context, db querier, v *access.Viewer, where string, args ...any) ([]*goal, error) {
	rows, err := db.Query(ctx, `SELECT g.id, g.employee_id, g.title, g.description, g.due::text, g.percent, g.completed_on::text, g.closed_at IS NOT NULL,
			g.with_milestones, replace(g.created_by::text, '-', ''), g.changed_at,
			(SELECT coalesce(jsonb_agg(jsonb_build_object('id', m.id, 'title', m.title, 'done', m.done_at, 'changed', m.changed_at, 'by', u.number) ORDER BY m.id), '[]')
				FROM goal_milestones m LEFT JOIN users u ON u.id = m.changed_by WHERE m.goal_id = g.id),
			`+sharesOf+`g.id ORDER BY s.shared_with), a.id, a.title, a.employee_id, `+sharesOf+`a.id)
		FROM goals g LEFT JOIN goals a ON a.id = g.aligns_with `+where, args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.AppendRows([]*goal{}, rows, func(row pgx.CollectableRow) (*goal, error) {
		g := &goal{}
		var id, owner *int64
		var title *string
		var shared []int64
		if err := row.Scan(&g.id, &g.employee, &g.title, &g.description, &g.due, &g.percent, &g.completedOn, &g.closed, &g.steps, &g.createdBy, &g.changedAt,
			&g.milestones, &g.shared, &id, &title, &owner, &shared); err != nil {
			return nil, err
		}
		if id != nil {
			if may(v, &goal{employee: *owner, shared: shared}).See {
				g.aligned = &aligned{*id, *title}
			} else {
				g.hiddenAligned = true
			}
		}
		return g, nil
	})
	return slices.DeleteFunc(all, func(g *goal) bool { return !may(v, g).See }), err
}

// answer is a goal in BambooHR's form.
type answer struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Percent     int               `json:"percentComplete"`
	Aligned     *string           `json:"alignsWithOptionId"`
	Shared      []int64           `json:"sharedWithEmployeeIds"`
	Due         string            `json:"dueDate"`
	Completed   *string           `json:"completionDate"`
	Changed     string            `json:"lastChangedDateTime"`
	State       string            `json:"status"`
	Milestones  []answerMilestone `json:"milestones,omitempty"`
	Actions     struct {
		Progress   bool `json:"canEditGoalProgressBar"`
		Milestones bool `json:"canEditGoalMilestoneProgressBar"`
	} `json:"actions"`
}

type answerMilestone struct {
	ID    int64  `json:"id"`
	Goal  int64  `json:"employeeGoalId"`
	Title string `json:"title"`
	// Milestones with numbers are outdated, and don't exist here.
	Current   *float64 `json:"currentValue"`
	Start     *float64 `json:"startValue"`
	End       *float64 `json:"endValue"`
	Completed *string  `json:"completedDateTime"`
	Changed   string   `json:"lastUpdateDateTime"`
	ChangedBy *int64   `json:"lastUpdateUserId"`
}

func text(id int64) string { return strconv.FormatInt(id, 10) }

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func contains(ids []int64, id int64) bool { return slices.Contains(ids, id) }

func asAnswer(v *access.Viewer, g *goal) answer {
	a := answer{ID: text(g.id), Title: g.title, Description: g.description, Percent: g.percent, Shared: append([]int64{g.employee}, g.shared...),
		Due: g.due, Changed: utc(g.changedAt), State: g.state()}
	if g.aligned != nil {
		id := text(g.aligned.ID)
		a.Aligned = &id
	}
	if g.completedOn != nil {
		at := *g.completedOn + "T00:00:00Z"
		a.Completed = &at
	}
	for _, m := range g.milestones {
		one := answerMilestone{ID: m.ID, Goal: g.id, Title: m.Title, Changed: utc(m.ChangedAt), ChangedBy: m.ChangedBy}
		if m.DoneAt != nil {
			at := utc(*m.DoneAt)
			one.Completed = &at
		}
		a.Milestones = append(a.Milestones, one)
	}
	progress := may(v, g).Progress
	a.Actions.Progress, a.Actions.Milestones = progress && !g.steps, progress && g.steps
	return a
}

func asAnswers(v *access.Viewer, goals []*goal) []answer {
	all := []answer{}
	for _, g := range goals {
		all = append(all, asAnswer(v, g))
	}
	return all
}

// states are the filters that BambooHR's operations know.
var states = map[string][]string{
	"":                  {"in_progress", "completed"},
	"status-inProgress": {"in_progress"}, "status-completed": {"completed"}, "status-closed": {"closed"},
	"status-all": {"in_progress", "completed", "closed"},
}

// chosen reads the filter and returns the goals of an employee that fit.
func (s *Service) chosen(r *http.Request, v *access.Viewer, employee int64) (string, []*goal, error) {
	q := httpapi.ReadQuery(r)
	filter := q.OneOf("filter", "status-inProgress", "status-completed", "status-closed", "status-all")
	if err := q.Err(); err != nil {
		return "", nil, err
	}
	all, err := load(r.Context(), s.DB, v, "WHERE g.employee_id = $1 AND "+stateSQL+" = ANY ($2) ORDER BY g.due, g.id LIMIT $3", employee, states[filter], most)
	return filter, all, err
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	_, all, err := s.chosen(r, v, employee)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"goals": asAnswers(v, all)})
	return nil
}

func (s *Service) canCreate(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]bool{"canCreateGoals": maySet(v, employee)})
	return nil
}

type filter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Actions struct {
		Close    bool `json:"canCloseGoal"`
		Edit     bool `json:"canEditGoal"`
		Progress bool `json:"canEditGoalProgressBar"`
		Reopen   bool `json:"canReopenGoal"`
		Share    bool `json:"canShareGoal"`
	} `json:"actions"`
}

// count returns how many goals are in each state, of those for which where is true.
func (s *Service) count(ctx context.Context, where string, arg int64) (map[string]int, error) {
	rows, err := s.DB.Query(ctx, "SELECT "+stateSQL+", count(*) FROM goals g WHERE "+where+" GROUP BY 1", arg)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"in_progress": 0, "completed": 0, "closed": 0}
	var state string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&state, &n}, func() error { counts[state] = n; return nil })
	return counts, err
}

func (s *Service) filtersOf(ctx context.Context, v *access.Viewer, employee int64) ([]filter, error) {
	counts, err := s.count(ctx, ofOne, employee)
	if err != nil {
		return nil, err
	}
	all := []filter{}
	for _, one := range [][3]string{{"status-inProgress", "In progress", "in_progress"}, {"status-completed", "Completed", "completed"}, {"status-closed", "Closed", "closed"}} {
		f := filter{ID: one[0], Name: one[1], Count: counts[one[2]]}
		may := may(v, &goal{employee: employee, closed: one[2] == "closed"})
		f.Actions.Close, f.Actions.Edit, f.Actions.Progress, f.Actions.Reopen, f.Actions.Share = may.Edit, may.Edit, may.Progress, may.Reopen, may.Share
		all = append(all, f)
	}
	return all, nil
}

func (s *Service) filters(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	all, err := s.filtersOf(r.Context(), v, employee)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"filters": all})
	return nil
}

// one answers with everything about a goal.
func (s *Service) one(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	var g *goal
	var may Rights
	var written []comment
	var persons []person
	all := []aligned{}
	if err := s.atOnce(ctx, func(tx pgx.Tx) (err error) {
		if g, may, err = find(r, tx, v, false); err != nil {
			return err
		}
		if written, err = newest(ctx, tx, v, g); err != nil {
			return err
		}
		if persons, err = around(ctx, tx, v, []*goal{g}); err != nil {
			return err
		}
		if may.Align {
			all, err = options(ctx, tx, v, g.employee, g)
		} else if g.aligned != nil {
			all = append(all, *g.aligned)
		}
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"goal": asAnswer(v, g), "canAlign": may.Align, "canCreateGoals": maySet(v, g.employee),
		"alignsWithOptions": all, "comments": written, "persons": persons})
	return nil
}

// dashboard answers with the goals of an employee and what goes with them.
func (s *Service) dashboard(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	employee, err := s.ofEmployee(r, v)
	if err != nil {
		return err
	}
	selected, all, err := s.chosen(r, v, employee)
	if err != nil {
		return err
	}
	filters, err := s.filtersOf(ctx, v, employee)
	if err != nil {
		return err
	}
	persons, err := around(ctx, s.DB, v, all)
	if err != nil {
		return err
	}
	counts, err := countComments(ctx, s.DB, all)
	if err != nil {
		return err
	}
	type written struct {
		Goal  string `json:"goalId"`
		Count int    `json:"commentCount"`
	}
	comments := []written{}
	for _, g := range all {
		comments = append(comments, written{text(g.id), counts[g.id]})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"canAlign": may(v, &goal{employee: employee}).Align, "canCreateGoals": maySet(v, employee),
		"filters": map[string]any{"filters": filters}, "selectedFilter": selected, "goals": asAnswers(v, all), "persons": persons, "comments": comments})
	return nil
}

func countComments(ctx context.Context, db querier, goals []*goal) (map[int64]int, error) {
	ids := []int64{}
	for _, g := range goals {
		ids = append(ids, g.id)
	}
	rows, err := db.Query(ctx, "SELECT goal_id, count(*) FROM goal_comments WHERE goal_id = ANY ($1) GROUP BY goal_id", ids)
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	var id int64
	var n int
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { counts[id] = n; return nil })
	return counts, err
}
