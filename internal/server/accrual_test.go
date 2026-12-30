package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/timeoff"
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

// service is what the server runs each night.
func (o *office) service() *timeoff.Service {
	return &timeoff.Service{DB: o.db, Company: &company.Company{Now: func() time.Time { return *o.now.at.Load() }}}
}

func (o *office) accrue() {
	o.t.Helper()
	if err := o.service().Accrue(o.t.Context()); err != nil {
		o.t.Fatal(err)
	}
}

func assignPath(id string) string { return "/api/v1_1/employees/" + id + "/time_off/policies" }

func from(policy, start string) string {
	return fmt.Sprintf(`[{"timeOffPolicyId":%s,"accrualStartDate":%q}]`, policy, start)
}

// person is someone new without any time off.
func (o *office) person(name, hired string) string {
	o.t.Helper()
	return o.hire(o.ada, name, "Adler", `,"hireDate":"`+hired+`"`)
}

// has is the balance of a category at the end of a day.
func (o *office) has(id, kind, day string) string {
	o.t.Helper()
	for _, b := range o.ada.want(200, "GET", "/api/v1/employees/"+id+"/time_off/calculator?precision=4&end="+day, "").body.([]any) {
		if b := b.(map[string]any); b["timeOffType"] == kind {
			return b["balance"].(string)
		}
	}
	return "none"
}

// written is every entry of a category, the oldest first.
func (o *office) written(id, kind string) string {
	o.t.Helper()
	var out []string
	for page := 1; ; page++ {
		got := o.ada.want(200, "GET", fmt.Sprintf("/api/serenehr/1/employees/%s/time-off/%s/entries?page=%d", id, kind, page), "")
		for _, e := range got.at("entries").([]any) {
			e := e.(map[string]any)
			out = append(out, fmt.Sprint(e["date"], " ", e["kind"], " ", e["amount"]))
		}
		if got.at("hasMore") != true {
			break
		}
	}
	slices.Reverse(out)
	return strings.Join(out, ", ")
}

func TestAccrue(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	policy := o.accruing(o.vacation, "Grows", monthly)
	noa := o.person("Noa", "2026-03-16")
	got := o.ada.want(200, "PUT", assignPath(noa), from(policy, "2026-03-16"))
	equal(t, "start", got.at(0, "accrualStartDate"), "2026-03-16")
	equal(t, "listed", o.ada.want(200, "GET", assignPath(noa), "").at(0, "accrualStartDate"), "2026-03-16")
	const spring = "2026-03-31 accrued 0.6452, 2026-04-30 accrued 1.25, 2026-05-31 accrued 1.25"
	check := func() {
		t.Helper()
		equal(t, "entries", o.written(noa, o.vacation), spring)
		equal(t, "now", o.has(noa, o.vacation, "2026-06-15"), "3.1452")
		equal(t, "in April", o.has(noa, o.vacation, "2026-04-30"), "1.8952")
		equal(t, "in December", o.has(noa, o.vacation, "2026-12-31"), "11.8952")
		equal(t, "next year", o.has(noa, o.vacation, "2027-01-01"), "5.0000")
	}
	check()
	o.accrue()
	o.accrue()
	check()
	// A server that is late shows the same.
	o.now.set(t, "2026-07-02T12:00:00Z")
	equal(t, "late", o.has(noa, o.vacation, "2026-07-02"), "4.3952")
	equal(t, "not written yet", o.written(noa, o.vacation), spring)
	o.accrue()
	equal(t, "after it", o.has(noa, o.vacation, "2026-07-02"), "4.3952")
	equal(t, "written", o.written(noa, o.vacation), spring+", 2026-06-30 accrued 1.25")

	shown := o.ada.want(200, "GET", "/api/serenehr/1/employees/"+noa+"/time-off", "").at("balances", 0).(map[string]any)
	equal(t, "next", asJSON(shown["next"]), `{"amount":"1.25","date":"2026-07-31"}`)
	equal(t, "expiring", asJSON(shown["expiring"]), `{"amount":"6.8952","date":"2027-01-01"}`)
	later := o.ada.want(200, "GET", "/api/serenehr/1/employees/"+noa+"/time-off?on=2026-12-31", "")
	equal(t, "on a day", later.at("balances", 0, "balance"), "11.90")
	o.ada.want(400, "GET", "/api/serenehr/1/employees/"+noa+"/time-off?on=9999-12-31", "")
	o.ada.want(400, "GET", "/api/v1/employees/"+noa+"/time_off/calculator?end=2199-12-31", "")
	o.jonas.want(403, "GET", "/api/serenehr/1/employees/"+noa+"/time-off?on=2026-12-31", "")
}

