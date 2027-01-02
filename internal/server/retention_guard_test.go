package server

import (
	"fmt"
	"strings"
	"testing"
)

// year are rules that ask for a year of everything.
func (a *archive) year() { a.each(12) }

// each are rules with the same number of months for everything except the log.
func (a *archive) each(months int) {
	a.t.Helper()
	all := map[string][2]any{}
	for _, one := range a.adaC.want(200, "GET", recordsPath+"/rules", "").at("periods").([]any) {
		if kind := one.(map[string]any)["kind"].(string); kind != "log" {
			all[kind] = [2]any{months, months}
		}
	}
	a.adaC.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", all))
}

// full is somebody with something of every kind that the ordinary pages can delete, and the
// requests that do it. What says that the person left is the last of them.
func (a *archive) full(name, field, table, kind, policy string) (id string, ways [][3]string) {
	a.t.Helper()
	ada := a.adaC
	id = a.hire(ada, name, "Example", `,"hireDate":"2010-01-01","mobilePhone":"555-0100","city":"Porto","preferredName":"Nick","jobTitle":"`+a.title()+`"`+paid)
	me := people + "/" + id
	ada.want(200, "POST", me, fmt.Sprintf(`{%q:"M"}`, field))
	ada.want(200, "POST", me+"/tables/"+table, `{"course":"First aid"}`)
	ada.want(200, "POST", me+"/tables/workWeek", `{"date":"2010-01-01","hours":"8,8,8,8,8,0,0"}`)
	ada.want(201, "POST", me+"/photo", inJSON(picture(a.t, 300, 300)))
	a.exec("INSERT INTO time_off_assignments (employee_id, type_id, policy_id) VALUES ($1::text::bigint, $2::text::bigint, $3::text::bigint)", id, kind, policy)
	files := "/api/serenehr/1/employees/" + id + "/files"
	up := func() string {
		got, _ := uploadMultipart(a.t, ada, files, categoryIDBySlug(a.t, ada, "tax"), "x.pdf", "", []byte("made up"), 201)
		return got.at("id").(string)
	}
	one, two := up(), up()
	goal := ada.want(201, "POST", goalsPath(id), goalBody("A goal", id, threeSteps)).at("goal", "id").(string)
	ada.want(201, "POST", goalPath(id, goal, "/comments"), `{"text":"A comment"}`)
	comment := a.text("SELECT max(id)::text FROM goal_comments WHERE goal_id = $1::text::bigint", goal)
	step := a.text("SELECT min(id)::text FROM goal_milestones WHERE goal_id = $1::text::bigint", goal)
	row := func(table string) string {
		return a.text("SELECT min(id)::text FROM "+table+" WHERE employee_id = $1::text::bigint", id)
	}
	// A status at the start, so that the last day isn't the only one.
	ada.want(200, "POST", me+"/tables/employmentStatus", `{"date":"2010-01-01","employmentStatus":"Full-Time"}`)
	return id, [][3]string{
		{"DELETE", "/api/v1/employees/" + id + "/files/" + one, ""},
		{"DELETE", files + "/" + two, ""},
		{"PUT", changePath(id, goal), `{"title":"A goal","dueDate":"2026-12-31","milestonesEnabled":true,"deletedMilestoneIds":[` + step + `]}`},
		{"PUT", changePath(id, goal), `{"title":"A goal","dueDate":"2026-12-31","milestonesEnabled":false}`},
		{"DELETE", goalPath(id, goal, "/comments/"+comment), ""},
		{"DELETE", goalPath(id, goal, ""), ""},
		{"DELETE", me + "/tables/compensation/" + row("pay_rows"), ""},
		{"DELETE", me + "/tables/jobInfo/" + row("job_rows"), ""},
		{"DELETE", me + "/tables/workWeek/" + row("week_rows"), ""},
		{"DELETE", me + "/tables/" + table + "/" + row("custom_table_rows"), ""},
		{"DELETE", "/api/serenehr/1/employees/" + id + "/photo", ""},
		{"DELETE", "/api/serenehr/1/employees/" + id + "/time-off/" + kind + "/policy", ""},
		{"POST", me, `{"city":""}`},
		{"POST", me, `{"mobilePhone":null}`},
		{"POST", me, `{"preferredName":""}`},
		{"POST", me, fmt.Sprintf(`{%q:""}`, field)},
		{"DELETE", me + "/tables/employmentStatus/" + row("status_rows"), ""},
	}
}

