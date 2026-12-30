package timeoff

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/away"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// listRequests is BambooHR's list. Who asks for what they may not see gets an empty list.
func (s *Service) listRequests(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ctx := r.Context()
	q := httpapi.ReadQuery(r)
	ids, types := q.IDs("id", 1), q.IDs("type", 100)
	action := q.OneOf("action", "view", "approve", "myRequests")
	employee, start, end, since := q.Text("employeeId"), q.Text("start"), q.Text("end"), q.Text("updatedSince")
	states := q.Several("status", approved, denied, superceded, requested, canceled)
	without := q.Bool("excludeNote")
	if start != "" || end != "" || since == "" {
		for name, day := range map[string]string{"start": start, "end": end} {
			if !fields.ValidDate(day) {
				q.Wrong(name, "It must be a date such as 2026-12-31. Send start and end, or updatedSince.")
			}
		}
		if end < start {
			q.Wrong("end", "It must be on or after the start.")
		}
	}
	var changed *time.Time
	if since != "" {
		at, ok := httpapi.ParseTime(since)
		if !ok {
			q.Wrong("updatedSince", "It must be a time such as 2026-12-31T12:00:00Z.")
		}
		changed = &at
	}
	if err := q.Err(); err != nil {
		return err
	}
	var whose *int64
	if employee != "" {
		// 0 isn't whoever asks here, and like all others that don't exist it has no requests.
		id, _ := httpapi.ParseID(employee)
		whose = &id
	}
	if action == "myRequests" {
		if whose != nil && *whose != v.Employee {
			httpapi.JSON(w, http.StatusOK, []any{})
			return nil
		}
		whose = &v.Employee
	}
	all, err := loadRequests(ctx, s.DB, `WHERE (nullif($1, '') IS NOT NULL AND q.starts <= nullif($2, '')::date AND q.ends >= nullif($1, '')::date OR q.changed_at >= $3)
		AND ($4::bigint IS NULL OR q.employee_id = $4) AND ($5::bigint[] IS NULL OR q.id = ANY($5)) AND ($6::bigint[] IS NULL OR q.type_id = ANY($6))
		AND ($7::text[] IS NULL OR q.state = ANY($7)) ORDER BY q.id`, start, end, changed, whose, ids, types, states)
	if err != nil {
		return err
	}
	deciders, err := s.deciders(ctx, v, all)
	if err != nil {
		return err
	}
	decided, err := s.decidedBy(ctx, v)
	if err != nil {
		return err
	}
	out := []map[string]any{}
	var opened access.Opened
	for _, one := range all {
		waits := waitsFor(v, deciders[one.ID])
		sees := one.Employee == v.Employee || v.Field(one.Employee, fields.TimeOff) >= access.View || waits || one.Approval != nil && decided[*one.Approval]
		if !sees || action == "approve" && !waits {
			continue
		}
		entry := s.compatible(v, one, deciders[one.ID])
		if without {
			delete(entry, "notes")
		} else {
			opened.Add(v, one.Employee, fields.TimeOff)
		}
		out = append(out, entry)
	}
	if err := opened.Save(ctx, s.DB, v); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func waitsFor(v *access.Viewer, deciders []decider) bool {
	return slices.ContainsFunc(deciders, func(d decider) bool { return d.User == v.User.ID })
}

// decidedBy has the approvals that someone gave an answer to.
func (s *Service) decidedBy(ctx context.Context, v *access.Viewer) (map[int64]bool, error) {
	rows, err := s.DB.Query(ctx, "SELECT DISTINCT approval_id FROM approval_decisions WHERE user_id = $1", v.User.ID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	all := map[int64]bool{}
	for _, id := range ids {
		all[id] = true
	}
	return all, err
}

type costDay struct {
	Date   string `json:"date"`
	Amount string `json:"amount"`
}

// shownRequest is a request for the interface.
type shownRequest struct {
	ID         string    `json:"id"`
	Employee   string    `json:"employeeId"`
	Name       string    `json:"name"`
	Type       string    `json:"typeId"`
	TypeName   string    `json:"typeName"`
	Units      string    `json:"units"`
	Start      string    `json:"start"`
	End        string    `json:"end"`
	Total      string    `json:"total"`
	Days       []costDay `json:"days"`
	State      string    `json:"state"`
	Note       string    `json:"note"`
	Answer     string    `json:"answer"`
	WaitingFor []string  `json:"waitingFor"`
	CanCancel  bool      `json:"canCancel"`
	CanChange  bool      `json:"canChange"`
	CanDecide  bool      `json:"canDecide"`
	// Before and After are balances at the end of the last day, for a limited request that waits.
	Before  *string   `json:"before"`
	After   *string   `json:"after"`
	Created time.Time `json:"createdAt"`
	// Away is who else is away then. It is only there for whoever has to decide.
	Away *alsoAway `json:"away"`
}

// alsoAway names the first people, and counts the others.
type alsoAway struct {
	Names []string `json:"names"`
	More  int      `json:"more"`
}

const mostNames = 10

// addAway tells an approver who else is away on the days of each request, of the people whom
// they may see. If they can't know it for all days, it says nothing instead of nobody.
func (s *Service) addAway(ctx context.Context, v *access.Viewer, shown []shownRequest) error {
	first, last := "", ""
	for _, one := range shown {
		for _, day := range one.Days {
			if first == "" || day.Date < first {
				first = day.Date
			}
			last = max(last, day.Date)
		}
	}
	// Whoever left or hasn't started may still have something to decide, but sees nobody.
	if first == "" || v.NotHere() {
		return nil
	}
	people, err := (&away.Service{DB: s.DB}).Away(ctx, v, away.Filter{}, first, last)
	if err != nil {
		return err
	}
	low, high := away.Window(v.Today)
	for i := range shown {
		one := &shown[i]
		also, known := alsoAway{Names: []string{}}, true
		for _, day := range one.Days {
			known = known && low <= day.Date && day.Date <= high
		}
		for _, p := range people {
			if strconv.FormatInt(p.ID, 10) == one.Employee || !slices.ContainsFunc(one.Days, func(day costDay) bool { return p.On(day.Date) }) {
				continue
			}
			if len(also.Names) < mostNames {
				also.Names = append(also.Names, p.Name)
			} else {
				also.More++
			}
		}
		if known || len(also.Names) > 0 {
			one.Away = &also
		}
	}
	return nil
}

// forInterface shows requests, and writes to the log that their notes were opened.
func (s *Service) forInterface(ctx context.Context, v *access.Viewer, all []*Request) ([]shownRequest, error) {
	out := []shownRequest{}
	deciders, err := s.deciders(ctx, v, all)
	if err != nil {
		return nil, err
	}
	var opened access.Opened
	err = pgx.BeginTxFunc(ctx, s.DB, snapshot, func(tx pgx.Tx) error {
		for _, q := range all {
			opened.Add(v, q.Employee, fields.TimeOff)
			change := canChange(v, q)
			one := shownRequest{ID: strconv.FormatInt(q.ID, 10), Employee: strconv.FormatInt(q.Employee, 10), Name: q.Name, Type: strconv.FormatInt(q.Type, 10), TypeName: q.TypeName,
				Units: q.Units, Start: q.Start, End: q.End, Total: q.Total().String(), Days: []costDay{}, State: q.State, Note: q.Note, Answer: q.Answer, WaitingFor: []string{},
				CanCancel: change, CanChange: change, CanDecide: waitsFor(v, deciders[q.ID]), Created: q.Created}
			for _, day := range q.Days {
				one.Days = append(one.Days, costDay{day.Day, day.Amount.String()})
			}
			for _, d := range deciders[q.ID] {
				one.WaitingFor = append(one.WaitingFor, d.Name)
			}
			if q.State == requested {
				p := approving(q)
				p.Looking = true
				o, err := s.look(ctx, tx, p)
				if err != nil {
					return err
				}
				if o.Limited {
					before, after := o.Before.String(), o.After.String()
					one.Before, one.After = &before, &after
				}
			}
			out = append(out, one)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, opened.Save(ctx, s.DB, v)
}

// ownRequests lists an employee's requests, newest first.
func (s *Service) ownRequests(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	id, err := s.find(r, v, r.PathValue("id"), access.View)
	if err != nil {
		return err
	}
	all, err := loadRequests(r.Context(), s.DB, "WHERE q.employee_id = $1 ORDER BY q.id DESC LIMIT $2 OFFSET $3", id, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return err
	}
	out, err := s.forInterface(r.Context(), v, all[:min(len(all), pageSize)])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"requests": out, "hasMore": len(all) > pageSize})
	return nil
}

// waitingIDs are the approvals that wait for someone, oldest first.
func (s *Service) waitingIDs(ctx context.Context, v *access.Viewer) ([]int64, error) {
	people, err := approvals.LoadPeople(ctx, s.DB, v.Today)
	if err != nil {
		return nil, err
	}
	all, err := approvals.Waiting(ctx, s.DB, people, "timeOff", v.User.ID)
	ids := make([]int64, 0, len(all))
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	return ids, err
}

// waiting lists what someone has to decide on.
func (s *Service) waiting(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	ids, err := s.waitingIDs(r.Context(), v)
	if err != nil {
		return err
	}
	from := min((page-1)*pageSize, len(ids))
	to := min(from+pageSize, len(ids))
	all, err := loadRequests(r.Context(), s.DB, "WHERE q.approval_id = ANY($1) ORDER BY q.approval_id", ids[from:to])
	if err != nil {
		return err
	}
	out, err := s.forInterface(r.Context(), v, all)
	if err != nil {
		return err
	}
	if err := s.addAway(r.Context(), v, out); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"requests": out, "count": len(ids), "hasMore": to < len(ids)})
	return nil
}

// countWaiting is for the menu. It opens nothing, so nothing goes into the log.
func (s *Service) countWaiting(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	ids, err := s.waitingIDs(r.Context(), v)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"count": len(ids)})
	return nil
}
