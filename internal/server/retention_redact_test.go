package server

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/retention"
)

// scrubbing is an archive whose server only removes names.
func scrubbing(t *testing.T) *archive {
	t.Helper()
	a := newArchiveWith(t, retention.Settings{Action: retention.Redact})
	a.us()
	return a
}

// restarts starts the server again with other settings, for the same company.
func (a *archive) restarts(with retention.Settings, accounts ...http.RoundTripper) {
	a.t.Helper()
	config := Config{App: fstest.MapFS{}, DB: a.db, Company: &company.Company{Now: func() time.Time { return *a.clock.at.Load() }}, Retention: with}
	if len(accounts) > 0 {
		config.BambooHR = accounts[0]
	}
	handler, err := New(config)
	if err != nil {
		a.t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	a.t.Cleanup(srv.Close)
	a.url = srv.URL
}

// stays says which kinds keep facts.
func (a *archive) stays(id string) string {
	a.t.Helper()
	all := []string{}
	for _, k := range a.adaC.want(200, "GET", recordsPath+"/people/"+id, "").at("kinds").([]any) {
		if k := k.(map[string]any); k["kept"] == true {
			all = append(all, k["kind"].(string))
		}
	}
	return strings.Join(all, " ")
}

// noted is a former employee with notes on everything that stays.
func (a *archive) noted(name string) string {
	a.t.Helper()
	id := a.former(name)
	kind := a.text("SELECT coalesce((SELECT id::text FROM time_off_types WHERE name = 'Vacation'), '')")
	if kind == "" {
		kind = a.adaC.want(201, "POST", "/api/serenehr/1/time-off/types", `{"name":"Vacation","units":"days"}`).at("id").(string)
	}
	for _, sql := range []string{
		"UPDATE pay_rows SET comment = 'A comment' WHERE employee_id = $1::text::bigint",
		"UPDATE status_rows SET comment = 'A comment' WHERE employee_id = $1::text::bigint",
		"INSERT INTO approvals (kind, employee_id, steps, state, created_at) VALUES ('timeOff', $1::text::bigint, '[{\"all\":false,\"approvers\":[{\"kind\":\"manager\",\"id\":\"\"}]}]', 'approved', '2014-01-01')",
		"INSERT INTO approval_decisions (approval_id, step, slots, approved, note) SELECT id, 0, '{0}', true, 'A note' FROM approvals WHERE employee_id = $1::text::bigint",
		"INSERT INTO time_off_requests (employee_id, type_id, approval_id, state, starts, ends, created_at) SELECT employee_id, " + kind + ", id, 'approved', '2014-06-02', '2014-06-02', '2014-01-01' FROM approvals WHERE employee_id = $1::text::bigint",
		"INSERT INTO time_off_request_days (request_id, day, amount) SELECT id, '2014-06-02', 1 FROM time_off_requests WHERE employee_id = $1::text::bigint",
		"INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_at) VALUES ($1::text::bigint, " + kind + ", '2014-06-02', 'used', -1, '2014-01-01')",
	} {
		a.exec(sql, id)
	}
	return id
}

func TestRedact(t *testing.T) {
	t.Parallel()
	a := scrubbing(t)
	ada := a.adaC
	tax := "file:" + categoryIDBySlug(t, ada, "tax")
	dana, half := a.noted("Dana"), a.noted("Half")
	everything := "job pay timeOff reviews " + tax + " voluntary profile"
	equal(t, "what there is", a.all(dana), everything)
	equal(t, "what stays", a.stays(dana), "job pay timeOff profile")
	left := strings.Fields(everything)
	for _, kind := range []string{"timeOff", "voluntary", "reviews", "pay", tax, "job"} {
		a.erases(dana, kind, "")
		left = slices.DeleteFunc(left, func(k string) bool { return k == kind })
		equal(t, "after "+kind, a.all(dana), strings.Join(left, " "))
	}
	equal(t, "what is due", a.dueOf(dana), "profile")
	equal(t, "the facts", a.text(`SELECT concat_ws(' ', (SELECT count(*) FROM job_rows WHERE employee_id = e.id), (SELECT count(*) FROM pay_rows WHERE employee_id = e.id AND comment IS NULL AND rate = 52000), (SELECT count(*) FROM time_off_requests WHERE employee_id = e.id),
		(SELECT count(*) FROM time_off_request_days JOIN time_off_requests q ON q.id = request_id WHERE employee_id = e.id), (SELECT count(*) FROM time_off_entries WHERE employee_id = e.id),
		(SELECT count(*) FROM approval_decisions d JOIN approvals a ON a.id = d.approval_id WHERE a.employee_id = e.id AND d.note = ''), e.birth_date, e.mobile_phone, e.hire_date) FROM employees e WHERE id = $1::text::bigint`, dana), "1 1 1 1 1 1 2010-01-01")
	a.erases(dana, "profile", "")
	got := ada.want(200, "GET", people+"/"+dana+"?fields=firstName,lastName,displayName,employeeNumber,status,hireDate,jobTitle", "")
	equal(t, "the record", spaced(got.at("firstName"), got.at("displayName"), got.at("employeeNumber"), got.at("status"), got.at("hireDate"), got.at("jobTitle")), "[Redacted] [Redacted] <nil> Inactive 2010-01-01 Mechanic")
	shown := ada.want(200, "GET", recordsPath+"/people/"+dana, "")
	equal(t, "the page", spaced(shown.at("name"), shown.at("redacted"), shown.at("left")), "[Redacted] true 2015-01-01")
	equal(t, "nothing is due", spaced(a.all(dana), a.dueOf(dana), a.list()), "  Half Example")
	equal(t, "the list of deletions", spaced(ada.want(200, "GET", recordsPath+"/deleted", "").at("deleted", 0, "action"), ada.want(200, "GET", recordsPath+"/deleted", "").at("deleted", 0, "whole")), "redact true")
	equal(t, "once more", a.refuses(dana, "profile", ""), "changed")

	// Everything at once.
	ivo := a.noted("Ivo")
	a.erases(ivo, a.all(ivo), "")
	equal(t, "both", a.text("SELECT string_agg(first_name || last_name, ' ') FROM employees WHERE redacted_at IS NOT NULL"), "[Redacted] [Redacted]")

	// Without the setting the facts go too, but nobody knows whose the others were.
	a.erases(half, "pay timeOff", "")
	equal(t, "half of it", a.all(half), "job reviews "+tax+" voluntary profile")
	a.restarts(retention.Settings{})
	equal(t, "due again", a.dueOf(half), everything)
	equal(t, "not due again", spaced(a.dueOf(dana), a.list()), " Half Example")
	equal(t, "can't go anymore", a.refuses(dana, "pay", ""), "changed")
	a.erases(half, a.all(half), "")
	ada.want(404, "GET", people+"/"+half, "")
}

func TestRedactLeavesNothing(t *testing.T) {
	t.Parallel()
	a := scrubbing(t)
	user := a.gone()
	a.day("2050-01-01")
	a.erases(goneID, a.all(goneID), "")
	words := searched(user)[1:]
	left := a.mentions(words...)
	equal(t, "where there is something left", fmt.Sprint(left), fmt.Sprintf("map[log:%d]", left["log"]))
	equal(t, "where the number is", strings.Join(slices.Sorted(maps.Keys(a.mentions(goneID))), " "),
		"approvals employees erased job_rows log pay_rows status_rows time_off_assignments time_off_cuts time_off_entries time_off_requests week_rows")
	equal(t, "what others have", a.text("SELECT (SELECT count(*) FROM review_papers) || ' ' || (SELECT count(*) FROM job_rows WHERE manager_gone) || ' ' || (SELECT count(*) FROM job_openings) || ' ' || (SELECT count(*) FROM stand_ins) || ' ' || (SELECT count(*) FROM notifications)"), "1 1 1 0 0")
	only := a.text(`SELECT string_agg(key, ' ' ORDER BY key) FROM employees e, jsonb_each(to_jsonb(e)) WHERE e.id = ` + goneID + ` AND value <> 'null' AND key NOT IN ('id', 'created_at', 'changed_at')`)
	equal(t, "what the record has", only, "first_name hire_date last_name original_hire_date redacted_at")
}

func TestRedactReports(t *testing.T) {
	t.Parallel()
	a := scrubbing(t)
	dana := a.noted("Dana")
	a.noted("Stays")
	kind := a.text("SELECT id::text FROM time_off_types")
	const reports = "/api/serenehr/1/reports"
	read := func() string {
		t.Helper()
		var all []string
		for _, path := range []string{"/headcount?day=2014-06-01", "/headcount?day=2014-12-31&by=jobTitle", "/joiners?from=2009-01-01&to=2010-12-31", "/leavers?from=2014-01-01&to=2016-01-01"} {
			status, text := a.adaC.try("GET", reports+path, "")
			equal(t, path, status, 200)
			all = append(all, text)
		}
		for _, day := range []string{"2014-06-01", "2015-06-01"} {
			status, text := a.adaC.try("POST", reports+"/run", `{"choices":{"fields":["displayName","payRate","paidPer","jobTitle","hireDate","status"],"who":"all","day":"`+day+`"},"page":1}`)
			equal(t, "a list", status, 200)
			all = append(all, text)
		}
		status, text := a.adaC.try("GET", "/api/serenehr/1/employees/"+dana+"/time-off/"+kind+"/entries", "")
		equal(t, "time off", status, 200)
		_, more := a.adaC.try("GET", "/api/v1/time_off/requests?start=2014-01-01&end=2014-12-31", "")
		return strings.ReplaceAll(strings.Join(append(all, text, more), "\n"), "Dana Example", "[Redacted]")
	}
	before := read()
	if !strings.Contains(before, "[Redacted]") || !strings.Contains(before, "52000") || !strings.Contains(before, "2014-06-02") {
		t.Fatalf("the reports don't have the person: %s", before)
	}
	a.erases(dana, a.all(dana), "")
	equal(t, "the same as before", read(), before)
}

func TestRedactFinal(t *testing.T) {
	t.Parallel()
	a := scrubbing(t)
	ada := a.adaC
	dana, mei := a.noted("Dana"), a.hire(ada, "Mei", "Tanaka", `,"hireDate":"2010-01-01"`)
	ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Mentor","type":"employee","tab":1,"section":1}`)
	field := a.text("SELECT name FROM custom_fields")
	kind := a.text("SELECT id::text FROM time_off_types")
	policy := ada.want(201, "POST", "/api/serenehr/1/time-off/types/"+kind+"/policies", `{"name":"Full-time","kind":"manual"}`).at("id").(string)
	a.exec("INSERT INTO time_off_assignments (employee_id, type_id, policy_id) VALUES ($1::text::bigint, $2::text::bigint, $3::text::bigint)", dana, kind, policy)
	rows := map[string]string{}
	for _, table := range []string{"job_rows", "pay_rows", "status_rows"} {
		rows[table] = a.text("SELECT max(id)::text FROM "+table+" WHERE employee_id = $1::text::bigint", dana)
	}
	a.erases(dana, a.all(dana), "")
	before := a.text("SELECT to_jsonb(e)::text FROM employees e WHERE id = $1::text::bigint", dana)
	me := people + "/" + dana
	own := "/api/serenehr/1/employees/" + dana
	for _, one := range [][3]string{
		{"POST", me, `{"firstName":"Dana"}`},
		{"POST", me, `{"city":"Porto"}`},
		{"POST", me, fmt.Sprintf(`{%q:%q}`, field, mei)},
		{"POST", me, `{"department":null,"reportsTo":"` + mei + `"}`},
		{"POST", me + "/tables/jobInfo", `{"date":"2016-01-01","jobTitle":"Mechanic"}`},
		{"POST", me + "/tables/jobInfo/" + rows["job_rows"], `{"jobTitle":null}`},
		{"DELETE", me + "/tables/jobInfo/" + rows["job_rows"], ""},
		{"POST", me + "/tables/compensation/" + rows["pay_rows"], `{"comment":"x"}`},
		{"DELETE", me + "/tables/compensation/" + rows["pay_rows"], ""},
		{"POST", me + "/tables/employmentStatus", `{"date":"2016-01-01","employmentStatus":"Full-Time"}`},
		{"DELETE", me + "/tables/employmentStatus/" + rows["status_rows"], ""},
		{"POST", me + "/photo", inJSON(picture(t, 300, 300))},
		{"PUT", own + "/account", `{"email":"mei@example.com"}`},
		{"POST", "/api/v1/performance/employees/" + dana + "/goals", `{"title":"A goal","dueDate":"2026-12-31","sharedWithEmployeeIds":[` + dana + `]}`},
		{"PUT", me + "/time_off/balance_adjustment", `{"date":"2014-07-01","timeOffTypeId":` + kind + `,"amount":1,"note":""}`},
		{"POST", recordsPath + "/holds", `{"name":"A claim","people":["` + dana + `"]}`},
	} {
		if status, text := ada.try(one[0], one[1], one[2]); status != 409 || !strings.Contains(text, `"reason":"redacted"`) {
			t.Errorf("%s %s %.60s = %d %s", one[0], one[1], one[2], status, text)
		}
	}
	equal(t, "the record is the same", a.text("SELECT to_jsonb(e)::text FROM employees e WHERE id = $1::text::bigint", dana), before)

	// Nobody can report to them, and the text in their place isn't a name.
	job := people + "/" + mei + "/tables/jobInfo"
	for _, who := range []string{dana, "[Redacted]"} {
		for _, one := range [][2]string{{job, `{"date":"2016-01-01","reportsTo":"` + who + `"}`}, {people + "/" + mei, fmt.Sprintf(`{%q:%q}`, field, who)}} {
			if status, text := ada.try("POST", one[0], one[1]); status < 400 || status >= 500 || !strings.Contains(text, "There is no employee") {
				t.Errorf("%s %s = %d %s", one[0], one[1], status, text)
			}
		}
	}

	// Everything that can be read still can, and lists still have their names and options.
	for _, path := range []string{me, own + "/profile", own + "/history", own + "/files", own + "/time-off", own + "/time-off/requests", own + "/goals", own + "/reviews", own + "/details", people, "/api/serenehr/1/directory", people + "/changed?since=2010-01-01T00:00:00Z"} {
		if status, text := ada.try("GET", path, ""); status >= 500 || status == 409 {
			t.Errorf("GET %s = %d %s", path, status, text)
		}
	}

	// Somebody who comes back is a new person.
	again := a.hire(ada, "Dana", "Example", `,"hireDate":"2026-06-01"`)
	if again == dana {
		t.Errorf("the same record")
	}
}
