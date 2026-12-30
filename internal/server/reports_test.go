package server

import (
	"fmt"
	"strings"
	"testing"
)

const reportsPath = "/api/serenehr/1/reports"

// staff is a crew on 2026-06-15, all hired on 2020-01-01: Rosa leads Mei and Omar, Mei leads
// Noa, and Lena leads Ben. Lena is HR, Rosa and Mei are only managers, and Jonas has nobody.
func newStaff(t *testing.T) *crew {
	t.Helper()
	o := newCrew(t)
	o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'lena@example.com'")
	return o
}

// ends says that someone doesn't work here from a day on.
func (o *office) ends(id, day, more string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"`+day+`","employmentStatus":"Terminated"`+more+`}`)
}

func (o *office) returns(id, day string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"`+day+`","employmentStatus":"Full-Time"}`)
}

// heads is a headcount: the total, those left out, and the groups.
func heads(c *client, query string) string {
	c.site.t.Helper()
	got := c.want(200, "GET", reportsPath+"/headcount?"+query, "")
	text := fmt.Sprintf("%v-%v", got.at("total"), got.at("leftOut"))
	for _, g := range got.at("groups").([]any) {
		g := g.(map[string]any)
		text += fmt.Sprintf(" %v:%v", g["name"], g["count"])
	}
	return text
}

func TestHeadcount(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	equal(t, "everyone", heads(o.ada, ""), "7-0")
	equal(t, "HR", heads(o.lena, ""), "7-0")
	equal(t, "Rosa and those below her", heads(o.rosa, ""), "4-0")
	equal(t, "Mei and Noa", heads(o.meiC, ""), "2-0")
	for _, path := range []string{"/headcount", "/joiners?from=2020-01-01&to=2020-02-01", "/leavers?from=2020-01-01&to=2020-02-01"} {
		o.jonas.want(403, "GET", reportsPath+path, "")
		o.anonymous().want(401, "GET", reportsPath+path, "")
	}
	equal(t, "Rosa's own access", o.rosa.want(200, "GET", "/api/serenehr/1/access", "").at("reports"), true)
	equal(t, "Jonas's own access", o.jonas.want(200, "GET", "/api/serenehr/1/access", "").at("reports"), false)

	// Mei came to the workshop in 2021, and Omar goes there today.
	equal(t, "departments", heads(o.ada, "by=department"), "7-0 <nil>:5 Workshop:2")
	equal(t, "before Mei came to it", heads(o.ada, "by=department&day=2020-12-31"), "7-0 <nil>:6 Workshop:1")
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/jobInfo", `{"date":"2026-06-15","department":"Shop","reportsTo":"`+o.boss+`"}`)
	equal(t, "from today", heads(o.ada, "by=department"), "7-0 <nil>:4 Workshop:2 Shop:1")
	equal(t, "yesterday", heads(o.ada, "by=department&day=2026-06-14"), "7-0 <nil>:5 Workshop:2")

	// Ben left, Noa left and came back, and Zoe starts soon.
	o.ends(o.ben, "2026-05-10", "")
	o.ends(o.noa, "2025-07-10", "")
	o.returns(o.noa, "2025-10-01")
	o.hire(o.ada, "Zoe", "Lund", `,"hireDate":"2026-07-01"`)
	equal(t, "today", heads(o.ada, "by=employmentHistoryStatus"), "6-0 <nil>:5 Full-Time:1")
	equal(t, "Ben's last day", heads(o.ada, "day=2026-05-09"), "7-0")
	equal(t, "the day he left", heads(o.ada, "day=2026-05-10"), "6-0")
	equal(t, "before anyone", heads(o.ada, "day=2019-12-31"), "0-0")
	equal(t, "only Mei and Noa", heads(o.meiC, "day=2025-08-01"), "1-0")
	var months []string
	for _, m := range o.ada.want(200, "GET", reportsPath+"/headcount?day=2026-06-15", "").at("months").([]any) {
		m := m.(map[string]any)
		months = append(months, fmt.Sprintf("%v:%v", m["day"], m["count"]))
	}
	equal(t, "months", strings.Join(months, " "), "2026-05-31:6 2026-04-30:7 2026-03-31:7 2026-02-28:7 2026-01-31:7 2025-12-31:7 2025-11-30:7 2025-10-31:7 2025-09-30:6 2025-08-31:6 2025-07-31:6 2025-06-30:7")

	// Omar sees everyone's status and hire date, and departments only of those in his own.
	number := o.number(o.ada, "omar@example.com")
	o.role(o.ada, "Counts", number, "", `{"scope":"everyone","field":"hireDate","level":"view"},{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}`)
	equal(t, "counts", heads(o.omarC, ""), "6-0")
	equal(t, "without the departments of others", heads(o.omarC, "by=department"), "1-5 Shop:1")
	// Someone without a day of hire that he may see isn't counted.
	id := o.role(o.ada, "Cities", o.number(o.ada, "jonas@example.com"), "", `{"scope":"everyone","field":"city","level":"view"}`)
	equal(t, "nothing to count but himself", heads(o.jonas, ""), "1-7")
	o.ada.want(204, "DELETE", roles+"/"+id, "")
	o.jonas.want(403, "GET", reportsPath+"/headcount", "")

	for _, query := range []string{"day=2026-06-16", "day=yesterday", "by=payRate", "by=status", "x=1"} {
		o.ada.want(400, "GET", reportsPath+"/headcount?"+query, "")
	}
}

