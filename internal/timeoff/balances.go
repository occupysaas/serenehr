package timeoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// find reads the employee from a path, and checks what the viewer may do with their time off.
func (s *Service) find(r *http.Request, v *access.Viewer, text string, needed access.Level) (int64, error) {
	id, err := v.Find(r.Context(), s.DB, text)
	if err != nil {
		return 0, err
	}
	level := v.Field(id, fields.TimeOff)
	if level < access.View {
		return 0, httpapi.Fail(http.StatusForbidden, "You don't have permission to see this employee's time off.")
	}
	if level < needed {
		return 0, httpapi.Fail(http.StatusForbidden, "You don't have permission to change this employee's time off.")
	}
	return id, nil
}

// Balance is what someone has of a type of time off at the end of a day.
type Balance struct {
	Type  int64
	Name  string
	Units string
	// Policy is nil for whoever has entries but no policy anymore.
	Policy     *int64
	PolicyName *string
	Kind       *string
	Archived   bool // the type
	// Used is since the year began.
	Amount Amount
	Used   Amount
}

// Balances is what someone has at the end of a day, with what they will earn until then. What
// isn't limited has a balance of 0. The caller asks the access rule.
func (s *Service) Balances(ctx context.Context, employee int64, end string) ([]Balance, error) {
	var all []Balance
	err := pgx.BeginTxFunc(ctx, s.DB, snapshot, func(tx pgx.Tx) error {
		var err error
		all, err = s.balances(ctx, tx, employee, end)
		return err
	})
	return all, err
}

