// Package reviews has the rounds in which a company reviews its people: whom they are for, what is
// asked, and who writes about whom.
package reviews

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on rounds.
type Service struct {
	DB *pgxpool.Pool
	// Company is only needed for messages.
	Company *company.Company
}

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/reviews", as(s.own))
	mux.HandleFunc("GET "+auth.Path+"/reviews/{round}/{employee}", as(s.both))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/reviews", as(s.ofPerson))
	mux.HandleFunc("GET "+auth.Path+"/reviews/{round}/{employee}/{kind}", as(s.paper))
	mux.HandleFunc("PATCH "+auth.Path+"/reviews/{round}/{employee}/{kind}", as(s.save))
	mux.HandleFunc("POST "+auth.Path+"/reviews/{round}/{employee}/{kind}/final", as(s.finalize))
	mux.HandleFunc("POST "+auth.Path+"/reviews/{round}/{employee}/{kind}/take-back", as(s.takeBack))
	mux.HandleFunc("GET "+auth.Path+"/review-rounds", as(s.list))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds", as(managers(s.create)))
	mux.HandleFunc("GET "+auth.Path+"/review-rounds/options", as(managers(s.options)))
	mux.HandleFunc("GET "+auth.Path+"/review-rounds/people", as(managers(s.findPeople)))
	mux.HandleFunc("GET "+auth.Path+"/review-rounds/{id}", as(managers(s.details)))
	mux.HandleFunc("PATCH "+auth.Path+"/review-rounds/{id}", as(managers(s.change)))
	mux.HandleFunc("DELETE "+auth.Path+"/review-rounds/{id}", as(managers(s.remove)))
	mux.HandleFunc("GET "+auth.Path+"/review-rounds/{id}/people", as(managers(s.people)))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds/{id}/people/{employee}", as(managers(s.decide)))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds/{id}/start", as(managers(s.stepping(start))))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds/{id}/withdraw", as(managers(s.stepping(withdraw))))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds/{id}/end", as(managers(s.stepping(end))))
	mux.HandleFunc("POST "+auth.Path+"/review-rounds/{id}/open", as(managers(s.stepping(reopen))))
}

const (
	draft   = "draft"
	running = "running"
	ended   = "ended"

	pageSize = 50
)

// needed are the fields of everyone that someone who runs rounds has to see, because the list of
// people and who writes tell them.
var needed = []string{"jobTitle", "department", "division", "location", "supervisor", "hireDate", "employmentHistoryStatus"}

// missing are the needed fields that the viewer can't see of everyone.
func missing(v *access.Viewer) []string {
	all := []string{}
	for _, name := range needed {
		if v.Field(0, v.Catalog.Find(name)) < access.View {
			all = append(all, name)
		}
	}
	return all
}

// manages says whether the viewer runs rounds. It opens nothing that anyone wrote.
func manages(v *access.Viewer) bool {
	return v.May(access.ManageReviews) && !v.Away() && len(missing(v)) == 0
}

var errForbidden = httpapi.Fail(http.StatusForbidden, "You don't have permission to manage reviews.")

func managers(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !manages(v) {
			return errForbidden
		}
		return h(w, r, v)
	}
}

// conflict is a 409 with a reason that the page understands.
func conflict(reason, message string) error {
	return &httpapi.Error{Status: http.StatusConflict, Message: message, Fields: map[string]string{"reason": reason}}
}

var (
	errChanged = conflict("changed", "Someone else changed this meanwhile.")
	errStarted = conflict("started", "The round has started, so this can't change anymore.")
	errEnded   = conflict("ended", "The round has ended. Open it again first.")
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// places are the ids of departments, divisions and locations that a round is for.
type places struct {
	Departments []int64 `json:"departments"`
	Divisions   []int64 `json:"divisions"`
	Locations   []int64 `json:"locations"`
}

type round struct {
	id                                int64
	name                              string
	starts, ends, selfDue, managerDue string
	startedAt, endedAt                *time.Time
	places                            places
	hiredBy                           *string
	version, formVersion              int
	form
	questionIDs []string
}

func (r *round) state() string {
	switch {
	case r.endedAt != nil:
		return ended
	case r.startedAt != nil:
		return running
	}
	return draft
}

func text(id int64) string { return strconv.FormatInt(id, 10) }

func texts(ids []int64) []string {
	all := make([]string, len(ids))
	for i, id := range ids {
		all[i] = text(id)
	}
	return all
}

// load reads rounds with their questions. where can have an order and a lock.
func load(ctx context.Context, db querier, where string, args ...any) ([]*round, error) {
	rows, err := db.Query(ctx, `SELECT r.id, r.name, r.starts::text, r.ends::text, r.self_due::text, r.manager_due::text, r.started_at, r.ended_at,
		r.places, r.hired_by::text, r.version, r.form_version, r.overall, r.scale FROM review_rounds r `+where, args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.AppendRows([]*round{}, rows, func(row pgx.CollectableRow) (*round, error) {
		r := &round{}
		return r, row.Scan(&r.id, &r.name, &r.starts, &r.ends, &r.selfDue, &r.managerDue, &r.startedAt, &r.endedAt, &r.places, &r.hiredBy, &r.version, &r.formVersion, &r.Overall, &r.Levels)
	})
	if err != nil {
		return nil, err
	}
	ids, by := []int64{}, map[int64]*round{}
	for _, r := range all {
		r.Questions = []question{}
		ids, by[r.id] = append(ids, r.id), r
	}
	rows, err = db.Query(ctx, "SELECT round_id, id::text, text, explanation, required, asks, kind FROM review_questions WHERE round_id = ANY ($1) ORDER BY round_id, position", ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var q question
	var question string
	_, err = pgx.ForEachRow(rows, []any{&id, &question, &q.Text, &q.Explanation, &q.Required, &q.Asks, &q.Kind}, func() error {
		by[id].Questions, by[id].questionIDs = append(by[id].Questions, q), append(by[id].questionIDs, question)
		return nil
	})
	return all, err
}

// find reads the round in the path. lock keeps others from changing it, or from beginning to
// write in it, until the end of the transaction.
func find(r *http.Request, db querier, lock bool) (*round, error) {
	none := httpapi.Fail(http.StatusNotFound, "There is no round with this id.")
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return nil, none
	}
	where := "WHERE r.id = $1"
	if lock {
		where += " FOR UPDATE"
	}
	all, err := load(r.Context(), db, where, id)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, none
	}
	return all[0], nil
}
