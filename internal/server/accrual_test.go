package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	policyPath  = "/api/serenehr/1/time-off/policies/"
	typesPath   = "/api/serenehr/1/time-off/types"
	examplePath = "/api/serenehr/1/time-off/example"
	// 1.25 days a month, of which at most 5 carry over.
	monthly = `{"every":"month","carryOver":"01-01","levels":[{"after":0,"unit":"days","amount":"1.25","carry":"5"}]}`
)

// accruing adds a policy to a category.
func (o *office) accruing(kind, name, schedule string) string {
	o.t.Helper()
	return o.ada.want(201, "POST", typesPath+"/"+kind+"/policies", fmt.Sprintf(`{"name":%q,"kind":"accruing","schedule":%s}`, name, schedule)).at("id").(string)
}

// policy is one of the page about policies.
func (o *office) policy(id string) map[string]any {
	o.t.Helper()
	for _, kind := range o.ada.want(200, "GET", typesPath, "").at("types").([]any) {
		for _, p := range kind.(map[string]any)["policies"].([]any) {
			if p := p.(map[string]any); p["id"] == id {
				return p
			}
		}
	}
	o.t.Fatalf("there is no policy %s", id)
	return nil
}

func asJSON(v any) string {
	text, _ := json.Marshal(v)
	return string(text)
}

func TestSchedules(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := o.accruing(o.vacation, "Grows", monthly)
	const full = `{"carryOver":"01-01","early":false,"every":"month","fullFirst":false,"levels":[{"after":0,"amount":"1.25","carry":"5","unit":"days"}],"nextPeriod":false,"reset":false}`
	equal(t, "schedule", asJSON(o.policy(id)["schedule"]), full)
	equal(t, "nothing planned", o.policy(id)["planned"], nil)
	equal(t, "a policy without", o.policy(o.full)["schedule"], nil)

	change := func(status int, from, schedule string) reply {
		t.Helper()
		return o.ada.want(status, "PUT", policyPath+id, fmt.Sprintf(`{"name":"Grows","archived":false,"from":%q,"schedule":%s}`, from, schedule))
	}
	two, three := strings.Replace(monthly, "1.25", "2", 1), strings.Replace(monthly, "1.25", "3", 1)
	change(204, "2026-07-01", two)
	equal(t, "still", asJSON(o.policy(id)["schedule"]), full)
	equal(t, "planned", asJSON(o.policy(id)["planned"]), `{"from":"2026-07-01","schedule":`+strings.Replace(full, "1.25", "2", 1)+`}`)
	// A change before what is planned takes its place.
	change(204, "2026-06-15", three)
	equal(t, "now", asJSON(o.policy(id)["schedule"]), strings.Replace(full, "1.25", "3", 1))
	equal(t, "no plan anymore", o.policy(id)["planned"], nil)
	change(204, "2026-06-15", two)
	equal(t, "the last change counts", asJSON(o.policy(id)["schedule"]), strings.Replace(full, "1.25", "2", 1))
	o.ada.want(204, "PUT", policyPath+id, `{"name":"Grows more","archived":false}`)
	equal(t, "renamed only", asJSON(o.policy(id)["schedule"]), strings.Replace(full, "1.25", "2", 1))

	wrong := func(got reply, field string) {
		t.Helper()
		if fields, _ := got.at("error", "fields").(map[string]any); fields[field] == nil {
			t.Errorf("%v doesn't name %s", got, field)
		}
	}
	wrong(change(400, "2026-06-14", two), "from")
	wrong(change(400, "2099-01-01", two), "from")
	wrong(change(400, "2026-07-01", `{"every":"month","carryOver":"01-01","levels":[]}`), "schedule.levels")
	wrong(change(400, "2026-07-01", strings.Replace(monthly, "1.25", "much", 1)), "schedule.levels.0.amount")
	wrong(change(400, "2026-07-01", strings.Replace(monthly, `"5"`, `"-5"`, 1)), "schedule.levels.0.carry")
	add := func(body string) reply {
		t.Helper()
		return o.ada.want(400, "POST", typesPath+"/"+o.vacation+"/policies", body)
	}
	wrong(add(`{"name":"B","kind":"accruing"}`), "schedule")
	wrong(add(`{"name":"B","kind":"manual","schedule":`+monthly+`}`), "schedule")
	wrong(o.ada.want(400, "PUT", policyPath+o.full, `{"name":"Full-time","archived":false,"from":"2026-07-01","schedule":`+monthly+`}`), "schedule")
	o.meiC.want(403, "POST", typesPath+"/"+o.vacation+"/policies", `{"name":"B","kind":"accruing","schedule":`+monthly+`}`)
	o.meiC.want(403, "PUT", policyPath+id, `{"name":"B","archived":false,"from":"2026-07-01","schedule":`+monthly+`}`)
}

func TestExample(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	got := o.ada.want(200, "POST", examplePath, `{"start":"2026-03-16","schedule":`+monthly+`}`)
	line := func(i int) string {
		t.Helper()
		e := got.at("entries", i).(map[string]any)
		return fmt.Sprint(e["date"], " ", e["kind"], " ", e["amount"], " ", e["balance"], " ", e["from"], " ", e["to"])
	}
	equal(t, "first", line(0), "2026-03-31 accrued 0.6452 0.6452 2026-03-16 2026-03-31")
	equal(t, "last of the year", line(9), "2026-12-31 accrued 1.25 11.8952 2026-12-01 2026-12-31")
	equal(t, "cut", line(10), "2027-01-01 expired -6.8952 5 <nil> <nil>")
	equal(t, "two years", got.at("entries", len(got.at("entries").([]any))-1, "date"), "2028-02-29")
	equal(t, "all", got.at("hasMore"), false)
	daily := o.ada.want(200, "POST", examplePath, `{"start":"2026-03-16","schedule":`+strings.Replace(monthly, "month", "day", 1)+`}`)
	equal(t, "at most", len(daily.at("entries").([]any)), 100)
	equal(t, "more", daily.at("hasMore"), true)
	o.ada.want(400, "POST", examplePath, `{"start":"soon","schedule":`+monthly+`}`)
	o.ada.want(400, "POST", examplePath, `{"start":"2026-03-16","schedule":{}}`)
	o.meiC.want(403, "POST", examplePath, `{"start":"2026-03-16","schedule":`+monthly+`}`)
}
