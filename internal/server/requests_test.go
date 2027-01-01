package server

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

// office is a company with people who ask for time off. Rosa leads Mei, who works from
// Monday to Thursday and has 10 days of vacation in 2026. Jonas has nothing to do with them,
// and Lena may change everyone's time off.
type office struct {
	*site
	now                             *clock
	ada, rosa, meiC, jonas, lena    *client
	mei, boss, other, hr            string
	vacation, sick, full, openEnded string
}

func newOffice(t *testing.T) *office {
	t.Helper()
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	o := &office{site: newSiteOf(t, &company.Company{Now: func() time.Time { return *now.at.Load() }}), now: now}
	s := o.site
	for _, one := range [][2]string{{"rosa@example.com", "Rosa Diaz"}, {"jonas@example.com", "Jonas Weber"}, {"lena@example.com", "Lena Koch"}} {
		s.addUser(one[0], one[1], false)
	}
	o.ada = s.signIn("ada@example.com")
	hire := func(first, last, email string) string {
		id := s.hire(o.ada, first, last, `,"hireDate":"2020-01-01"`)
		s.link(o.ada, id, email)
		return id
	}
	o.boss, o.mei = hire("Rosa", "Diaz", "rosa@example.com"), hire("Mei", "Tanaka", "mei@example.com")
	o.other, o.hr = hire("Jonas", "Weber", "jonas@example.com"), hire("Lena", "Koch", "lena@example.com")
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/jobInfo", `{"date":"2020-01-01","reportsTo":"`+o.boss+`"}`)
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/workWeek", `{"date":"2020-01-01","hours":"8,8,8,8,0,0,0"}`)
	s.role(o.ada, "Time off", s.number(o.ada, "lena@example.com"), "", `{"scope":"everyone","field":"timeOff","level":"edit"}`)
	o.rosa, o.meiC, o.jonas, o.lena = s.signIn("rosa@example.com"), s.signIn("mei@example.com"), s.signIn("jonas@example.com"), s.signIn("lena@example.com")

	const types = "/api/serenehr/1/time-off/types"
	add := func(path, body string) string {
		t.Helper()
		return o.ada.want(201, "POST", path, body).at("id").(string)
	}
	o.vacation, o.sick = add(types, `{"name":"Vacation","units":"days"}`), add(types, `{"name":"Sick","units":"hours"}`)
	o.full = add(types+"/"+o.vacation+"/policies", `{"name":"Full-time","kind":"manual"}`)
	o.openEnded = add(types+"/"+o.sick+"/policies", `{"name":"As needed","kind":"discretionary"}`)
	for _, id := range []string{o.mei, o.hr} {
		o.ada.want(200, "PUT", "/api/v1_1/employees/"+id+"/time_off/policies",
			`[{"timeOffPolicyId":`+o.full+`,"accrualStartDate":null},{"timeOffPolicyId":`+o.openEnded+`,"accrualStartDate":null}]`)
		o.adjust(id, o.vacation, "2026-01-01", "10")
	}
	return o
}

func (o *office) adjust(id, kind, day, amount string) {
	o.t.Helper()
	o.ada.want(201, "PUT", "/api/v1/employees/"+id+"/time_off/balance_adjustment", fmt.Sprintf(`{"date":%q,"timeOffTypeId":%s,"amount":%s}`, day, kind, amount))
}

func askPath(id string) string     { return "/api/v1/employees/" + id + "/time_off/request" }
func previewPath(id string) string { return "/api/serenehr/1/employees/" + id + "/time-off/preview" }

// asked is the body of a request. more is further JSON such as ,"amount":2.
func asked(state, kind, start, end, more string) string {
	return fmt.Sprintf(`{"status":%q,"timeOffTypeId":%q,"start":%q,"end":%q%s}`, state, kind, start, end, more)
}

// ask sends one of Mei's for vacation and returns its id.
func (o *office) ask(start, end, more string) string {
	o.t.Helper()
	return fmt.Sprint(o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.vacation, start, end, more)).at("id"))
}

// balance is Mei's vacation at the end of a day.
func (o *office) balance(day string) string {
	o.t.Helper()
	for _, one := range o.ada.want(200, "GET", "/api/v1/employees/"+o.mei+"/time_off/calculator?end="+day, "").body.([]any) {
		if one := one.(map[string]any); one["timeOffType"] == o.vacation {
			return one["balance"].(string)
		}
	}
	return "none"
}

func (o *office) states() (all string) {
	o.t.Helper()
	if err := o.db.QueryRow(o.t.Context(), "SELECT coalesce(string_agg(state, ' ' ORDER BY id), '') FROM time_off_requests").Scan(&all); err != nil {
		o.t.Fatal(err)
	}
	return all
}

func (o *office) holiday(day, name string) {
	o.t.Helper()
	o.ada.want(201, "POST", holidays, fmt.Sprintf(`{"name":%q,"startDate":%q,"endDate":%q,"audience":{"mode":"ALL_EMPLOYEES"}}`, name, day, day))
}

