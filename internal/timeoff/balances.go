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

type assignment struct {
	Policy int64
	Type   int64
}

func (s *Service) assignments(ctx context.Context, employee int64) ([]assignment, error) {
	rows, err := s.DB.Query(ctx, "SELECT policy_id, type_id FROM time_off_assignments WHERE employee_id = $1 ORDER BY type_id", employee)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[assignment])
}

// answer writes assignments. BambooHR's API has the policy's id as text in one operation and
// as a number in the other. Only accruing policies have a date, and there are none yet.
func answer(w http.ResponseWriter, all []assignment, id func(int64) any) {
	out := []map[string]any{}
	for _, a := range all {
		out = append(out, map[string]any{"timeOffPolicyId": id(a.Policy), "timeOffTypeId": a.Type, "accrualStartDate": nil})
	}
	httpapi.JSON(w, http.StatusOK, out)
}

func (s *Service) assigned(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.View)
	if err != nil {
		return err
	}
	all, err := s.assignments(r.Context(), id)
	if err != nil {
		return err
	}
	answer(w, all, func(id int64) any { return strconv.FormatInt(id, 10) })
	return nil
}

func (s *Service) assign(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("employeeId"), access.Edit)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[[]struct {
		Policy *int64  `json:"timeOffPolicyId"`
		Start  *string `json:"accrualStartDate"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body) == 0 || len(body) > 100 {
		return httpapi.Fail(http.StatusBadRequest, "It must be a list of 1 to 100 policies.")
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		seen := map[int64]bool{}
		for _, one := range body {
			if one.Policy == nil {
				return httpapi.Invalid(map[string]string{"timeOffPolicyId": "It is missing."})
			}
			if one.Start != nil && !fields.ValidDate(*one.Start) {
				return httpapi.Invalid(map[string]string{"accrualStartDate": "It must be a date such as 2026-12-31."})
			}
			var kind int64
			err := tx.QueryRow(r.Context(), `SELECT p.type_id FROM time_off_policies p JOIN time_off_types t ON t.id = p.type_id
				WHERE p.id = $1 AND NOT p.archived AND NOT t.archived`, *one.Policy).Scan(&kind)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpapi.Invalid(map[string]string{"timeOffPolicyId": "There is no policy with the id " + strconv.FormatInt(*one.Policy, 10) + "."})
			}
			if err != nil {
				return err
			}
			if seen[kind] {
				return httpapi.Invalid(map[string]string{"timeOffPolicyId": "Two of the policies are for the same time off type."})
			}
			seen[kind] = true
			if _, err := tx.Exec(r.Context(), `INSERT INTO time_off_assignments (employee_id, type_id, policy_id) VALUES ($1, $2, $3)
				ON CONFLICT (employee_id, type_id) DO UPDATE SET policy_id = excluded.policy_id`, id, kind, *one.Policy); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	all, err := s.assignments(r.Context(), id)
	if err != nil {
		return err
	}
	answer(w, all, func(id int64) any { return id })
	return nil
}

// unassign ends a policy. The entries stay, and count again with the next policy.
func (s *Service) unassign(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.Edit)
	if err != nil {
		return err
	}
	kind, _ := httpapi.ParseID(r.PathValue("type"))
	if _, err := s.DB.Exec(r.Context(), "DELETE FROM time_off_assignments WHERE employee_id = $1 AND type_id = $2", id, kind); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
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
	// Amount and Used are decimals. Used is since the year began.
	Amount string
	Used   string
}

// Balances adds up the entries until the end of a day. What isn't limited has a balance of 0.
// The caller asks the access rule.
func (s *Service) Balances(ctx context.Context, employee int64, end string, precision int) ([]Balance, error) {
	rows, err := s.DB.Query(ctx, `SELECT t.id, t.name, t.units, p.id, p.name, p.kind, t.archived,
			round(CASE WHEN p.kind = 'discretionary' THEN 0 ELSE coalesce(e.amount, 0) END, $3)::text, round(coalesce(e.used, 0), $3)::text
		FROM time_off_types t
		LEFT JOIN time_off_assignments a ON a.type_id = t.id AND a.employee_id = $1
		LEFT JOIN time_off_policies p ON p.id = a.policy_id
		LEFT JOIN (SELECT type_id, sum(amount) FILTER (WHERE day <= $2::text::date) AS amount,
				-sum(amount) FILTER (WHERE kind = 'used' AND day BETWEEN date_trunc('year', $2::text::date)::date AND $2::text::date) AS used
			FROM time_off_entries WHERE employee_id = $1 GROUP BY type_id) e ON e.type_id = t.id
		WHERE a.type_id IS NOT NULL OR e.type_id IS NOT NULL
		ORDER BY a.type_id IS NULL, lower(t.name)`, employee, end, precision)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Balance])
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
	if !fields.ValidDate(end) {
		q.Wrong("end", "It must be a date such as 2026-12-31.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	id, err := s.find(r, v, r.PathValue("employeeId"), access.View)
	if err != nil {
		return err
	}
	all, err := s.Balances(r.Context(), id, end, precision)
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
			out = append(out, entry{strconv.FormatInt(b.Type, 10), b.Name, b.Units, b.Amount, end, *b.Kind, b.Used})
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
		return err
	})
}

// show is what the interface shows of someone's time off.
func (s *Service) show(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.find(r, v, r.PathValue("id"), access.View)
	if err != nil {
		return err
	}
	all, err := s.Balances(r.Context(), id, v.Today, 2)
	if err != nil {
		return err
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
	}
	type choice struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"typeId"`
		TypeName string `json:"typeName"`
	}
	out := struct {
		Edit     bool      `json:"canEdit"`
		Today    string    `json:"today"`
		Balances []balance `json:"balances"`
		Policies []choice  `json:"policies"`
	}{v.Field(id, fields.TimeOff) == access.Edit, v.Today, []balance{}, []choice{}}
	for _, b := range all {
		one := balance{Type: strconv.FormatInt(b.Type, 10), Name: b.Name, Units: b.Units, PolicyName: b.PolicyName, Kind: b.Kind, Balance: b.Amount, Used: b.Used, Archived: b.Archived}
		if b.Policy != nil {
			policy := strconv.FormatInt(*b.Policy, 10)
			one.Policy = &policy
		}
		out.Balances = append(out.Balances, one)
	}
	if out.Edit {
		rows, err := s.DB.Query(r.Context(), `SELECT p.id::text, p.name, t.id::text, t.name FROM time_off_policies p JOIN time_off_types t ON t.id = p.type_id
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
		ID      string    `json:"id"`
		Date    string    `json:"date"`
		Kind    string    `json:"kind"`
		Amount  string    `json:"amount"`
		Balance string    `json:"balance"`
		Note    string    `json:"note"`
		By      *string   `json:"by"`
		At      time.Time `json:"at"`
	}
	rows, err := s.DB.Query(r.Context(), `SELECT e.id::text, e.day::text, e.kind, trim_scale(e.amount)::text, trim_scale(sum(e.amount) OVER (ORDER BY e.day, e.id))::text, e.note, u.name, e.created_at
		FROM time_off_entries e LEFT JOIN users u ON u.id = e.created_by WHERE e.employee_id = $1 AND e.type_id = $2
		ORDER BY e.day DESC, e.id DESC LIMIT $3 OFFSET $4`, id, kind, pageSize+1, (page-1)*pageSize)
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
