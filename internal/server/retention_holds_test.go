package server

import (
	"fmt"
	"strings"
	"testing"
)

const holdsPath = recordsPath + "/holds"

// holds puts some people on hold, or everybody without any, and returns the hold's address.
func holds(ada *client, ids ...string) string {
	ada.site.t.Helper()
	body := `{"name":"A claim","reason":"A secret reason","everybody":true}`
	if len(ids) > 0 {
		body = fmt.Sprintf(`{"name":"A claim","reason":"A secret reason","people":["%s"]}`, strings.Join(ids, `","`))
	}
	return holdsPath + "/" + ada.want(201, "POST", holdsPath, body).at("id").(string)
}

func TestHold(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	left := func(name string) string {
		id := a.hire(ada, name, "Example", `,"hireDate":"2010-01-01"`)
		a.leaves(id, "2015-01-01")
		return id
	}
	dana, ivo, noor := left("Dana"), left("Ivo"), left("Noor")
	equal(t, "before", a.list(), "Dana Example, Ivo Example, Noor Example")
	for what, body := range map[string]string{
		"no name":       `{"name":" ","everybody":true}`,
		"nobody":        `{"name":"A claim","people":[]}`,
		"both":          `{"name":"A claim","everybody":true,"people":["` + dana + `"]}`,
		"not a person":  `{"name":"A claim","people":["999999"]}`,
		"not an id":     `{"name":"A claim","people":["x"]}`,
		"a long name":   `{"name":"` + strings.Repeat("x", 201) + `","everybody":true}`,
		"a long reason": `{"name":"x","reason":"` + strings.Repeat("x", 5001) + `","everybody":true}`,
	} {
		t.Run(what, func(t *testing.T) { ada.want(400, "POST", holdsPath, body) })
	}
	one := holds(ada, dana)
	equal(t, "one", a.list(), "Ivo Example, Noor Example")
	equal(t, "said", ada.want(200, "GET", recordsPath+"/people/"+dana, "").at("held"), true)
	both := holds(ada, dana, ivo)
	equal(t, "several", a.list(), "Noor Example")
	equal(t, "counted", ada.want(200, "GET", recordsPath, "").at("held"), 2.0)
	ada.want(204, "POST", one+"/end", "")
	equal(t, "another one is open", a.list(), "Noor Example")
	equal(t, "ended already", conflict(ada, "POST", one+"/end", ""), "changed")
	equal(t, "no change after", conflict(ada, "PATCH", one, `{"name":"x"}`), "changed")
	ada.want(404, "POST", holdsPath+"/999/end", "")
	ada.want(404, "PATCH", holdsPath+"/x", `{}`)

	ada.want(204, "PATCH", both, `{"name":"Another name","add":["`+noor+`","`+ivo+`"]}`)
	equal(t, "one more", a.list(), "")
	ada.want(400, "PATCH", both, `{"add":["999999"]}`)
	got := ada.want(200, "GET", holdsPath, "")
	equal(t, "shown", spaced(got.at("holds", 0, "name"), got.at("holds", 0, "reason"), len(got.at("holds", 0, "people").([]any)), got.at("holds", 0, "endedAt"), got.at("holds", 1, "endedBy") != nil), "Another name A secret reason 3 <nil> true")
	ada.want(204, "POST", both+"/end", "")
	equal(t, "over", a.list(), "Dana Example, Ivo Example, Noor Example")

	all := holds(ada)
	later := left("Later")
	equal(t, "everybody", a.list(), "")
	equal(t, "and who comes later", ada.want(200, "GET", recordsPath+"/people/"+later, "").at("held"), true)
	ada.want(400, "PATCH", all, `{"add":["`+dana+`"]}`)
	equal(t, "the log", a.text("SELECT string_agg(action || ' ' || label || ' ' || cardinality(employees), ', ' ORDER BY id) FROM log WHERE subject = 'holds'"),
		"add A claim 1, add A claim 2, remove A claim 1, change Another name 2, remove Another name 3, add A claim 0")
	equal(t, "no reason in the log", a.text("SELECT count(*)::text FROM log l WHERE l::text LIKE '%secret%'"), "0")
}

