package bamboohr

import (
	"context"
	"encoding/json"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/occupysaas/serenehr/internal/fields"
)

// AwayType is a category of time off. Ids and amounts are text in all of these.
type AwayType struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Units string `json:"units"`
}

// AwayPolicy is a policy of a category. Kind is accruing, discretionary or manual.
type AwayPolicy struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// AwayBalance is what somebody has of a category at the end of a day. Used is since the year began.
type AwayBalance struct {
	Type   string `json:"type"`
	Units  string `json:"units"`
	Amount string `json:"amount"`
	Used   string `json:"used"`
	Kind   string `json:"kind"`
}

// AwayAssigned is a policy that somebody has.
type AwayAssigned struct {
	Policy string `json:"policy"`
	Type   string `json:"type"`
}

// AwayDay is what a request takes of a day.
type AwayDay struct {
	Day    string `json:"day"`
	Amount string `json:"amount"`
}

// AwayRequest is a request for time off. State is BambooHR's word.
type AwayRequest struct {
	ID       string    `json:"id"`
	Person   string    `json:"person"`
	Type     string    `json:"type"`
	TypeName string    `json:"typeName"`
	Units    string    `json:"units"`
	State    string    `json:"state"`
	Start    string    `json:"start"`
	End      string    `json:"end"`
	Created  string    `json:"created"`
	Amount   string    `json:"amount"`
	Days     []AwayDay `json:"days"`
	// Note is the employee's, and Answer the manager's.
	Note   string `json:"note"`
	Answer string `json:"answer"`
}

// HolidayAudience says who has a holiday.
type HolidayAudience struct {
	Mode       string   `json:"mode"`
	Lists      []string `json:"lists"`
	Specific   []string `json:"specific"`
	Additional []string `json:"additional"`
	Exempt     []string `json:"exempt"`
}

// HolidayStatus are the paid hours for an employment status.
type HolidayStatus struct {
	Status string `json:"status"`
	Hours  string `json:"hours"`
}

// HolidayPay is how a holiday is paid.
type HolidayPay struct {
	Mode       string          `json:"mode"`
	Hours      *string         `json:"hours"`
	Statuses   []HolidayStatus `json:"statuses"`
	Multiplier *string         `json:"multiplier"`
}

// Holiday is one of the company's.
type Holiday struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Start     string          `json:"start"`
	End       *string         `json:"end"`
	Public    bool            `json:"public"`
	Countries []string        `json:"countries"`
	Audience  HolidayAudience `json:"audience"`
	Pay       *HolidayPay     `json:"pay"`
}

// States are BambooHR's words for the state of a request.
var States = []string{"approved", "denied", "superceded", "requested", "canceled"}

// amount is a number with at most 4 decimals and without zeros at its end.
func amount(from any) (string, bool) {
	written := text(from)
	number, ok := new(big.Rat).SetString(written)
	if !ok || len(written) > 40 || strings.ContainsAny(written, "/eEpPxX_") {
		return "", false
	}
	rounded := number.FloatString(4)
	rounded = strings.TrimSuffix(strings.TrimRight(rounded, "0"), ".")
	if rounded == "-0" {
		rounded = "0"
	}
	return rounded, true
}

func (c *Client) timeOff(ctx context.Context, site, key string) ([]AwayType, []AwayPolicy, error) {
	var types struct {
		All []struct{ ID, Name, Units any } `json:"timeOffTypes"`
	}
	if err := c.get(ctx, site, key, "v1/meta/time_off/types", nil, &types); err != nil {
		return nil, nil, err
	}
	var policies []struct {
		ID, Name any
		Type     any `json:"timeOffTypeId"`
		Kind     any `json:"type"`
	}
	if err := c.get(ctx, site, key, "v1/meta/time_off/policies", nil, &policies); err != nil {
		return nil, nil, err
	}
	kinds := []AwayType{}
	for _, one := range types.All {
		t := AwayType{text(one.ID), text(one.Name), text(one.Units)}
		if t.ID == "" || t.Name == "" || t.Units != "hours" && t.Units != "days" {
			return nil, nil, unreadable()
		}
		kinds = append(kinds, t)
	}
	all := []AwayPolicy{}
	for _, one := range policies {
		p := AwayPolicy{text(one.ID), text(one.Type), text(one.Name), text(one.Kind)}
		if p.ID == "" || p.Type == "" || !slices.Contains(policyKinds, p.Kind) {
			return nil, nil, unreadable()
		}
		all = append(all, p)
	}
	return kinds, all, nil
}

var policyKinds = []string{"accruing", "discretionary", "manual"}