// A server that was off over New Year writes what it would have written day by day.
func TestAccrueLate(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	policy := o.accruing(o.vacation, "Grows", monthly)
	late, daily := o.person("Noa", "2026-01-01"), o.person("Omar", "2026-01-01")
	for _, id := range []string{late, daily} {
		o.ada.want(200, "PUT", assignPath(id), from(policy, "2026-01-01"))
		o.adjust(id, o.vacation, "2027-01-04", "-1")
	}
	day := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	for ; day.Before(time.Date(2027, 1, 30, 0, 0, 0, 0, time.UTC)); day = day.AddDate(0, 0, 1) {
		o.now.set(t, day.Format(time.RFC3339))
		var id int64
		if _, err := fmt.Sscan(daily, &id); err != nil {
			t.Fatal(err)
		}
		if err := o.service().Settle(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	o.accrue()
	want := o.written(daily, o.vacation)
	if !strings.Contains(want, "2027-01-01 expired -10, 2027-01-04 adjustment -1") {
		t.Errorf("day by day: %s", want)
	}
	equal(t, "late", o.written(late, o.vacation), want)
}

func TestAccrueTogether(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.ada.want(200, "PUT", assignPath(o.mei), from(o.accruing(o.vacation, "Grows", monthly), "2026-06-01"))
	id := o.ask("2026-08-03", "2026-08-03", "")
	o.now.set(t, "2026-08-01T12:00:00Z")
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if err := o.service().Accrue(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	all.Go(func() { o.rosa.want(200, "PUT", statusPath(id), yes) })
	all.Wait()
	equal(t, "once", o.written(o.mei, o.vacation), "2026-01-01 adjustment 10, 2026-06-30 accrued 1.25, 2026-07-31 accrued 1.25, 2026-08-03 used -1")
}

func TestStartOfPolicy(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	policy := o.accruing(o.vacation, "Grows", monthly)
	noa := o.person("Noa", "2026-02-01")
	path := "/api/serenehr/1/employees/" + noa + "/time-off/" + o.vacation + "/start"
	body := `{"policyId":"` + policy + `","start":"2026-02-01"}`
	equal(t, "before saving", o.ada.want(200, "POST", path, body).at("balance"), "5")
	equal(t, "nothing yet", o.written(noa, o.vacation), "")
	equal(t, "no policy yet", len(o.ada.want(200, "GET", assignPath(noa), "").body.([]any)), 0)
	o.ada.want(200, "PUT", assignPath(noa), from(policy, "2026-02-01"))
	equal(t, "after saving", o.has(noa, o.vacation, "2026-06-15"), "5.0000")

	for _, start := range []string{`"2026-01-31"`, `"2031-06-16"`, `"soon"`, `null`} {
		o.ada.want(400, "PUT", assignPath(o.person("Omar", "2026-02-01")), `[{"timeOffPolicyId":`+policy+`,"accrualStartDate":`+start+`}]`)
	}
	o.ada.want(400, "POST", path, `{"policyId":"`+o.openEnded+`","start":"2026-02-01"}`)
	o.jonas.want(403, "POST", path, body)
	o.jonas.want(403, "PUT", assignPath(noa), from(policy, "2026-02-01"))
	equal(t, "without a schedule", o.ada.want(200, "PUT", assignPath(o.other), from(o.full, "2026-02-01")).at(0, "accrualStartDate"), nil)
}

func TestChangedSchedule(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	one := strings.Replace(monthly, "1.25", "1", 1)
	two, three := strings.Replace(monthly, "1.25", "2", 1), strings.Replace(monthly, "1.25", "3", 1)
	policy := o.accruing(o.vacation, "Grows", one)
	noa := o.person("Noa", "2026-05-01")
	o.ada.want(200, "PUT", assignPath(noa), from(policy, "2026-05-01"))
	change := func(day, schedule string) {
		t.Helper()
		o.ada.want(204, "PUT", policyPath+policy, fmt.Sprintf(`{"name":"Grows","archived":false,"from":%q,"schedule":%s}`, day, schedule))
	}
	change("2026-07-01", three)
	equal(t, "planned", o.has(noa, o.vacation, "2026-07-31"), "5.0000")
	change("2026-06-16", three)
	change("2026-06-16", two)
	equal(t, "in June", o.has(noa, o.vacation, "2026-06-30"), "2.5000")
	equal(t, "in July", o.has(noa, o.vacation, "2026-07-31"), "4.5000")
	o.now.set(t, "2026-08-01T12:00:00Z")
	o.accrue()
	equal(t, "written", o.written(noa, o.vacation), "2026-05-31 accrued 1, 2026-06-15 accrued 0.5, 2026-06-30 accrued 1, 2026-07-31 accrued 2")
}

func TestEndAndAgain(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	last := o.accruing(o.vacation, "Last day", strings.Replace(monthly, "1.25", "1", 1))
	first := o.accruing(o.vacation, "First day", strings.Replace(monthly, `"1.25"`, `"1"`, 1)[:len(monthly)-4]+`,"early":true}`)
	june := func(id string) string {
		t.Helper()
		return o.has(id, o.vacation, "2026-06-30")
	}
	end := func(id string) {
		t.Helper()
		o.ada.want(204, "DELETE", "/api/serenehr/1/employees/"+id+"/time-off/"+o.vacation+"/policy", "")
	}
	for name, policy := range map[string]string{"last": last, "first": first} {
		noa := o.person("Noa", "2026-06-01")
		give := func(status int, policy, start string) {
			t.Helper()
			o.ada.want(status, "PUT", assignPath(noa), from(policy, start))
		}
		give(200, policy, "2026-06-01")
		give(200, policy, "2026-06-01")
		equal(t, name+", saved twice", june(noa), "1.0000")
		end(noa)
		if name == "last" {
			equal(t, "the share of 14 days", june(noa), "none")
			equal(t, "is written", o.written(noa, o.vacation), "2026-06-14 accrued 0.4667")
		}
		give(400, policy, "2026-06-01") // It was paid already.
		give(400, policy, "2026-07-01")
		give(200, policy, "2026-06-15")
		equal(t, name+", again", june(noa), "1.0000")
		give(200, map[string]string{"last": first, "first": last}[name], "2026-06-15")
		equal(t, name+", another", june(noa), "1.0000")
		give(200, o.full, "2026-06-15")
		equal(t, name+", without", o.has(noa, o.vacation, "2026-12-31"), map[string]string{"last": "1.0000", "first": "1.0000"}[name])
	}
	// Also if the first period counts in full.
	whole := o.accruing(o.vacation, "In full", strings.Replace(monthly, `"1.25"`, `"1"`, 1)[:len(monthly)-4]+`,"early":true,"fullFirst":true}`)
	ends := o.accruing(o.vacation, "In full, later", strings.Replace(monthly, `"1.25"`, `"1"`, 1)[:len(monthly)-4]+`,"fullFirst":true}`)
	for _, policy := range []string{whole, ends} {
		noa := o.person("Noa", "2026-06-01")
		o.ada.want(200, "PUT", assignPath(noa), from(policy, "2026-06-01"))
		end(noa)
		o.ada.want(200, "PUT", assignPath(noa), from(policy, "2026-06-15"))
		equal(t, "in full, again", june(noa), "1.0000")
	}
	// The start can change until something is written.
	omar := o.person("Omar", "2026-01-01")
	o.ada.want(200, "PUT", assignPath(omar), from(last, "2026-08-01"))
	o.ada.want(200, "PUT", assignPath(omar), from(last, "2026-05-01"))
	o.ada.want(409, "PUT", assignPath(omar), from(last, "2026-04-01"))
}

func TestLateEntry(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	none := strings.Replace(monthly, "1.25", "0", 1)
	o.now.set(t, "2026-12-31T12:00:00Z")
	noa := o.person("Noa", "2025-01-01")
	o.ada.want(200, "PUT", assignPath(noa), from(o.accruing(o.vacation, "Grows", none), "2025-01-01"))
	o.adjust(noa, o.vacation, "2026-12-01", "8")
	o.now.set(t, "2027-01-05T12:00:00Z")
	equal(t, "before it is written", o.has(noa, o.vacation, "2027-01-05"), "5.0000")
	o.accrue()
	equal(t, "cut", o.written(noa, o.vacation), "2026-12-01 adjustment 8, 2027-01-01 expired -3")
	took := func(day, amount, balance string) {
		t.Helper()
		o.adjust(noa, o.vacation, day, amount)
		equal(t, "after "+amount, o.has(noa, o.vacation, "2027-01-05"), balance)
	}
	took("2026-12-28", "-1", "5.0000")
	if text := o.written(noa, o.vacation); !strings.HasSuffix(text, "2027-01-01 expired -3, 2027-01-01 expired 1") {
		t.Error(text)
	}
	took("2026-12-29", "-4", "3.0000")
	took("2026-12-30", "4", "5.0000")
	o.accrue()
	took("2027-01-04", "2", "7.0000")

	// Time off that is recorded late does the same.
	mei := o.mei
	o.adjust(mei, o.vacation, "2026-01-02", "-2") // 8 days
	o.ada.want(200, "PUT", assignPath(mei), from(o.accruing(o.vacation, "Grows too", none), "2026-01-01"))
	equal(t, "of 8", o.has(mei, o.vacation, "2027-01-05"), "5.0000")
	o.lena.want(201, "PUT", askPath(mei), asked("approved", o.vacation, "2026-12-28", "2026-12-28", ""))
	equal(t, "of 7", o.has(mei, o.vacation, "2027-01-05"), "5.0000")
}

func TestLeaves(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	policy := o.accruing(o.vacation, "Grows", strings.Replace(monthly, "1.25", "1", 1))
	leave := func(id, day string) {
		t.Helper()
		o.ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"`+day+`","employmentStatus":"Terminated"}`)
	}
	early, late := o.person("Noa", "2026-01-01"), o.person("Omar", "2026-01-01")
	for _, id := range []string{early, late} {
		o.ada.want(200, "PUT", assignPath(id), from(policy, "2026-05-01"))
	}
	leave(early, "2026-06-15")
	equal(t, "its share", o.has(early, o.vacation, "2026-06-30"), "1.5000")
	equal(t, "nothing is cut", o.has(early, o.vacation, "2027-06-30"), "1.5000")
	o.now.set(t, "2026-07-10T12:00:00Z")
	o.accrue()
	leave(late, "2026-06-15")
	equal(t, "what was earned stays", o.has(late, o.vacation, "2026-12-31"), "2.0000")
}

func TestAskAhead(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	// Mei has 2 days now, 5 at the start of September and 9 at the end of the year, of which 5 stay.
	o.adjust(o.mei, o.vacation, "2026-01-01", "-10")
	o.ada.want(200, "PUT", assignPath(o.mei), from(o.accruing(o.vacation, "Grows", strings.Replace(monthly, "1.25", "1", 1)), "2026-04-01"))
	preview := func(start, end string) string {
		t.Helper()
		got := o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":%q,"end":%q}`, o.vacation, start, end))
		return fmt.Sprint(got.at("before"), " ", got.at("after"), " ", got.at("problem"), " ", got.at("problemDay"))
	}
	refused := func(start, end, message string) {
		t.Helper()
		got := o.meiC.want(400, "PUT", askPath(o.mei), asked("requested", o.vacation, start, end, ""))
		equal(t, start+" to "+end, got.at("error", "fields", "timeOffTypeId"), "The balance isn't enough: "+message+".")
	}
	equal(t, "now", preview("2026-06-22", "2026-06-24"), "2 -1 tooMuch 2026-06-24")
	equal(t, "5 days in September", preview("2026-09-07", "2026-09-14"), "5 0 <nil> <nil>")
	equal(t, "6 days", preview("2026-09-07", "2026-09-15"), "5 -1 tooMuch 2026-09-15")
	refused("2026-09-07", "2026-09-15", "1 is missing on 2026-09-15")
	equal(t, "5 in January", preview("2027-01-04", "2027-01-11"), "5 0 <nil> <nil>")
	refused("2027-01-04", "2027-01-12", "1 is missing on 2027-01-12")

	// Time taken in December isn't cut in January.
	december := o.ask("2026-12-07", "2026-12-10", "")
	equal(t, "with 4 in December", preview("2027-01-04", "2027-01-11"), "5 0 <nil> <nil>")
	o.rosa.want(200, "PUT", statusPath(december), yes)
	equal(t, "approved", o.has(o.mei, o.vacation, "2027-01-01"), "5.0000")

	// What is promised for September can't be used in July.
	september := o.ask("2026-09-07", "2026-09-07", "")
	list := o.rosa.want(200, "GET", "/api/serenehr/1/time-off/waiting", "")
	equal(t, "the approver sees", fmt.Sprint(list.at("requests", 0, "before"), " ", list.at("requests", 0, "after")), "5 4")
	o.rosa.want(200, "PUT", statusPath(september), yes)
	o.meiC.want(200, "PUT", statusPath(december), `{"status":"canceled"}`)
	rest := o.ask("2026-09-08", "2026-09-14", "") // 4 days, so all 5 of September are gone
	o.rosa.want(200, "PUT", statusPath(rest), yes)
	refused("2026-07-06", "2026-07-06", "1 is missing on 2026-09-14")
	// In December there are 4 again, and nothing is cut.
	equal(t, "at the end", o.has(o.mei, o.vacation, "2027-01-01"), "4.0000")

	// It fails at approval if less was earned than promised.
	november := o.ask("2026-11-02", "2026-11-03", "")
	o.ada.want(200, "PUT", assignPath(o.mei), from(o.full, "2026-06-15"))
	o.rosa.want(400, "PUT", statusPath(november), yes)
}