// moves tells who joined or left.
func moves(c *client, what, query string) string {
	c.site.t.Helper()
	got := c.want(200, "GET", reportsPath+"/"+what+"?"+query, "")
	text := fmt.Sprintf("%v-%v", got.at("count"), got.at("leftOut"))
	for _, p := range got.at("people").([]any) {
		p := p.(map[string]any)
		text += fmt.Sprintf("; %v %v", p["name"], p["day"])
		if p["type"] != nil || p["reason"] != nil {
			text += fmt.Sprintf(" %v %v", p["type"], p["reason"])
		}
	}
	return text
}

func TestJoinersAndLeavers(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	o.options(o.ada, "terminationReason", "Moved away")
	o.ends(o.noa, "2025-07-10", `,"terminationType":"Voluntary","terminationReason":"Moved away"`)
	o.returns(o.noa, "2025-10-01")
	o.ends(o.ben, "2026-08-01", `,"terminationType":"Involuntary"`)
	zoe := o.hire(o.ada, "Zoe", "Lund", `,"hireDate":"2026-07-01"`)
	const year = "from=2025-07-01&to=2026-08-31"
	equal(t, "joined", moves(o.ada, "joiners", year), "2-0; Zoe Lund 2026-07-01; Noa Adler 2025-10-01")
	equal(t, "left", moves(o.ada, "leavers", year), "2-0; Ben Adler 2026-08-01 Involuntary <nil>; Noa Adler 2025-07-10 Voluntary Moved away")
	equal(t, "HR", moves(o.lena, "leavers", year), "2-0; Ben Adler 2026-08-01 Involuntary <nil>; Noa Adler 2025-07-10 Voluntary Moved away")
	equal(t, "a manager, without the reason", moves(o.meiC, "leavers", year), "1-0; Noa Adler 2025-07-10")
	equal(t, "a manager's joiners", moves(o.meiC, "joiners", year), "1-0; Noa Adler 2025-10-01")
	equal(t, "the first day counts, and the last", moves(o.ada, "leavers", "from=2025-07-10&to=2025-07-10"), "1-0; Noa Adler 2025-07-10 Voluntary Moved away")

	// Omar may see who leaves, but not what is planned, and hire dates only of some.
	o.role(o.ada, "Statuses", o.number(o.ada, "omar@example.com"), "", `{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}`)
	equal(t, "nothing planned", moves(o.omarC, "leavers", year), "1-0; <nil> 2025-07-10")
	equal(t, "hidden days of hire", moves(o.omarC, "joiners", "from=2020-01-01&to=2020-01-01"), "1-7; Omar Adler 2020-01-01")
	o.ada.want(200, "GET", people+"/"+zoe, "")

	for _, query := range []string{"", "from=2026-01-01", "from=2026-02-01&to=2026-01-01", "from=2020-01-01&to=2025-01-02", "from=x&to=2025-01-02", year + "&page=0"} {
		o.ada.want(400, "GET", reportsPath+"/joiners?"+query, "")
		o.ada.want(400, "GET", reportsPath+"/leavers?"+query, "")
	}
	o.ada.want(200, "GET", reportsPath+"/joiners?from=2020-01-01&to=2025-01-01", "")

	o.exec("INSERT INTO employees (first_name, last_name, hire_date) SELECT 'P' || n, 'Many', '2024-03-01' FROM generate_series(1, 130) n")
	first := o.ada.want(200, "GET", reportsPath+"/joiners?from=2024-03-01&to=2024-03-01", "")
	equal(t, "first page", fmt.Sprint(len(first.at("people").([]any)), first.at("count"), first.at("hasMore")), "100 130 true")
	second := o.ada.want(200, "GET", reportsPath+"/joiners?from=2024-03-01&to=2024-03-01&page=2", "")
	equal(t, "second page", fmt.Sprint(len(second.at("people").([]any)), second.at("hasMore")), "30 false")
}