// kept tells which tables have earlier versions of somebody, each with how many.
func (s *site) kept(id string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(x, ' ' ORDER BY x), '') FROM (SELECT source || ':' || count(*) x FROM kept_versions WHERE employee_id = $1::text::bigint GROUP BY source) y`, id)
}

func TestHoldKeeps(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	ada, me := o.ada, people+"/"+o.mei
	ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"T-Shirt","type":"text","tab":1,"section":1}`)
	shirt := o.text("SELECT name FROM custom_fields WHERE label = 'T-Shirt'")
	table := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Courses","type":"grid","tab":1,"columns":[{"name":"Course","type":"text"}]}`).at("alias").(string)
	row := func(table string) string {
		t.Helper()
		return ada.want(200, "GET", me+"/tables/"+table, "").at(0, "id").(string)
	}
	ada.want(200, "POST", me+"/tables/"+table, `{"course":"First aid"}`)
	ada.want(200, "POST", me+"/tables/employmentStatus", `{"date":"2020-01-01","employmentStatus":"Full-Time"}`)
	ada.want(200, "POST", me+"/tables/compensation", `{"date":"2020-01-01","rate":"50000 USD","type":"Salary","paidPer":"Year"}`)
	ada.want(200, "POST", me, `{"`+shirt+`":"M","mobilePhone":"555-0100","employeeNumber":"77"}`)
	ada.want(201, "POST", me+"/photo", inJSON(picture(t, 400, 400)))
	goal := o.meiC.want(201, "POST", goalsPath(o.mei), goalBody("A goal", o.mei, threeSteps))
	id := goal.at("goal", "id").(string)
	comment := fmt.Sprint(o.meiC.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"A comment"}`).at("id"))
	comment = o.text("SELECT max(id)::text FROM goal_comments WHERE $1 <> ''", comment)
	o.meiC.want(200, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+o.mei+`,`+o.boss+`]}`)
	off := o.ask("2026-07-06", "2026-07-07", "")
	o.asksFor(`"lastName":"Berg"`, "")
	round := o.workshop("Workshop")
	goes(ada, round, "start")
	self := paperPath(round, o.mei, "self")
	finishes(o.meiC, self)
	equal(t, "nothing without a hold", o.kept(o.mei), "")
	hold := holds(ada, o.mei)

	step := func(what, want string, do func()) {
		t.Helper()
		o.exec("DELETE FROM kept_versions")
		do()
		equal(t, what, o.kept(o.mei), want)
	}
	step("a field", "employees:1", func() { ada.want(200, "POST", me, `{"mobilePhone":"555-0199"}`) })
	equal(t, "what was there", o.text("SELECT was ->> 'mobile_phone' FROM kept_versions"), "555-0100")
	step("the same again", "", func() { ada.want(200, "POST", me, `{"mobilePhone":"555-0199"}`) })
	step("a custom field", "custom_field_values:1", func() { ada.want(200, "POST", me, `{"`+shirt+`":"L"}`) })
	step("an empty custom field", "custom_field_values:1", func() { ada.want(200, "POST", me, `{"`+shirt+`":""}`) })
	for table, source := range map[string]string{"compensation": "pay_rows", "employmentStatus": "status_rows", "workWeek": "week_rows", table: "custom_table_rows"} {
		at, body := me+"/tables/"+table+"/"+row(table), map[string]string{"pay_rows": `{"rate":"60000 USD"}`, "status_rows": `{"comment":"Changed"}`, "week_rows": `{"hours":"8,8,8,0,0,0,0"}`, "custom_table_rows": `{"course":"Another"}`}[source]
		step(source, source+":1", func() { ada.want(200, "POST", at, body) })
		step(source+" goes", source+":1", func() { ada.want(200, "DELETE", at, "") })
	}
	step("a job", "job_rows:1", func() {
		ada.want(200, "DELETE", me+"/tables/jobInfo/"+o.text("SELECT min(id)::text FROM job_rows WHERE employee_id = $1::text::bigint", o.mei), "")
	})
	step("a milestone", "goal_milestones:1 goals:1", func() {
		o.meiC.want(200, "PUT", goalPath(o.mei, id, "/milestones/"+o.text("SELECT min(id)::text FROM goal_milestones")+"/progress"), `{"complete":true}`)
	})
	step("a comment", "goal_comments:1", func() { o.meiC.want(200, "PUT", goalPath(o.mei, id, "/comments/"+comment), `{"text":"Changed"}`) })
	step("sharing", "goal_shares:1", func() {
		o.meiC.want(200, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+o.mei+`]}`)
	})
	step("a goal", "goal_comments:1 goal_milestones:3 goals:1", func() { o.meiC.want(204, "DELETE", goalPath(o.mei, id, ""), "") })
	step("time off", "approvals:1 time_off_requests:1", func() { o.meiC.want(200, "PUT", statusPath(off), `{"status":"canceled"}`) })
	step("a balance only adds", "", func() { o.adjust(o.mei, o.vacation, "2026-06-01", "1") })
	step("a request for changes", "approvals:1", func() { o.meiC.want(200, "PUT", changes+"/"+o.detailsID(), `{"status":"cancelled"}`) })
	step("another photo", "photos:1", func() { ada.want(201, "POST", me+"/photo", inJSON(picture(t, 200, 200))) })
	step("no photo", "photos:1", func() { ada.want(204, "DELETE", "/api/serenehr/1/employees/"+o.mei+"/photo", "") })
	step("a final review", "review_papers:1", func() { o.meiC.want(200, "POST", self+"/take-back", atVersion(o.meiC, self)) })
	equal(t, "its answers", o.text("SELECT was -> 'answers' -> 0 ->> 'text' FROM kept_versions"), "Written by "+o.meiC.who())
	step("a draft", "", func() {
		o.meiC.want(200, "PATCH", self, saving(o.meiC, self, answers(answered(questionID(o.meiC, self, 0), "Another"))))
	})
	step("accrued time off", "", func() {
		o.exec("INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, from_day, to_day) VALUES ($1::text::bigint, $2::text::bigint, '2026-01-31', 'accrued', 1, '2026-01-01', '2026-01-31')", o.mei, o.vacation)
		o.exec("DELETE FROM time_off_entries WHERE kind = 'accrued'")
	})
	step("an import", "employees:1", func() {
		imported(ada, "Employee #,Mobile phone\n77,555-0155\n", nil, "0+ 1~ 0= 0-; 2 Mei Tanaka changed mobilePhone:555-0199>555-0155")
	})
	step("somebody else", "", func() { ada.want(200, "POST", people+"/"+o.ben, `{"mobilePhone":"555-0198"}`) })

	step("two more", "employees:2", func() {
		ada.want(200, "POST", me, `{"mobilePhone":"555-0001"}`)
		ada.want(200, "POST", me, `{"mobilePhone":"555-0002"}`)
	})
	versions := recordsPath + "/people/" + o.mei + "/versions"
	got := ada.want(200, "GET", versions, "")
	equal(t, "newest first", spaced(got.at("versions", 0, "was", "mobile_phone"), got.at("versions", 0, "source"), got.at("versions", 0, "by"), got.at("more")), "555-0001 employees Ada Bello false")
	equal(t, "before", len(ada.want(200, "GET", versions+"?before="+got.at("versions", 0, "id").(string), "").at("versions").([]any)), 1)
	equal(t, "a file", len(ada.want(200, "GET", versions+"?format=json", "").at("versions").([]any)), 2)
	equal(t, "reading is logged", o.text("SELECT count(*)::text FROM log WHERE action = 'view' AND subject = 'records'"), "3")
	ada.want(400, "GET", versions+"?before=x", "")
	ada.want(404, "GET", recordsPath+"/people/999999/versions", "")

	second := holds(ada)
	ada.want(204, "POST", hold+"/end", "")
	equal(t, "covered by another", o.kept(o.mei), "employees:2")
	ada.want(204, "POST", second+"/end", "")
	equal(t, "gone with the last hold", o.kept(o.mei), "")
}

func TestHoldFiles(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	dana := a.hire(ada, "Dana", "Example", "")
	general, tax := categoryIDBySlug(t, ada, "general"), categoryIDBySlug(t, ada, "tax")
	up, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+dana+"/files", general, "x.pdf", "", []byte("made up"), 201)
	own, compat := "/api/serenehr/1/employees/"+dana+"/files/"+up.at("id").(string), "/api/v1/employees/"+dana+"/files/"+up.at("id").(string)
	hold := holds(ada, dana)
	for _, path := range []string{own, compat} {
		got := ada.want(409, "DELETE", path, "")
		equal(t, "why", got.at("error", "fields", "reason"), "stays")
		if text := asJSON(got.body); strings.Contains(text, "secret") || strings.Contains(text, "claim") {
			t.Errorf("the answer tells about the hold: %s", text)
		}
	}
	equal(t, "still there", a.text("SELECT count(*)::text FROM employee_files"), "1")
	ada.want(204, "PATCH", own, `{"categoryId":"`+tax+`"}`)
	equal(t, "moved", a.kept(dana), "employee_files:1")
	ada.want(204, "POST", hold+"/end", "")
	ada.want(204, "DELETE", own, "")
}