func (s *Service) balances(ctx context.Context, tx pgx.Tx, employee int64, end string) ([]Balance, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, t.name, t.units, p.id, p.name, p.kind, t.archived,
			CASE WHEN p.kind = 'discretionary' THEN 0 ELSE (coalesce(e.amount, 0) * 10000)::bigint END, ((coalesce(e.used, 0) + coalesce(c.used, 0)) * 10000)::bigint
		FROM time_off_types t
		LEFT JOIN time_off_assignments a ON a.type_id = t.id AND a.employee_id = $1
		LEFT JOIN time_off_policies p ON p.id = a.policy_id
		LEFT JOIN (SELECT type_id, sum(amount) FILTER (WHERE day <= $2::text::date) AS amount,
				-sum(amount) FILTER (WHERE kind = 'used' AND day BETWEEN date_trunc('year', $2::text::date)::date AND $2::text::date) AS used
			FROM time_off_entries WHERE employee_id = $1 GROUP BY type_id) e ON e.type_id = t.id
		-- What an opening balance had taken has no entry.
		LEFT JOIN (SELECT q.type_id, sum(d.amount) AS used FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id
			WHERE q.employee_id = $1 AND q.state = 'approved' AND d.covered AND d.day BETWEEN date_trunc('year', $2::text::date)::date AND $2::text::date GROUP BY q.type_id) c ON c.type_id = t.id
		WHERE a.type_id IS NOT NULL OR e.type_id IS NOT NULL
		ORDER BY a.type_id IS NULL, lower(t.name)`, employee, end)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Balance])
	if err != nil {
		return nil, err
	}
	for i := range all {
		if b := &all[i]; b.Kind != nil && *b.Kind == "accruing" {
			more, err := s.ahead(ctx, tx, employee, b.Type, end)
			if err != nil {
				return nil, err
			}
			for _, e := range more {
				b.Amount += e.Amount
			}
		}
	}
	return all, nil
}

// known checks a day for which someone wants to know a balance.
func (s *Service) known(q *httpapi.Query, name, day string) {
	if !fields.ValidDate(day) {
		q.Wrong(name, "It must be a date such as 2026-12-31.")
	} else if day > furthest(s.today()) {
		q.Wrong(name, "It must be a day before 5 years from now.")
	}
}

func (s *Service) calculator(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	// This operation doesn't know 0 for whoever asks.
	if r.PathValue("employeeId") == "0" {
		return httpapi.Fail(http.StatusNotFound, "Employee not found")
	}
	q := httpapi.ReadQuery(r)
	end, precision := q.Text("end"), q.Int("precision", 2, 0, 4)
	if end == "" {
		end = v.Today
	}
	s.known(q, "end", end)
	if err := q.Err(); err != nil {
		return err
	}
	id, err := s.find(r, v, r.PathValue("employeeId"), access.View)
	if err != nil {
		return err
	}
	all, err := s.Balances(r.Context(), id, end)
	if err != nil {
		return err
	}
	type entry struct {
		Type    string `json:"timeOffType"`
		Name    string `json:"name"`
		Units   string `json:"units"`
		Balance string `json:"balance"`
		End     string `json:"end"`
		Kind    string `json:"policyType"`
		Used    string `json:"usedYearToDate"`
	}
	out := []entry{}
	for _, b := range all {
		if b.Policy != nil {
			out = append(out, entry{strconv.FormatInt(b.Type, 10), b.Name, b.Units, b.Amount.fixed(precision), end, *b.Kind, b.Used.fixed(precision)})
		}
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

var amounts = regexp.MustCompile(`^-?\d{1,5}(\.\d{1,4})?$`)

func (s *Service) adjust(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[struct {
		Date   string      `json:"date"`
		Type   int64       `json:"timeOffTypeId"`
		Amount json.Number `json:"amount"`
		Note   string      `json:"note"`
	}](w, r)
	if err != nil {
		return err
	}
	if err := s.addAdjustment(r.Context(), v, id, adjustment(body)); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, struct{}{})
	return nil
}

// adjustment is a change of a balance by hand.
type adjustment struct {
	Date   string
	Type   int64
	Amount json.Number
	Note   string
}

func (s *Service) addAdjustment(ctx context.Context, v *access.Viewer, employee int64, a adjustment) error {
	wrong := map[string]string{}
	if !fields.ValidDate(a.Date) {
		wrong["date"] = "It must be a date such as 2026-12-31."
	}
	if !amounts.MatchString(a.Amount.String()) {
		wrong["amount"] = "It must be a number below 100000 with at most 4 decimals."
	}
	if message := cleanNote(&a.Note); message != "" {
		wrong["note"] = message
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockEmployee(ctx, tx, employee); err != nil {
			return err
		}
		// The lock keeps the units and the policy as they are until the entry is there.
		var kind string
		err := tx.QueryRow(ctx, `SELECT p.kind FROM time_off_assignments a JOIN time_off_policies p ON p.id = a.policy_id JOIN time_off_types t ON t.id = a.type_id
			WHERE a.employee_id = $1 AND a.type_id = $2 FOR SHARE OF a, t`, employee, a.Type).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Invalid(map[string]string{"timeOffTypeId": "The employee has no policy for this time off type."})
		}
		if err != nil {
			return err
		}
		if kind == "discretionary" {
			return httpapi.Invalid(map[string]string{"timeOffTypeId": "This time off isn't limited, so it has no balance to adjust."})
		}
		_, err = tx.Exec(ctx, `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, note, created_by)
			VALUES ($1, $2, $3::text::date, 'adjustment', $4::text::numeric, $5, $6)`, employee, a.Type, a.Date, a.Amount.String(), a.Note, v.User.ID)
		if err != nil {
			return err
		}
		return s.settle(ctx, tx, employee, a.Type)
	})
}

// show is what the interface shows of someone's time off.
func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.View)
	if err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	on := q.Text("on")
	if on == "" {
		on = v.Today
	}
	s.known(q, "on", on)
	if err := q.Err(); err != nil {
		return err
	}
	var all []Balance
	coming, byHours := map[int64][]Entry{}, map[int64]bool{}
	if err := pgx.BeginTxFunc(r.Context(), s.DB, snapshot, func(tx pgx.Tx) error {
		var err error
		if all, err = s.balances(r.Context(), tx, id, on); err != nil {
			return err
		}
		for _, b := range all {
			if rules, err := s.rules(r.Context(), tx, id, b.Type); err != nil {
				return err
			} else if rules != nil {
				schedule, _ := rules.version(dayOf(v.Today))
				byHours[b.Type] = schedule.Every == hourly
			}
			if coming[b.Type], err = s.ahead(r.Context(), tx, id, b.Type, dayOf(v.Today).addMonths(12).String()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// change is something that will happen to a balance.
	type change struct {
		Date   string `json:"date"`
		Amount Amount `json:"amount"`
	}
	type balance struct {
		Type       string  `json:"typeId"`
		Name       string  `json:"name"`
		Units      string  `json:"units"`
		Policy     *string `json:"policyId"`
		PolicyName *string `json:"policyName"`
		Kind       *string `json:"policyKind"`
		Balance    string  `json:"balance"`
		Used       string  `json:"used"`
		Archived   bool    `json:"archived"`
		// Next is what will be earned next, and Expiring what won't carry over if nobody uses it.
		Next     *change `json:"next"`
		Expiring *change `json:"expiring"`
		// ByHours is whether the policy counts hours of work today.
		ByHours bool `json:"byHours"`
	}
	type choice struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"typeId"`
		TypeName string `json:"typeName"`
		Kind     string `json:"kind"`
		Units    string `json:"units"`
	}
	out := struct {
		Edit     bool      `json:"canEdit"`
		Today    string    `json:"today"`
		Balances []balance `json:"balances"`
		Policies []choice  `json:"policies"`
		// Hired is for whoever gives a policy, if they may see it.
		Hired *string `json:"hired"`
	}{v.Field(id, fields.TimeOff) == access.Edit, v.Today, []balance{}, []choice{}, nil}
	for _, b := range all {
		one := balance{Type: strconv.FormatInt(b.Type, 10), Name: b.Name, Units: b.Units, PolicyName: b.PolicyName, Kind: b.Kind, Balance: b.Amount.fixed(2), Used: b.Used.fixed(2), Archived: b.Archived, ByHours: byHours[b.Type]}
		for _, e := range coming[b.Type] {
			if e.Kind == "accrued" && one.Next == nil && e.Day > v.Today {
				one.Next = &change{e.Day, e.Amount}
			}
			if e.Kind == "expired" && one.Expiring == nil && e.Day > v.Today {
				one.Expiring = &change{e.Day, -e.Amount}
			}
		}
		if b.Policy != nil {
			policy := strconv.FormatInt(*b.Policy, 10)
			one.Policy = &policy
		}
		out.Balances = append(out.Balances, one)
	}
	if out.Edit {
		if v.Field(id, hireDate) >= access.View {
			if err := s.DB.QueryRow(r.Context(), "SELECT hire_date::text FROM employees WHERE id = $1", id).Scan(&out.Hired); err != nil {
				return err
			}
		}
		rows, err := s.DB.Query(r.Context(), `SELECT p.id::text, p.name, t.id::text, t.name, p.kind, t.units FROM time_off_policies p JOIN time_off_types t ON t.id = p.type_id
			WHERE NOT p.archived AND NOT t.archived ORDER BY lower(t.name), lower(p.name)`)
		if err != nil {
			return err
		}
		if out.Policies, err = pgx.AppendRows(out.Policies, rows, pgx.RowToStructByPos[choice]); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

const pageSize = 100

var hireDate = fields.Find("hireDate")

// entries explains a balance: each entry with the balance after it, newest first.
func (s *Service) entries(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	id, err := s.find(r, v, r.PathValue("id"), access.View)
	if err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("type"))
	type entry struct {
		ID      string  `json:"id"`
		Date    string  `json:"date"`
		Kind    string  `json:"kind"`
		Amount  string  `json:"amount"`
		Balance string  `json:"balance"`
		Note    string  `json:"note"`
		By      *string `json:"by"`
		// From and To are the days that it was earned for, and Hours the work.
		From  *string   `json:"from"`
		To    *string   `json:"to"`
		Hours *string   `json:"hours"`
		At    time.Time `json:"at"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT e.id::text, e.day::text,
			-- Only the first is the balance itself. The others match it again.
			CASE WHEN e.kind = 'opening' AND EXISTS (SELECT FROM time_off_entries o WHERE o.employee_id = $1 AND o.type_id = $2 AND o.kind = 'opening' AND (o.day, o.id) < (e.day, e.id)) THEN 'matched' ELSE e.kind END, trim_scale(e.amount)::text, trim_scale(sum(e.amount) OVER (ORDER BY e.day, e.id))::text, e.note, coalesce(u.name, CASE WHEN e.kind NOT IN ('accrued', 'expired', 'reset') OR e.hours IS NOT NULL THEN $5 END), e.from_day::text, e.to_day::text, trim_scale(e.hours)::text, e.created_at
		FROM time_off_entries e LEFT JOIN users u ON u.id = e.created_by WHERE e.employee_id = $1 AND e.type_id = $2
		ORDER BY e.day DESC, e.id DESC LIMIT $3 OFFSET $4`, id, kind, pageSize+1, (page-1)*pageSize, fields.Redacted)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]entry{}, rows, pgx.RowToStructByPos[entry])
	if err != nil {
		return err
	}
	// The notes can say why someone is away.
	if len(all) > 0 {
		var opened access.Opened
		opened.Add(v, id, fields.TimeOff)
		if err := opened.Save(r.Context(), s.DB, v); err != nil {
			return err
		}
	}
	more := len(all) > pageSize
	httpapi.JSON(w, http.StatusOK, map[string]any{"entries": all[:min(len(all), pageSize)], "hasMore": more})
	return nil
}