func TestGuard(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"T-Shirt","type":"text","tab":1,"section":1}`)
	field := a.text("SELECT name FROM custom_fields")
	table := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Courses","type":"grid","tab":1,"columns":[{"name":"Course","type":"text"}]}`).at("alias").(string)
	kind := ada.want(201, "POST", "/api/serenehr/1/time-off/types", `{"name":"Vacation","units":"days"}`).at("id").(string)
	policy := ada.want(201, "POST", "/api/serenehr/1/time-off/types/"+kind+"/policies", `{"name":"Full-time","kind":"manual"}`).at("id").(string)
	// try sends every request and says what came of them, without what was expected.
	try := func(name, left, want string) {
		t.Helper()
		id, ways := a.full(name, field, table, kind, policy)
		if left != "" {
			a.leaves(id, left)
		}
		before := a.mentions(`"employee_id": ` + id + `,`)
		for _, one := range ways {
			status, text := ada.try(one[0], one[1], one[2])
			if want == "" && (status < 200 || status > 299) || want != "" && (status != 409 || !strings.Contains(text, `"reason":"`+want+`"`)) {
				t.Errorf("%s: %s %s %s = %d %s, want %q", name, one[0], one[1], one[2], status, text, want)
			}
		}
		if want != "" {
			equal(t, name+": everything is there", fmt.Sprint(a.mentions(`"employee_id": `+id+`,`)), fmt.Sprint(before))
			// What isn't deleting goes on.
			ada.want(200, "POST", people+"/"+id, `{"city":"Bergen","pronouns":"","homePhone":null}`)
		}
	}
	try("Unruled", "2015-01-01", "rules")
	try("Herebefore", "", "")
	a.year()
	try("Here", "", "")
	try("Yesterday", "2026-06-14", "required")
	try("Almost", "2025-06-16", "required")
	try("Today", "2025-06-15", "")
	try("Over", "2025-06-14", "")

	// What was written after the last day counts from its own day.
	late := a.former("Late")
	ada.want(200, "POST", people+"/"+late+"/tables/compensation", `{"date":"2014-06-01","rate":"60000 USD","type":"Salary","paidPer":"Year"}`)
	pay := people + "/" + late + "/tables/compensation/"
	equal(t, "written now", conflict(ada, "DELETE", pay+a.text("SELECT max(id)::text FROM pay_rows"), ""), "required")
	ada.want(200, "DELETE", pay+a.text("SELECT min(id)::text FROM pay_rows WHERE employee_id = $1::text::bigint", late), "")

	// A file has the longest time of all the categories that it was in.
	ada.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", map[string][2]any{"file:" + categoryIDBySlug(t, ada, "tax"): {1200, 1200}}))
	file := "/api/serenehr/1/employees/" + late + "/files/" + a.text("SELECT id::text FROM employee_files WHERE employee_id = $1::text::bigint", late)
	ada.want(204, "PATCH", file, `{"categoryId":"`+categoryIDBySlug(t, ada, "general")+`"}`)
	equal(t, "moved first", conflict(ada, "DELETE", file, ""), "required")
}

func TestGuardImport(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[2:3]
	s, ada, now := newAccount(t, fake)
	a := &archive{s, now, ada}
	who := person("1", "Only", "Marin", object{"employeeNumber": "1", "status": "Inactive", "hireDate": "2020-01-01", "terminationDate": "2025-06-16"})
	fake.People = []object{who}
	row := status("3", "2020-01-01", "Full-Time")
	row["employeeId"] = "1"
	fake.Rows = map[string][]object{"employmentStatus": {row}}
	next(ada, "1+ 0~ 0= 0-; 1 Only Marin added", "employmentStatus 2020-01-01 added; employmentStatus 2025-06-16 added")
	a.year()
	a.old()
	who["status"] = "Active"
	delete(who, "terminationDate")
	kept := "0+ 0~ 0= 1-; 1 Only Marin leftOut !employmentHistoryStatus:keptHere:2025-06-16"
	next(ada, kept, "")
	next(ada, kept, "")
	equal(t, "still gone", s.value(ada, s.idOf("1"), "status"), "Inactive")
	a.day("2026-06-16")
	next(ada, "0+ 1~ 0= 0-; 1 Only Marin changed", "employmentStatus 2025-06-16 removed employmentHistoryStatus:Terminated>-")
	equal(t, "back", s.value(ada, s.idOf("1"), "status"), "Active")
}

// logged adds entries about somebody, so many months ago.
func (a *archive) logged(months, n int, about string) {
	a.t.Helper()
	a.exec("INSERT INTO log (at, action, subject, employees, fields) SELECT now() - make_interval(months => $1), 'view', '', CASE WHEN $3 = '' THEN '{}' ELSE ARRAY[$3::text::bigint] END, '{payRate}' FROM generate_series(1, $2)", months, n, about)
}

// oldLog sends how many entries of the log are due, as the page does.
func (a *archive) oldLog() string {
	a.t.Helper()
	now := a.adaC.want(200, "GET", recordsPath, "")
	return fmt.Sprintf(`{"seen":%q,"typed":"%v"}`, now.at("logSeen"), now.at("logDue"))
}