// status sends something and returns only the status, also outside of the test's goroutine.
func (c *client) status(method, path, body string) int {
	req, err := http.NewRequestWithContext(c.site.t.Context(), method, c.site.url+path, strings.NewReader(body))
	if err != nil {
		c.site.t.Error(err)
		return 0
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.site.t.Error(err)
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestAskForTimeOff(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.holiday("2026-07-08", "Summer Day")
	week := fmt.Sprintf(`{"typeId":%q,"start":"2026-07-06","end":"2026-07-12"}`, o.vacation)
	got := o.meiC.want(200, "POST", previewPath(o.mei), week)
	for name, want := range map[string]any{"units": "days", "total": "3", "before": "10", "after": "7", "below": "0", "problem": nil} {
		equal(t, name, got.at(name), want)
	}
	equal(t, "days and the holiday", len(got.at("days").([]any)), 4)
	equal(t, "holiday", got.at("days", 2, "holiday"), "Summer Day")
	equal(t, "costs nothing", got.at("days", 2, "full"), "0")
	equal(t, "full", got.at("days", 3, "full"), "1")
	part := o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":"2026-07-06","end":"2026-07-07","days":[{"date":"2026-07-06","amount":"0.5"}]}`, o.vacation))
	equal(t, "half a day", part.at("total"), "0.5")
	equal(t, "what the day has", part.at("days", 0, "full"), "1")
	hours := o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":"2026-07-06","end":"2026-07-07"}`, o.sick))
	equal(t, "hours", hours.at("total"), "16")
	equal(t, "not limited", hours.at("after"), nil)

	made := o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-07-06", "2026-07-12", `,"notes":[{"from":"employee","note":"By the sea"}]`))
	equal(t, "state", made.at("status", "status"), "requested")
	equal(t, "dates", fmt.Sprint(made.at("dates")), "map[2026-07-06:1 2026-07-07:1 2026-07-09:1]")
	equal(t, "amount", fmt.Sprint(made.at("amount")), "map[amount:3 unit:days]")
	equal(t, "note", made.at("notes", "employee"), "By the sea")
	equal(t, "approvers", len(made.at("approvers").([]any)), 1)
	equal(t, "Rosa", made.at("approvers", 0, 0, "displayName"), "Rosa Diaz")
	equal(t, "name", made.at("name"), "Mei Tanaka")
	equal(t, "can't approve", made.at("actions", "approve"), false)
	equal(t, "can cancel", made.at("actions", "cancel"), true)
	equal(t, "nothing taken yet", o.balance("2026-12-31"), "10.00")

	// A double click.
	o.meiC.want(409, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-07-06", "2026-07-12", ""))
	equal(t, "only one", o.states(), "requested")
	equal(t, "problem", o.meiC.want(200, "POST", previewPath(o.mei), week).at("problem"), "taken")

	// Two that fit in one day, also of two categories.
	half := `,"dates":[{"ymd":"2026-07-13","amount":0.5}]`
	o.ask("2026-07-13", "2026-07-13", half)
	o.meiC.want(409, "PUT", askPath(o.mei), asked("requested", o.sick, "2026-07-13", "2026-07-13", `,"amount":4.5`))
	o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.sick, "2026-07-13", "2026-07-13", `,"amount":4`))
	o.meiC.want(409, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-07-13", "2026-07-13", `,"amount":0.1`))

	// An amount fills the days in order.
	spread := o.meiC.want(201, "PUT", askPath("0"), asked("requested", o.vacation, "2026-08-03", "2026-08-09", `,"amount":1.5`))
	equal(t, "spread", fmt.Sprint(spread.at("dates")), "map[2026-08-03:1 2026-08-04:0.5]")

	for _, bad := range []string{
		asked("requested", o.vacation, "2026-08-10", "2026-08-16", `,"amount":4.5`),
		asked("requested", o.vacation, "2026-08-10", "2026-08-16", `,"dates":[{"ymd":"2026-08-10","amount":2}]`),
		asked("requested", o.vacation, "2026-08-10", "2026-08-16", `,"dates":[{"ymd":"2026-08-10","amount":0.5},{"ymd":"2026-08-10","amount":0.5}]`),
		asked("requested", o.vacation, "2026-08-10", "2026-08-10", `,"dates":[{"ymd":"2026-08-11","amount":1}]`),
		asked("requested", o.vacation, "2026-08-14", "2026-08-16", ""), // a weekend that begins on Friday
		asked("requested", o.vacation, "2026-07-08", "2026-07-08", ""), // the holiday
		asked("requested", o.vacation, "2026-08-10", "2026-08-09", ""),
		asked("requested", o.vacation, "2026-08-10", "2027-08-11", ""),
		asked("requested", o.vacation, "2026-02-30", "2026-03-01", ""),
		asked("requested", "999", "2026-08-10", "2026-08-10", ""),
		asked("maybe", o.vacation, "2026-08-10", "2026-08-10", ""),
		asked("requested", o.vacation, "2026-08-10", "2026-08-10", `,"notes":[{"from":"manager","note":"Fine"}]`),
		asked("requested", o.vacation, "2026-08-10", "2026-08-10", `,"previousRequest":"999"`),
	} {
		o.meiC.want(400, "PUT", askPath(o.mei), bad)
	}

	// Someone who isn't allowed. Rosa sees Mei's time off, but asking for her isn't seeing.
	for _, c := range []*client{o.jonas, o.rosa} {
		c.want(403, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-08-10", "2026-08-10", ""))
		c.want(403, "POST", previewPath(o.mei), week)
	}
	s := o.anonymous()
	s.want(401, "PUT", askPath(o.mei), "{}")
	s.want(401, "POST", previewPath(o.mei), "{}")
	o.ada.want(404, "PUT", askPath("999"), asked("requested", o.vacation, "2026-08-10", "2026-08-10", ""))
}

func TestLimit(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.ask("2026-07-06", "2026-07-15", "") // 7 days
	three := asked("requested", o.vacation, "2026-08-03", "2026-08-06", `,"amount":3`)
	more := asked("requested", o.vacation, "2026-08-03", "2026-08-06", `,"amount":3.5`)
	o.meiC.want(400, "PUT", askPath(o.mei), more)
	o.ada.want(204, "PUT", "/api/serenehr/1/time-off/policies/"+o.full, `{"name":"Full-time","archived":false,"below":"0.5"}`)
	id := fmt.Sprint(o.meiC.want(201, "PUT", askPath(o.mei), more).at("id"))
	o.ada.want(204, "PUT", "/api/serenehr/1/time-off/policies/"+o.full, `{"name":"Full-time","archived":false,"below":"0"}`)
	o.meiC.want(201, "PUT", askPath(o.mei), strings.Replace(three, "{", `{"previousRequest":"`+id+`",`, 1))
	got := o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":"2026-05-04","end":"2026-05-04"}`, o.vacation))
	equal(t, "all is promised for later", got.at("problem"), "tooMuch")
	equal(t, "the day it goes wrong", got.at("problemDay"), "2026-08-05")
	o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.sick, "2026-09-01", "2026-11-30", ""))

	// Next year's days count from the day they are entered for.
	o.adjust(o.mei, o.vacation, "2027-01-01", "2")
	o.meiC.want(400, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-12-31", "2027-01-04", `,"dates":[{"ymd":"2026-12-31","amount":0.1}]`))
	o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.vacation, "2027-01-04", "2027-01-05", ""))

	// Without a policy, and in an archived category.
	o.ada.want(204, "DELETE", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/policy", "")
	one := asked("requested", o.vacation, "2027-02-01", "2027-02-01", "")
	o.meiC.want(400, "PUT", askPath(o.mei), one)
	equal(t, "no policy", o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":"2027-02-01","end":"2027-02-01"}`, o.vacation)).at("problem"), "noPolicy")
	o.ada.want(204, "PUT", "/api/serenehr/1/time-off/types/"+o.sick, `{"name":"Sick","units":"hours","archived":true}`)
	o.meiC.want(400, "PUT", askPath(o.mei), asked("requested", o.sick, "2027-02-01", "2027-02-01", ""))
}

func TestTwoAtOnce(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	var all sync.WaitGroup
	got := make([]int, 2)
	for i, days := range [][2]string{{"2026-07-06", "2026-07-15"}, {"2026-08-03", "2026-08-12"}} {
		all.Go(func() {
			got[i] = o.meiC.status("PUT", askPath(o.mei), asked("requested", o.vacation, days[0], days[1], `,"amount":6`))
		})
	}
	all.Wait()
	slices.Sort(got)
	equal(t, "one fits", fmt.Sprint(got), "[201 400]")
}

func TestRecord(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	made := o.lena.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-07-06", "2026-07-07", `,"notes":[{"from":"manager","note":"Agreed by phone"}]`))
	equal(t, "state", made.at("status", "status"), "approved")
	equal(t, "note", made.at("notes", "manager"), "Agreed by phone")
	equal(t, "nobody has to approve", len(made.at("approvers").([]any)), 0)
	equal(t, "the first day", o.balance("2026-07-06"), "9.00")
	equal(t, "both", o.balance("2026-07-07"), "8.00")
	for _, state := range []string{"denied", "declined"} {
		equal(t, state, o.lena.want(201, "PUT", askPath(o.mei), asked(state, o.vacation, "2026-07-13", "2026-07-14", "")).at("status", "status"), "denied")
	}
	equal(t, "still", o.balance("2026-12-31"), "8.00")
	o.lena.want(400, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-08-03", "2026-08-30", ""))

	// Asking for someone else waits for their manager.
	equal(t, "for Mei", o.lena.want(201, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-07-20", "2026-07-20", "")).at("approvers", 0, 0, "displayName"), "Rosa Diaz")

	// Nobody records their own.
	for _, state := range []string{"approved", "denied"} {
		o.meiC.want(403, "PUT", askPath(o.mei), asked(state, o.vacation, "2026-07-27", "2026-07-27", ""))
		o.rosa.want(403, "PUT", askPath(o.mei), asked(state, o.vacation, "2026-07-27", "2026-07-27", ""))
		o.lena.want(403, "PUT", askPath(o.hr), asked(state, o.vacation, "2026-07-27", "2026-07-27", ""))
	}
	o.lena.want(201, "PUT", askPath(o.hr), asked("requested", o.vacation, "2026-07-27", "2026-07-27", ""))
}

func TestReplace(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	change := func(c *client, status int, id, start, end string) string {
		t.Helper()
		got := c.want(status, "PUT", askPath(o.mei), asked("requested", o.vacation, start, end, `,"previousRequest":"`+id+`"`))
		if status != 201 {
			return ""
		}
		return fmt.Sprint(got.at("id"))
	}
	// Eight days of ten, and one day later: only without the first is there enough.
	first := o.ask("2026-07-06", "2026-07-16", "")
	second := change(o.meiC, 201, first, "2026-07-07", "2026-07-20")
	equal(t, "waiting", o.states(), "superceded requested")
	change(o.meiC, 409, first, "2026-07-07", "2026-07-20")

	// What is approved stays until the change is.
	o.exec("DELETE FROM time_off_requests WHERE id = $1::text::bigint", second)
	approved := fmt.Sprint(o.lena.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-07-06", "2026-07-16", "")).at("id"))
	third := change(o.meiC, 201, approved, "2026-07-07", "2026-07-20")
	equal(t, "both", o.states(), "superceded approved requested")
	equal(t, "not taken back", o.balance("2026-12-31"), "2.00")
	change(o.meiC, 409, approved, "2026-07-08", "2026-07-08")
	// Changing the change still replaces the approved one.
	change(o.meiC, 201, third, "2026-07-08", "2026-07-21")
	change(o.meiC, 409, approved, "2026-07-08", "2026-07-08")

	// Recorded as approved, it takes the place at once.
	o.lena.want(400, "PUT", askPath(o.mei), asked("denied", o.vacation, "2026-07-06", "2026-07-06", `,"previousRequest":"`+approved+`"`))
	o.exec("DELETE FROM time_off_requests WHERE state = 'requested'")
	o.lena.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-07-06", "2026-07-06", `,"previousRequest":"`+approved+`"`))
	equal(t, "given back", o.balance("2026-12-31"), "9.00")

	// On its first day only who may change someone's time off changes it, and nobody reaches
	// a request through someone else.
	last := fmt.Sprint(o.lena.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-06-15", "2026-06-16", "")).at("id"))
	change(o.meiC, 403, last, "2026-06-16", "2026-06-16")
	change(o.lena, 201, last, "2026-06-16", "2026-06-16")
	o.lena.want(400, "PUT", askPath(o.hr), asked("requested", o.vacation, "2026-07-06", "2026-07-06", `,"previousRequest":"`+last+`"`))
}

func statusPath(id string) string { return "/api/v1/time_off/requests/" + id + "/status" }

const (
	yes    = `{"status":"approved"}`
	no     = `{"status":"denied","note":"Too many are away"}`
	cancel = `{"status":"canceled"}`
)

func TestDecide(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	first := o.ask("2026-06-15", "2026-06-16", "")
	o.meiC.want(403, "PUT", statusPath(first), yes)
	o.jonas.want(403, "PUT", statusPath(first), yes)
	o.lena.want(403, "PUT", statusPath(first), yes) // may change it, but it isn't hers to decide
	o.ada.want(403, "PUT", statusPath(first), yes)
	o.anonymous().want(401, "PUT", statusPath(first), yes)
	for _, bad := range []string{`{}`, `{"status":"requested"}`, `{"status":"denied"}`, `{"status":"denied","note":"  "}`, `{"status":"approved","note":5}`} {
		o.rosa.want(400, "PUT", statusPath(first), bad)
	}
	equal(t, "still waiting", o.states(), "requested")
	o.rosa.want(200, "PUT", statusPath(first), `{"status":"approved","note":"Enjoy"}`)
	equal(t, "approved", o.states(), "approved")
	equal(t, "the first day", o.balance("2026-06-15"), "9.00")
	equal(t, "the second day", o.balance("2026-06-16"), "8.00")
	equal(t, "used", o.ada.want(200, "GET", "/api/v1/employees/"+o.mei+"/time_off/calculator?end=2026-12-31", "").at(1, "usedYearToDate"), "2.00")
	o.rosa.want(409, "PUT", statusPath(first), yes)
	o.rosa.want(409, "PUT", statusPath(first), no)
	o.jonas.want(403, "PUT", statusPath(first), yes) // doesn't learn that it is decided
	equal(t, "taken once", o.balance("2026-12-31"), "8.00")

	second := o.ask("2026-07-06", "2026-07-06", "")
	o.rosa.want(200, "PUT", statusPath(second), no)
	equal(t, "denied", o.states(), "approved denied")
	equal(t, "nothing taken", o.balance("2026-12-31"), "8.00")
	o.ask("2026-07-06", "2026-07-06", "") // the day is free again

	// What was recorded waits for nobody.
	recorded := fmt.Sprint(o.lena.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-07-07", "2026-07-07", "")).at("id"))
	o.lena.want(409, "PUT", statusPath(recorded), yes)

	for _, id := range []string{"999", "x"} {
		o.ada.want(404, "PUT", statusPath(id), yes)
		o.rosa.want(403, "PUT", statusPath(id), yes)
	}

	// Two steps.
	o.ada.want(204, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"manager"}]},{"all":false,"approvers":[{"kind":"person","id":`+o.number(o.ada, "jonas@example.com")+`}]}]}`)
	third := o.ask("2026-07-13", "2026-07-13", "")
	o.jonas.want(403, "PUT", statusPath(third), yes)
	o.rosa.want(200, "PUT", statusPath(third), yes)
	equal(t, "not yet", o.balance("2026-07-13"), "7.00")
	o.rosa.want(403, "PUT", statusPath(third), yes)
	o.jonas.want(200, "PUT", statusPath(third), yes)
	equal(t, "now", o.balance("2026-07-13"), "6.00")
}

func TestHardCases(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	policy := func(below string) {
		t.Helper()
		o.ada.want(204, "PUT", "/api/serenehr/1/time-off/policies/"+o.full, `{"name":"Full-time","archived":false,"below":"`+below+`"}`)
	}
	id := o.ask("2026-07-06", "2026-07-16", "") // 8 days
	o.adjust(o.mei, o.vacation, "2026-06-01", "-4")
	o.rosa.want(400, "PUT", statusPath(id), yes)
	equal(t, "still waits", o.states(), "requested")
	policy("1.5")
	o.rosa.want(400, "PUT", statusPath(id), yes)
	policy("2")
	// A holiday and a shorter week that come later change nothing.
	o.holiday("2026-07-08", "Summer Day")
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/workWeek", `{"date":"2026-06-01","hours":"8,8,0,0,0,0,0"}`)
	o.rosa.want(200, "PUT", statusPath(id), yes)
	equal(t, "taken", o.balance("2026-12-31"), "-2.00")
	policy("0")
	equal(t, "stays", o.states(), "approved")
	o.meiC.want(400, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-08-03", "2026-08-03", ""))

	// The policy ends while something waits. It can still be refused or cancelled.
	o.adjust(o.mei, o.vacation, "2026-06-01", "6")
	one, two := o.ask("2026-08-03", "2026-08-03", ""), o.ask("2026-08-04", "2026-08-04", "")
	o.ada.want(204, "DELETE", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/policy", "")
	o.rosa.want(400, "PUT", statusPath(one), yes)
	o.rosa.want(200, "PUT", statusPath(one), no)
	o.meiC.want(200, "PUT", statusPath(two), cancel)
	equal(t, "ended", o.states(), "approved denied canceled")

	// Hours, on days of different length and across the year's end.
	hours := fmt.Sprint(o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.sick, "2026-12-28", "2027-01-05", "")).at("amount", "amount"))
	equal(t, "Monday and Tuesday, twice", hours, "32")
}

func TestCancel(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	waiting := o.ask("2026-07-06", "2026-07-06", "")
	for _, c := range []*client{o.jonas, o.rosa} {
		c.want(403, "PUT", statusPath(waiting), cancel)
	}
	o.meiC.want(200, "PUT", statusPath(waiting), cancel)
	o.meiC.want(409, "PUT", statusPath(waiting), cancel)
	o.rosa.want(409, "PUT", statusPath(waiting), yes)

	approve := func(start, end string) string {
		t.Helper()
		id := o.ask(start, end, "")
		o.rosa.want(200, "PUT", statusPath(id), yes)
		return id
	}
	later := approve("2026-07-06", "2026-07-07")
	equal(t, "taken", o.balance("2026-12-31"), "8.00")
	o.rosa.want(403, "PUT", statusPath(later), cancel)
	o.meiC.want(200, "PUT", statusPath(later), `{"status":"cancelled"}`)
	equal(t, "given back", o.balance("2026-12-31"), "10.00")
	entries := o.meiC.want(200, "GET", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/entries", "").at("entries").([]any)
	equal(t, "entries for both ways", len(entries), 5)

	// Until the day before for the person, and always for whoever may change it.
	now := approve("2026-07-06", "2026-07-07")
	still := o.ask("2026-07-08", "2026-07-08", "")
	o.now.set(t, "2026-07-08T12:00:00Z")
	o.meiC.want(403, "PUT", statusPath(now), cancel)
	o.lena.want(200, "PUT", statusPath(now), cancel)
	equal(t, "given back too", o.balance("2026-12-31"), "10.00")
	o.meiC.want(200, "PUT", statusPath(still), cancel)
}

func TestReplaceApproved(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	change := func(id, start, end string) string {
		t.Helper()
		return o.ask(start, end, `,"previousRequest":"`+id+`"`)
	}
	first := o.ask("2026-07-06", "2026-07-16", "") // 8 days
	o.rosa.want(200, "PUT", statusPath(first), yes)
	second := change(first, "2026-07-07", "2026-07-20")
	equal(t, "until then", o.balance("2026-12-31"), "2.00")
	o.rosa.want(200, "PUT", statusPath(second), yes)
	equal(t, "states", o.states(), "superceded approved")
	equal(t, "one of them counts", o.balance("2026-12-31"), "2.00")
	equal(t, "and not the first day", o.balance("2026-07-06"), "10.00")

	// Refused, the old one stands.
	third := change(second, "2026-08-03", "2026-08-03")
	o.rosa.want(200, "PUT", statusPath(third), no)
	equal(t, "as before", o.balance("2026-12-31"), "2.00")

	// The old one is cancelled while its change waits: nothing is given back twice.
	fourth := change(second, "2026-08-03", "2026-08-04")
	o.meiC.want(200, "PUT", statusPath(second), cancel)
	equal(t, "all back", o.balance("2026-12-31"), "10.00")
	o.rosa.want(200, "PUT", statusPath(fourth), yes)
	equal(t, "two taken", o.balance("2026-12-31"), "8.00")
	equal(t, "states", o.states(), "superceded canceled denied approved")
}

// atOnce sends two changes at the same moment.
func atOnce(a, b func() int) (int, int) {
	var both sync.WaitGroup
	var x, y int
	both.Go(func() { x = a() })
	both.Go(func() { y = b() })
	both.Wait()
	return x, y
}

func TestCancelWhileApproving(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	for range 20 {
		id := o.ask("2026-07-06", "2026-07-07", "")
		approved, cancelled := atOnce(
			func() int { return o.rosa.status("PUT", statusPath(id), yes) },
			func() int { return o.meiC.status("PUT", statusPath(id), cancel) })
		// Approved time can be cancelled too, so cancelling always works in the end.
		equal(t, "cancelled", cancelled, 200)
		if approved != 200 && approved != 409 {
			t.Errorf("approving = %d", approved)
		}
		equal(t, "balance", o.balance("2026-12-31"), "10.00")
	}
	equal(t, "states", strings.Trim(o.states(), "canceled "), "")
}

func TestApproveTwoAtOnce(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	one, two := o.ask("2026-07-06", "2026-07-07", ""), o.ask("2026-07-13", "2026-07-14", "")
	o.adjust(o.mei, o.vacation, "2026-01-01", "-7")
	a, b := atOnce(func() int { return o.rosa.status("PUT", statusPath(one), yes) }, func() int { return o.rosa.status("PUT", statusPath(two), yes) })
	// With 3 days left only one of them fits.
	equal(t, "one of them", a+b, 200+400)
	equal(t, "one is left", o.balance("2026-12-31"), "1.00")
	// The same one twice.
	o.adjust(o.mei, o.vacation, "2026-01-01", "5")
	three := o.ask("2026-07-20", "2026-07-20", "")
	a, b = atOnce(func() int { return o.rosa.status("PUT", statusPath(three), yes) }, func() int { return o.rosa.status("PUT", statusPath(three), yes) })
	equal(t, "once", a+b, 200+409)
	equal(t, "taken once", o.balance("2026-12-31"), "5.00")
}

func TestHistoryItems(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	path := "/api/v1/employees/" + o.mei + "/time_off/history"
	override := `{"date":"2026-02-01","eventType":"override","timeOffTypeId":` + o.vacation + `,"amount":2.5,"note":"Carried over"}`
	o.lena.want(201, "PUT", path, override)
	equal(t, "adjusted", o.balance("2026-12-31"), "12.50")
	waiting := o.ask("2026-07-06", "2026-07-06", "")
	item := func(id string) string {
		return `{"date":"2026-07-06","eventType":"used","timeOffRequestId":` + id + `}`
	}
	o.lena.want(400, "PUT", path, item(waiting))
	o.rosa.want(200, "PUT", statusPath(waiting), yes)
	o.lena.want(409, "PUT", path, item(waiting))
	o.lena.want(409, "PUT", path, `{"date":"2026-07-06","timeOffRequestId":`+waiting+`}`) // used is the default
	equal(t, "taken once", o.balance("2026-12-31"), "11.50")
	for _, bad := range []string{item("999"), `{"date":"2026-07-06"}`, `{"date":"soon","timeOffRequestId":` + waiting + `}`, `{"date":"2026-07-06","eventType":"other"}`,
		`{"date":"2026-07-06","eventType":"override","amount":1}`, `{"date":"2026-07-06","eventType":"override","timeOffTypeId":` + o.vacation + `}`} {
		o.lena.want(400, "PUT", path, bad)
	}
	for _, c := range []*client{o.jonas, o.rosa, o.meiC} {
		c.want(403, "PUT", path, override)
	}
	o.anonymous().want(401, "PUT", path, override)
}

const (
	requestsPath = "/api/v1/time_off/requests"
	waitingPath  = "/api/serenehr/1/time-off/waiting"
)

func ownRequests(id string) string { return "/api/serenehr/1/employees/" + id + "/time-off/requests" }

// listed are the ids that c gets from BambooHR's list.
func listed(c *client, query string) string {
	c.site.t.Helper()
	ids := []string{}
	for _, one := range c.want(200, "GET", requestsPath+"?"+query, "").body.([]any) {
		ids = append(ids, one.(map[string]any)["id"].(string))
	}
	return strings.Join(ids, " ")
}

func TestRequestLists(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	one := o.ask("2026-07-06", "2026-07-07", `,"notes":[{"from":"employee","note":"By the sea"}]`)
	two := fmt.Sprint(o.meiC.want(201, "PUT", askPath(o.mei), asked("requested", o.sick, "2026-08-03", "2026-08-03", "")).at("id"))
	three := fmt.Sprint(o.lena.want(201, "PUT", askPath(o.hr), asked("requested", o.vacation, "2026-07-06", "2026-07-06", "")).at("id"))
	o.rosa.want(200, "PUT", statusPath(two), no)

	const year = "start=2026-01-01&end=2026-12-31"
	for _, c := range []struct {
		who         *client
		query, want string
	}{
		{o.meiC, year, one + " " + two},
		{o.meiC, "start=2026-07-07&end=2026-07-31", one}, // touches its last day
		{o.meiC, "start=2026-06-01&end=2026-07-06", one}, // and its first
		{o.meiC, "start=2026-07-08&end=2026-08-02", ""},
		{o.meiC, year + "&status=denied", two},
		{o.meiC, year + "&status=denied,requested", one + " " + two},
		{o.meiC, year + "&type=" + o.sick + "," + o.vacation, one + " " + two},
		{o.meiC, year + "&type=" + o.sick, two},
		{o.meiC, year + "&id=" + two, two},
		{o.lena, year, one + " " + two + " " + three},
		{o.lena, year + "&action=myRequests", three},
		{o.lena, year + "&employeeId=" + o.mei, one + " " + two},
		{o.rosa, year, one + " " + two},
		{o.rosa, year + "&action=approve", one},
		{o.meiC, year + "&action=approve", ""},
		{o.ada, year + "&action=approve", three}, // Lena has no manager
		{o.jonas, year, ""},
		{o.jonas, year + "&employeeId=" + o.mei, ""},
		{o.meiC, year + "&employeeId=0", ""},
		{o.meiC, "updatedSince=2020-01-01T00:00:00Z", one + " " + two},
		{o.meiC, "updatedSince=2100-01-01T00:00:00Z", ""},
		{o.meiC, "updatedSince=2100-01-01T00:00:00Z&start=2026-07-01&end=2026-07-31", one}, // either is enough
	} {
		if got := listed(c.who, c.query); got != c.want {
			t.Errorf("%s as %s = %q, want %q", c.query, c.who.who(), got, c.want)
		}
	}
	for _, bad := range []string{"", "start=2026-01-01", "end=2026-01-01", "start=2026-02-01&end=2026-01-01", "start=x&end=2026-01-01", "updatedSince=x", year + "&status=maybe", year + "&action=all", year + "&type=x", year + "&page=2"} {
		o.meiC.want(400, "GET", requestsPath+"?"+bad, "")
	}
	o.anonymous().want(401, "GET", requestsPath+"?"+year, "")

	shown := o.rosa.want(200, "GET", requestsPath+"?"+year+"&id="+one, "")
	equal(t, "note", shown.at(0, "notes", "employee"), "By the sea")
	equal(t, "ids are text", shown.at(0, "employeeId"), o.mei)
	hidden := o.rosa.want(200, "GET", requestsPath+"?"+year+"&excludeNote=1&id="+one, "")
	equal(t, "no notes", hidden.at(0, "notes"), nil)
	for _, c := range []struct {
		who  *client
		want string
	}{
		{o.meiC, "map[approve:false bypass:false cancel:true deny:false edit:true view:true]"},
		{o.rosa, "map[approve:true bypass:false cancel:false deny:true edit:false view:true]"},
		{o.ada, "map[approve:false bypass:false cancel:true deny:false edit:true view:true]"},
	} {
		equal(t, "actions of "+c.who.who(), fmt.Sprint(c.who.want(200, "GET", requestsPath+"?"+year+"&id="+one, "").at(0, "actions")), c.want)
	}

	// For the interface: newest first, with who it waits for.
	own := o.meiC.want(200, "GET", ownRequests(o.mei), "")
	equal(t, "newest", own.at("requests", 0, "id"), two)
	equal(t, "answer", own.at("requests", 0, "answer"), "Too many are away")
	equal(t, "waits for", fmt.Sprint(own.at("requests", 1, "waitingFor")), "[Rosa Diaz]")
	equal(t, "total", own.at("requests", 1, "total"), "2")
	equal(t, "days", len(own.at("requests", 1, "days").([]any)), 2)
	equal(t, "can change", own.at("requests", 1, "canChange"), true)
	equal(t, "over", own.at("requests", 0, "canCancel"), false)
	o.jonas.want(403, "GET", ownRequests(o.mei), "")
	o.anonymous().want(401, "GET", ownRequests(o.mei), "")
}

func TestApproverSeesOnlyTheRequest(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.ada.want(204, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"role","id":"`+
		o.role(o.ada, "Office", o.number(o.ada, "jonas@example.com")+","+o.number(o.ada, "rosa@example.com"), "", "")+`"}]}]}`)
	one := o.ask("2026-07-06", "2026-07-07", `,"notes":[{"from":"employee","note":"By the sea"}]`)
	o.ask("2026-08-03", "2026-08-03", "")

	views := func() (n int) {
		t.Helper()
		if err := o.db.QueryRow(t.Context(), "SELECT count(*) FROM log WHERE action = 'view' AND fields = '{timeOff}'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := views()
	count := func(c *client) any {
		t.Helper()
		return c.want(200, "GET", "/api/serenehr/1/approvals/waiting/count", "").at("count")
	}
	equal(t, "count", count(o.jonas), float64(2))
	equal(t, "counting opens nothing", views(), before)
	got := o.jonas.want(200, "GET", waitingPath, "")
	equal(t, "logged", views(), before+1)
	equal(t, "oldest first", got.at("requests", 0, "id"), one)
	for name, want := range map[string]any{"name": "Mei Tanaka", "typeName": "Vacation", "note": "By the sea", "before": "10", "after": "8", "canDecide": true, "canCancel": false, "canChange": false} {
		equal(t, name, got.at("requests", 0, name), want)
	}
	const year = "?start=2026-01-01&end=2026-12-31"
	o.jonas.want(200, "GET", requestsPath+year, "")
	equal(t, "logged too", views(), before+2)
	o.jonas.want(200, "GET", requestsPath+year+"&excludeNote=true", "")
	o.meiC.want(200, "GET", requestsPath+year, "")
	o.meiC.want(200, "GET", ownRequests(o.mei), "")
	equal(t, "without notes, and one's own", views(), before+2)

	// And nothing else.
	o.jonas.want(403, "GET", people+"/"+o.mei+"?fields=firstName,hireDate", "")
	o.jonas.want(403, "GET", "/api/serenehr/1/employees/"+o.mei+"/time-off", "")
	o.jonas.want(403, "GET", ownRequests(o.mei), "")

	// Once someone else decides it is gone. What Jonas decides stays readable.
	o.rosa.want(200, "PUT", statusPath(one), yes)
	equal(t, "gone", count(o.jonas), float64(1))
	equal(t, "not in the list", strings.Contains(listed(o.jonas, year[1:]), one), false)
	last := o.jonas.want(200, "GET", waitingPath, "").at("requests", 0, "id").(string)
	o.jonas.want(200, "PUT", statusPath(last), no)
	equal(t, "nothing waits", count(o.jonas), float64(0))
	equal(t, "still readable", listed(o.jonas, year[1:]), last)

	// A new manager sees what waits, and the old one doesn't anymore.
	o.ada.want(204, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"manager"}]}]}`)
	o.ask("2026-09-07", "2026-09-07", "")
	equal(t, "Rosa", count(o.rosa), float64(1))
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/jobInfo", `{"date":"2026-06-01","reportsTo":"`+o.other+`"}`)
	equal(t, "not Rosa", count(o.rosa), float64(0))
	equal(t, "but Jonas", count(o.jonas), float64(1))
	o.anonymous().want(401, "GET", waitingPath, "")
	o.anonymous().want(401, "GET", "/api/serenehr/1/approvals/waiting/count", "")
}

func TestManyRequests(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.ask("2026-07-06", "2026-07-06", "")
	o.exec(`WITH a AS (INSERT INTO approvals (kind, employee_id, asked_by, steps) SELECT kind, employee_id, asked_by, steps FROM approvals, generate_series(1, 100) RETURNING id)
		INSERT INTO time_off_requests (employee_id, type_id, approval_id, state, starts, ends) SELECT $1::text::bigint, $2::text::bigint, id, 'requested', '2026-07-07', '2026-07-07' FROM a`, o.mei, o.vacation)
	for path, c := range map[string]*client{ownRequests(o.mei): o.meiC, waitingPath: o.rosa} {
		first, second := c.want(200, "GET", path, ""), c.want(200, "GET", path+"?page=2", "")
		equal(t, "a page", len(first.at("requests").([]any)), 100)
		equal(t, "more", first.at("hasMore"), true)
		equal(t, "the rest", len(second.at("requests").([]any)), 1)
		equal(t, "no more", second.at("hasMore"), false)
		equal(t, "after the end", len(c.want(200, "GET", path+"?page=3", "").at("requests").([]any)), 0)
		c.want(400, "GET", path+"?page=0", "")
	}
	equal(t, "all of them", o.rosa.want(200, "GET", waitingPath, "").at("count"), float64(101))
}

// Someone who starts to send an answer and never finishes must not keep others from the employee.
func TestSlowBodyLocksNothing(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := o.ask("2026-07-06", "2026-07-06", "")
	at, _ := url.Parse(o.url)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", at.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	cookie := o.meiC.http.Jar.Cookies(at)[0]
	// The server says 100 when it starts to read the body, so nothing here depends on time.
	_, _ = fmt.Fprintf(conn, "PUT %s HTTP/1.1\r\nHost: %s\r\nCookie: %s=%s\r\nContent-Type: application/json\r\nContent-Length: 100\r\nExpect: 100-continue\r\n\r\n", statusPath(id), at.Host, cookie.Name, cookie.Value)
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(line, "100") {
		t.Fatalf("%q, %v", line, err)
	}
	if _, err := o.db.Exec(t.Context(), "SELECT FROM employees WHERE id = $1::text::bigint FOR UPDATE NOWAIT", o.mei); err != nil {
		t.Errorf("the employee is locked: %v", err)
	}
}

func TestMovedTimeCountsOnce(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	// 6 of 10 days are approved, and a change waits to move them to later.
	first := o.ask("2026-07-06", "2026-07-14", "")
	o.rosa.want(200, "PUT", statusPath(first), yes)
	o.ask("2026-08-03", "2026-08-11", `,"previousRequest":"`+first+`"`)
	preview := func(day string) string {
		t.Helper()
		got := o.meiC.want(200, "POST", previewPath(o.mei), fmt.Sprintf(`{"typeId":%q,"start":%q,"end":%q}`, o.vacation, day, day))
		return fmt.Sprint(got.at("before"), " ", got.at("after"), " ", got.at("problem"))
	}
	equal(t, "after both", preview("2026-09-01"), "4 3 <nil>")
	equal(t, "between them", preview("2026-07-20"), "4 3 <nil>")
	o.ask("2026-09-01", "2026-09-07", "") // 4 days, Tuesday to Monday
	o.meiC.want(400, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-09-14", "2026-09-14", ""))

	// To earlier: until the old days come, the new ones are missing.
	p := newOffice(t)
	first = p.ask("2026-08-03", "2026-08-11", "")
	p.rosa.want(200, "PUT", statusPath(first), yes)
	p.ask("2026-07-06", "2026-07-14", `,"previousRequest":"`+first+`"`)
	p.adjust(p.mei, p.vacation, "2026-01-01", "-4")
	p.adjust(p.mei, p.vacation, "2026-08-01", "4")
	p.meiC.want(400, "PUT", askPath(p.mei), asked("requested", p.vacation, "2026-06-22", "2026-06-22", ""))
	p.ask("2026-09-01", "2026-09-01", "")

	// To another category: the old days still count in the first until that is approved.
	q := newOffice(t)
	first = q.ask("2026-07-06", "2026-07-14", "")
	q.rosa.want(200, "PUT", statusPath(first), yes)
	q.meiC.want(201, "PUT", askPath(q.mei), asked("requested", q.sick, "2026-07-06", "2026-07-14", `,"previousRequest":"`+first+`"`))
	q.meiC.want(400, "PUT", askPath(q.mei), asked("requested", q.vacation, "2026-09-01", "2026-09-08", ""))
	q.ask("2026-09-01", "2026-09-07", "")
}

func TestImportedRequest(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	if _, err := o.db.Exec(t.Context(), `WITH q AS (INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends, imported) VALUES ($1::text::bigint, $2::text::bigint, 'approved', '2026-02-02', '2026-02-03', true) RETURNING id)
		INSERT INTO time_off_request_days (request_id, day, amount, covered, comes_back) SELECT q.id, d::date, 1, true, true FROM q, unnest('{2026-02-02,2026-02-03}'::text[]) d`, o.mei, o.vacation); err != nil {
		t.Fatal(err)
	}
	if _, err := o.db.Exec(t.Context(), `INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount) SELECT $1::text::bigint, $2::text::bigint, d::date, 'opening', -1 FROM unnest('{2026-03-01,2026-04-01}'::text[]) d`, o.mei, o.vacation); err != nil {
		t.Fatal(err)
	}
	list := o.meiC.want(200, "GET", ownRequests(o.mei), "")
	equal(t, "imported", list.at("requests", 0, "imported"), true)
	equal(t, "balance", o.balance("2026-06-15"), "8.00")
	o.lena.want(200, "PUT", statusPath(list.at("requests", 0, "id").(string)), `{"status":"canceled"}`)
	equal(t, "balance after", o.balance("2026-06-15"), "10.00")
	var kinds []string
	for _, e := range o.lena.want(200, "GET", "/api/serenehr/1/employees/"+o.mei+"/time-off/"+o.vacation+"/entries", "").at("entries").([]any) {
		kinds = append(kinds, fmt.Sprint(e.(map[string]any)["kind"], " ", e.(map[string]any)["amount"]))
	}
	equal(t, "entries", strings.Join(kinds, ", "), "returned 2, matched -1, opening -1, adjustment 10")
}