func TestHoursWorked(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	const schedule = `{"every":"hour","carryOver":"01-01","levels":[{"after":0,"unit":"days","amount":"1","perHours":"30","most":"6"},{"after":1,"unit":"years","amount":"2","perHours":"30","most":"6"}]}`
	kind := o.ada.want(201, "POST", typesPath, `{"name":"Safe time","units":"hours"}`).at("id").(string)
	noa := o.person("Noa", "2025-06-10")
	o.ada.want(200, "PUT", assignPath(noa), from(o.accruing(kind, "By hours", schedule), "2026-05-01"))
	path := "/api/serenehr/1/employees/" + noa + "/time-off/" + kind + "/hours"
	add := func(status int, day, hours string) reply {
		t.Helper()
		return o.lena.want(status, "POST", path, fmt.Sprintf(`{"day":%q,"hours":%q}`, day, hours))
	}
	equal(t, "1 for every 30", add(201, "2026-05-31", "80").at("amount"), "2.6667")
	add(409, "2026-05-31", "80")
	equal(t, "the second level", add(201, "2026-06-14", "45").at("amount"), "3")
	equal(t, "up to the highest balance", add(201, "2026-06-15", "30").at("amount"), "0.3333")
	add(400, "2026-06-16", "10") // tomorrow
	add(400, "2026-04-30", "10") // before the start
	add(400, "2026-06-10", "0")
	add(400, "2026-06-10", "many")
	equal(t, "balance", o.has(noa, kind, "2026-12-31"), "6.0000")
	equal(t, "entries", o.written(noa, kind), "2026-05-31 accrued 2.6667, 2026-06-14 accrued 3, 2026-06-15 accrued 0.3333")
	equal(t, "hours", o.ada.want(200, "GET", "/api/serenehr/1/employees/"+noa+"/time-off/"+kind+"/entries", "").at("entries", 1, "hours"), "45")
	shown := o.ada.want(200, "GET", "/api/serenehr/1/employees/"+noa+"/time-off", "")
	equal(t, "counts hours", shown.at("balances", 0, "byHours"), true)

	// At the highest balance there is nothing to add, but it can't be entered twice.
	o.now.set(t, "2026-06-20T12:00:00Z")
	equal(t, "nothing more", add(201, "2026-06-20", "30").at("amount"), "0")
	add(409, "2026-06-20", "30")
	o.ada.want(400, "POST", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/hours", `{"day":"2026-06-10","hours":"8"}`)
	o.jonas.want(403, "POST", path, `{"day":"2026-06-10","hours":"8"}`)
	o.meiC.want(403, "POST", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/hours", `{"day":"2026-06-10","hours":"8"}`)
}

// newYear is someone with 8 days on December 31, of which 5 carry over with the policy.
func (o *office) newYear() (id, policy, other string) {
	o.t.Helper()
	o.now.set(o.t, "2026-12-31T12:00:00Z")
	none := strings.Replace(monthly, "1.25", "0", 1)
	policy, other = o.accruing(o.vacation, "Stays "+fmt.Sprint(time.Now().UnixNano()), none), o.accruing(o.vacation, "Other "+fmt.Sprint(time.Now().UnixNano()), none)
	id = o.person("Noa", "2025-01-01")
	o.ada.want(200, "PUT", assignPath(id), from(policy, "2025-06-01"))
	o.adjust(id, o.vacation, "2026-12-01", "8")
	return id, policy, other
}

func TestSwitchAtNewYear(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	for _, late := range []bool{true, false} {
		noa, policy, other := o.newYear()
		o.now.set(t, "2027-01-01T12:00:00Z")
		if !late {
			o.accrue()
		}
		o.ada.want(200, "PUT", assignPath(noa), from(other, "2027-01-01"))
		equal(t, fmt.Sprint("switched, run is late: ", late), o.has(noa, o.vacation, "2027-01-01"), "5.0000")
		// The cut of the policy before is still corrected.
		o.now.set(t, "2027-01-06T12:00:00Z")
		o.accrue()
		o.ada.want(200, "PUT", assignPath(noa), from(policy, "2027-01-06"))
		o.adjust(noa, o.vacation, "2026-12-28", "-1")
		equal(t, "and late time off", o.has(noa, o.vacation, "2027-01-06"), "5.0000")
	}
}

// What was cut already counts as something that the policy did.
func TestStartAfterCut(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	noa, policy, other := o.newYear()
	o.now.set(t, "2027-01-05T12:00:00Z")
	o.accrue()
	o.ada.want(409, "PUT", assignPath(noa), from(policy, "2025-03-01"))
	o.ada.want(400, "PUT", assignPath(noa), from(other, "2025-03-01"))
	equal(t, "balance", o.has(noa, o.vacation, "2027-01-05"), "5.0000")
}

func TestScheduleOnTheDayOfTheCut(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	noa, policy, _ := o.newYear()
	o.now.set(t, "2027-01-01T12:00:00Z")
	o.accrue()
	change := func(day, carry string) {
		t.Helper()
		o.ada.want(204, "PUT", policyPath+policy, fmt.Sprintf(`{"name":"Changed","archived":false,"from":%q,"schedule":%s}`, day, strings.Replace(strings.Replace(monthly, "1.25", "0", 1), `"5"`, `"`+carry+`"`, 1)))
	}
	check := func(want string) {
		t.Helper()
		equal(t, "shown", o.has(noa, o.vacation, o.now.at.Load().Format(time.DateOnly)), want+".0000")
		got := o.ada.want(200, "POST", previewPath(noa), fmt.Sprintf(`{"typeId":%q,"start":"2027-01-11","end":"2027-01-11"}`, o.vacation))
		equal(t, "checked", got.at("before"), want)
	}
	check("5")
	change("2027-01-01", "7")
	check("7")
	o.now.set(t, "2027-01-02T12:00:00Z")
	o.accrue()
	check("7")
	// Later changes leave that cut alone.
	change("2027-01-02", "3")
	o.accrue()
	check("7")
	o.adjust(noa, o.vacation, "2027-01-02", "-1")
	check("6")
}

func TestLeftBeforeTheCut(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	noa, _, _ := o.newYear()
	o.now.set(t, "2027-01-05T12:00:00Z")
	o.accrue()
	equal(t, "cut", o.has(noa, o.vacation, "2027-01-05"), "5.0000")
	o.ada.want(200, "POST", people+"/"+noa+"/tables/employmentStatus", `{"date":"2026-12-31","employmentStatus":"Terminated"}`)
	equal(t, "comes back at once", o.has(noa, o.vacation, "2027-01-05"), "8.0000")
	o.now.set(t, "2027-01-06T12:00:00Z")
	o.accrue()
	equal(t, "and is written", o.written(noa, o.vacation), "2026-12-01 adjustment 8, 2027-01-01 expired -3, 2027-01-01 expired 3")
}