func TestLogDelete(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada, path := a.adaC, recordsPath+"/log/delete"
	// The database has its own clock.
	a.day(a.text("SELECT (now() AT TIME ZONE 'UTC')::date::text"))
	dana, ivo := a.hire(ada, "Dana", "Example", ""), a.hire(ada, "Ivo", "Example", "")
	a.link(ada, dana, "mei@example.com")
	refused := func(what string, sql ...string) {
		t.Helper()
		for _, sql := range sql {
			if _, err := a.db.Exec(t.Context(), sql); err == nil || !strings.Contains(err.Error(), "can't be changed") {
				t.Errorf("%s: %s: %v", what, sql, err)
			}
		}
	}
	oldest := "DELETE FROM log WHERE at < now() - interval '83 months'"
	a.logged(85, 3, dana)
	refused("without rules", oldest, "DELETE FROM log", "TRUNCATE log", "UPDATE log SET user_id = NULL")
	equal(t, "without rules", conflict(ada, "POST", path, `{"seen":"x","typed":"3"}`), "rules")
	a.us()
	refused("with rules", "DELETE FROM log", "TRUNCATE log", "UPDATE log SET user_id = NULL", "UPDATE log SET user_id = NULL WHERE at < now() - interval '84 months'")

	a.logged(85, 2, ivo)
	a.exec("INSERT INTO log (at, action, subject, employees, fields) VALUES (now() - interval '84 months' + interval '1 day', 'view', '', '{}', '{young}')")
	a.exec("INSERT INTO log (at, action, subject, employees, fields, user_id) SELECT now() - interval '85 months', 'view', '', '{}', '{by}', id FROM users WHERE email = 'mei@example.com'")
	a.exec("INSERT INTO log (at, action, subject, employees, fields, account) SELECT now() - interval '85 months', 'change', 'users', '{}', '{of}', id FROM users WHERE email = 'mei@example.com'")
	a.exec("INSERT INTO erased (employee_id, kinds, whole, action, at, reason) VALUES (999, '{pay}', false, 'delete', now() - interval '85 months', 'Old'), (999, '{pay}', false, 'delete', now() - interval '83 months', 'Young')")
	refused("a day too young", "DELETE FROM log WHERE fields = '{young}'")
	equal(t, "all", ada.want(200, "GET", recordsPath, "").at("logDue"), 7.0)
	body := a.oldLog()

	hold := holds(ada, dana)
	refused("on hold", "DELETE FROM log WHERE employees = ARRAY["+dana+"]::bigint[]", "DELETE FROM log WHERE fields = '{by}'", "DELETE FROM log WHERE fields = '{of}'")
	equal(t, "without those on hold", ada.want(200, "GET", recordsPath, "").at("logDue"), 2.0)
	equal(t, "another number than before", conflict(ada, "POST", path, body), "changed")
	all := holds(ada)
	equal(t, "everybody on hold", ada.want(200, "GET", recordsPath, "").at("logDue"), 0.0)
	equal(t, "nothing to do", conflict(ada, "POST", path, a.oldLog()), "changed")
	ada.want(204, "POST", all+"/end", "")
	ada.want(400, "POST", path, strings.Replace(a.oldLog(), `"2"`, `"3"`, 1))
	equal(t, "deleted", ada.want(200, "POST", path, a.oldLog()).at("deleted"), 2.0)
	equal(t, "what is left", a.text("SELECT count(*)::text FROM log WHERE at < now() - interval '84 months'"), "5")
	equal(t, "one entry", a.text("SELECT action || ' ' || subject || ' ' || label || ' ' || fields::text || ' ' || (user_id IS NOT NULL) FROM log ORDER BY id DESC LIMIT 1"), "remove records 2 {log} true")
	equal(t, "reasons", a.text("SELECT string_agg(reason, ',' ORDER BY id) FROM erased"), ",Young")
	ada.want(204, "POST", hold+"/end", "")

	// A hold that starts between two batches.
	a.logged(85, 10_000, ivo)
	a.exec(`CREATE FUNCTION meanwhile() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO holds (name, everybody) VALUES ('Meanwhile', true); RETURN NULL; END $$`)
	a.exec("CREATE TRIGGER meanwhile AFTER DELETE ON log FOR EACH STATEMENT EXECUTE FUNCTION meanwhile()")
	equal(t, "two batches", ada.want(200, "GET", recordsPath, "").at("logDue"), 10_005.0)
	equal(t, "only the first", ada.want(200, "POST", path, a.oldLog()).at("deleted"), 10_000.0)
	equal(t, "the entry says so", a.text("SELECT label FROM log ORDER BY id DESC LIMIT 1"), "10000")
	equal(t, "the rest is there", a.text("SELECT count(*)::text FROM log WHERE at < now() - interval '84 months'"), "5")
}
