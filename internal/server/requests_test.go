package server

import (
	"fmt"
	"net/http"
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
	equal(t, "Rosa", made.at("approvers", 0, "displayName"), "Rosa Diaz")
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
			req, _ := http.NewRequestWithContext(t.Context(), "PUT", o.url+askPath(o.mei), strings.NewReader(asked("requested", o.vacation, days[0], days[1], `,"amount":6`)))
			res, err := o.meiC.http.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			got[i] = res.StatusCode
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
	equal(t, "for Mei", o.lena.want(201, "PUT", askPath(o.mei), asked("requested", o.vacation, "2026-07-20", "2026-07-20", "")).at("approvers", 0, "displayName"), "Rosa Diaz")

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