// timeOffOf reads what somebody has at the end of a day. hidden says that the key may not see it.
func (c *Client) timeOffOf(ctx context.Context, site, key, person, day string) (balances []AwayBalance, policies []AwayAssigned, hidden bool, err error) {
	refuses := func(err error) bool { return slices.Contains([]string{"forbidden", "missing"}, reasonOf(err)) }
	var have []struct {
		Type                           any `json:"timeOffType"`
		Units, Balance, UsedYearToDate any
		Kind                           any `json:"policyType"`
	}
	err = c.get(ctx, site, key, "v1/employees/"+person+"/time_off/calculator", url.Values{"end": {day}, "precision": {"4"}}, &have)
	if refuses(err) {
		return []AwayBalance{}, []AwayAssigned{}, true, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	var given []struct {
		Policy any `json:"timeOffPolicyId"`
		Type   any `json:"timeOffTypeId"`
	}
	err = c.get(ctx, site, key, "v1_1/employees/"+person+"/time_off/policies", nil, &given)
	if refuses(err) {
		return []AwayBalance{}, []AwayAssigned{}, true, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	balances, policies = []AwayBalance{}, []AwayAssigned{}
	for _, one := range have {
		b := AwayBalance{Type: text(one.Type), Units: text(one.Units), Kind: text(one.Kind)}
		var ok, known bool
		b.Amount, ok = amount(one.Balance)
		b.Used, known = amount(one.UsedYearToDate)
		if b.Kind == "discretionary" && !ok {
			b.Amount, ok = "0", true // It has no limit, so this says nothing.
		}
		if b.Type == "" || !ok || !known || !slices.Contains(policyKinds, b.Kind) {
			return nil, nil, false, unreadable()
		}
		balances = append(balances, b)
	}
	for _, one := range given {
		a := AwayAssigned{text(one.Policy), text(one.Type)}
		if a.Policy == "" || a.Type == "" {
			return nil, nil, false, unreadable()
		}
		policies = append(policies, a)
	}
	return balances, policies, false, nil
}

// requests reads those that have a day in a year. Notes can say why somebody is ill, so they only
// come if they are wanted.
func (c *Client) requests(ctx context.Context, site, key string, year int, notes bool) ([]AwayRequest, error) {
	y := strconv.Itoa(year)
	query := url.Values{"start": {y + "-01-01"}, "end": {y + "-12-31"}}
	if !notes {
		query.Set("excludeNote", "1")
	}
	var answer []struct {
		ID         any
		EmployeeID any
		Start, End any
		Created    any
		Status     struct{ Status any }
		Type       struct{ ID, Name any }
		Amount     struct{ Unit, Amount any }
		Dates      any
		Notes      any
	}
	if err := c.get(ctx, site, key, "v1/time_off/requests", query, &answer); err != nil {
		return nil, err
	}
	all := []AwayRequest{}
	for _, one := range answer {
		q := AwayRequest{ID: text(one.ID), Person: text(one.EmployeeID), Type: text(one.Type.ID), TypeName: text(one.Type.Name), Units: text(one.Amount.Unit),
			State: text(one.Status.Status), Start: text(one.Start), End: text(one.End), Created: text(one.Created), Days: []AwayDay{}}
		var ok bool
		if q.Amount, ok = amount(one.Amount.Amount); !ok || q.ID == "" || q.Person == "" || q.Type == "" || q.Units != "hours" && q.Units != "days" ||
			!slices.Contains(States, q.State) || !fields.ValidDate(q.Start) || !fields.ValidDate(q.End) || q.End < q.Start {
			return nil, unreadable()
		}
		// Without any days it is a list.
		days, _ := one.Dates.(map[string]any)
		for day, of := range days {
			n, ok := amount(of)
			if !ok || !fields.ValidDate(day) || strings.HasPrefix(n, "-") {
				return nil, unreadable()
			}
			if n != "0" {
				q.Days = append(q.Days, AwayDay{day, n})
			}
		}
		slices.SortFunc(q.Days, func(a, b AwayDay) int { return strings.Compare(a.Day, b.Day) })
		if said, ok := one.Notes.(map[string]any); ok && notes {
			q.Note, q.Answer = text(said["employee"]), text(said["manager"])
		}
		all = append(all, q)
	}
	return all, nil
}

// holidays reads a page of them, and how many pages there are.
func (c *Client) holidays(ctx context.Context, site, key string, page int) ([]Holiday, int, error) {
	var answer struct {
		Data []struct {
			ID, Name, StartDate, EndDate any
			IsPublic                     bool
			CountryCodes                 []any
			Audience                     struct {
				Mode                                                                              any
				FilterListValueIDs, SpecificEmployeeIDs, AdditionalEmployeeIDs, ExemptEmployeeIDs []any
			}
			HolidayPay *struct {
				Mode, DefaultHours, Multiplier any
				HoursByEmploymentStatus        []struct {
					Status any `json:"employmentStatusListValueId"`
					Hours  any
				}
			}
		}
		Meta struct {
			TotalPages json.Number
		}
	}
	if err := c.get(ctx, site, key, "v1/holidays", url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}}, &answer); err != nil {
		return nil, 0, err
	}
	texts := func(from []any) []string {
		all := []string{}
		for _, one := range from {
			all = append(all, text(one))
		}
		return all
	}
	maybe := func(from any) *string {
		if one := text(from); one != "" {
			return &one
		}
		return nil
	}
	all := []Holiday{}
	for _, one := range answer.Data {
		a := one.Audience
		h := Holiday{ID: text(one.ID), Name: text(one.Name), Start: text(one.StartDate), End: maybe(one.EndDate), Public: one.IsPublic, Countries: texts(one.CountryCodes),
			Audience: HolidayAudience{text(a.Mode), texts(a.FilterListValueIDs), texts(a.SpecificEmployeeIDs), texts(a.AdditionalEmployeeIDs), texts(a.ExemptEmployeeIDs)}}
		if h.ID == "" || h.Name == "" || !fields.ValidDate(h.Start) {
			return nil, 0, unreadable()
		}
		if p := one.HolidayPay; p != nil {
			h.Pay = &HolidayPay{text(p.Mode), maybe(p.DefaultHours), []HolidayStatus{}, maybe(p.Multiplier)}
			for _, s := range p.HoursByEmploymentStatus {
				h.Pay.Statuses = append(h.Pay.Statuses, HolidayStatus{text(s.Status), text(s.Hours)})
			}
		}
		all = append(all, h)
	}
	pages, err := strconv.Atoi(answer.Meta.TotalPages.String())
	if err != nil {
		return nil, 0, unreadable()
	}
	return all, pages, nil
}
