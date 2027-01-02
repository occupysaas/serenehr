package server

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/retention"
)

const recordsPath = "/api/serenehr/1/records"

// archive is a site with a clock, for records that are old.
type archive struct {
	*site
	clock *clock
	adaC  *client
}

func newArchive(t *testing.T) *archive { return newArchiveWith(t, retention.Settings{}) }

func newArchiveWith(t *testing.T, with retention.Settings) *archive {
	t.Helper()
	c := &clock{}
	c.set(t, "2026-06-15T12:00:00Z")
	s := newSiteWith(t, &company.Company{Now: func() time.Time { return *c.at.Load() }}, with)
	return &archive{s, c, s.signIn("ada@example.com")}
}

// day sets the clock to noon of a day.
func (a *archive) day(day string) { a.clock.set(a.t, day+"T12:00:00Z") }

// leaves ends somebody's employment on a day.
func (a *archive) leaves(id, day string) {
	a.t.Helper()
	a.adaC.want(200, "POST", people+"/"+id+"/tables/employmentStatus", fmt.Sprintf(`{"date":%q,"employmentStatus":"Terminated"}`, day))
	a.old()
}

// old makes everything that is there as if it was written long ago.
func (a *archive) old() {
	a.t.Helper()
	for _, table := range []string{"job_rows", "pay_rows", "status_rows", "week_rows", "custom_table_rows", "custom_field_values"} {
		a.exec("UPDATE " + table + " SET made_at = NULL")
	}
	for _, table := range []string{"goals", "goal_comments", "employee_files", "approvals", "time_off_entries", "time_off_requests"} {
		a.exec("UPDATE " + table + " SET created_at = '2015-01-01'")
	}
	a.exec("UPDATE history_changes SET changed_at = '2015-01-01'")
}

// us confirms the rules for the US.
func (a *archive) us() {
	a.t.Helper()
	a.adaC.want(204, "PUT", recordsPath+"/rules", a.rulesOf("us", nil))
}

// rulesOf are the US periods with some others, by the kind, as required and kept months.
func (a *archive) rulesOf(preset string, others map[string][2]any) string {
	a.t.Helper()
	now := a.adaC.want(200, "GET", recordsPath+"/rules", "")
	all := []object{}
	for _, one := range now.at("periods").([]any) {
		one := one.(map[string]any)
		us := one["us"].(map[string]any)
		p := object{"kind": one["kind"], "required": us["required"], "kept": us["kept"]}
		if other, ok := others[one["kind"].(string)]; ok {
			p["required"], p["kept"] = other[0], other[1]
		}
		all = append(all, p)
	}
	return plainJSON(object{"version": now.at("version"), "preset": preset, "periods": all})
}

// dueOf are the kinds that are due for somebody.
func (a *archive) dueOf(id string) string {
	a.t.Helper()
	all := []string{}
	for _, k := range a.adaC.want(200, "GET", recordsPath+"/people/"+id, "").at("kinds").([]any) {
		if k := k.(map[string]any); k["isDue"] == true {
			all = append(all, k["kind"].(string))
		}
	}
	return strings.Join(all, " ")
}

// standing is how it is with one kind of somebody's records.
func (a *archive) standing(id, kind string) string {
	a.t.Helper()
	for _, k := range a.adaC.want(200, "GET", recordsPath+"/people/"+id, "").at("kinds").([]any) {
		if k := k.(map[string]any); k["kind"] == kind {
			return spaced(k["count"], k["required"], k["due"])
		}
	}
	return "none"
}

// list are the names of those with something due.
func (a *archive) list() string {
	a.t.Helper()
	all := []string{}
	for _, one := range a.adaC.want(200, "GET", recordsPath, "").at("due").([]any) {
		all = append(all, one.(map[string]any)["name"].(string))
	}
	sort.Strings(all)
	return strings.Join(all, ", ")
}

const paid = `,"payRate":"52000","payType":"Salary","paidPer":"Year"`

func TestRecordsRules(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	dana := a.hire(ada, "Dana", "Example", `,"hireDate":"2010-01-01","birthDate":"1980-01-01","mobilePhone":"555-0100"`+paid)
	ivo := a.hire(ada, "Ivo", "Example", `,"hireDate":"2010-01-01","birthDate":"1980-01-01"`)
	a.leaves(dana, "2024-03-31")
	a.leaves(ivo, "2025-03-31")

	r := ada.want(200, "GET", recordsPath, "")
	equal(t, "before", spaced(r.at("confirmed"), r.at("dueCount"), r.at("logDue")), "false 0 0")
	equal(t, "nothing is due", a.dueOf(dana), "")
	equal(t, "no days", a.standing(dana, "pay"), "1  ")
	rules := ada.want(200, "GET", recordsPath+"/rules", "")
	equal(t, "empty", spaced(rules.at("confirmed"), rules.at("version"), rules.at("periods", 0, "kind"), rules.at("periods", 0, "required"), rules.at("periods", 0, "us", "kept")), "false 1 job <nil> 36")
	sources := []string{}
	for _, one := range rules.at("periods").([]any) {
		one := one.(map[string]any)
		sources = append(sources, fmt.Sprint(one["kind"], " ", one["name"], " ", one["us"].(map[string]any)["sources"]))
	}
	equal(t, "the sources", sources[0], "job <nil> [29 CFR 516.5 29 CFR 1627.3(a)]")
	equal(t, "of medical files", strings.Contains(strings.Join(sources, "; "), "Medical & Accommodations [29 CFR 1910.1020(d)(1)(i)]"), true)
	equal(t, "of what no law asks for", sources[len(sources)-1], "log <nil> []")

	for what, body := range map[string]string{
		"a period is empty":   a.rulesOf("other", map[string][2]any{"pay": {nil, nil}}),
		"kept below required": a.rulesOf("other", map[string][2]any{"pay": {24, 12}}),
		"below nothing":       a.rulesOf("other", map[string][2]any{"pay": {-1, 12}}),
		"for ever":            a.rulesOf("other", map[string][2]any{"pay": {0, 1201}}),
		"no such preset":      a.rulesOf("eu", nil),
		"no kinds":            `{"version":1,"preset":"us","periods":[]}`,
		"an unknown one":      `{"version":1,"preset":"us","periods":[{"kind":"shoes","required":1,"kept":1}]}`,
	} {
		t.Run(what, func(t *testing.T) { ada.want(400, "PUT", recordsPath+"/rules", body) })
	}
	old := a.rulesOf("us", nil)
	equal(t, "more", ada.want(200, "POST", recordsPath+"/rules/check", old).at("more"), 1.0)
	a.us()
	equal(t, "conflict", ada.want(409, "PUT", recordsPath+"/rules", old).at("error", "fields", "reason"), "changed")
	equal(t, "due", a.list(), "Dana Example")
	equal(t, "Dana", a.dueOf(dana), "voluntary")
	equal(t, "the same again", ada.want(200, "POST", recordsPath+"/rules/check", a.rulesOf("us", nil)).at("more"), 0.0)
	shorter := a.rulesOf("other", map[string][2]any{"job": {12, 12}, "pay": {12, 12}})
	equal(t, "more with shorter ones", ada.want(200, "POST", recordsPath+"/rules/check", shorter).at("more"), 2.0)
	ada.want(204, "PUT", recordsPath+"/rules", shorter)
	equal(t, "Dana now", a.dueOf(dana), "job pay voluntary profile")
	equal(t, "log", a.text("SELECT string_agg(action || ' ' || array_to_string(fields, ','), '; ' ORDER BY id) FROM log WHERE subject = 'retention_rules'"),
		"add job,pay,timeOff,reviews,fileCategory:1,fileCategory:2,fileCategory:3,fileCategory:4,fileCategory:5,fileCategory:6,fileCategory:7,custom,voluntary,account,log; change job,pay")
	equal(t, "in the log", ada.want(200, "GET", logPath+"?kind=changes", "").at("results", 0, "subject"), "recordRules")
}

func TestRecordsDue(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	hire := func(name string) string {
		id := a.hire(ada, name, "Example", `,"hireDate":"2010-01-01","birthDate":"1980-01-01","mobilePhone":"555-0100"`+paid)
		a.old()
		return id
	}
	dana := hire("Dana")
	equal(t, "works here", spaced(a.dueOf(dana), a.standing(dana, "pay")), " 1  ")
	a.leaves(dana, "2020-02-29")
	for _, tt := range []struct{ day, due string }{
		{"2020-05-28", ""},
		{"2020-05-29", "voluntary"},
		{"2023-02-28", "voluntary"},
		{"2023-03-01", "job voluntary"},
		{"2025-02-28", "job voluntary"},
		{"2025-03-01", "job pay voluntary profile"},
		{"2040-01-01", "job pay voluntary profile"},
	} {
		a.day(tt.day)
		equal(t, tt.day, a.dueOf(dana), tt.due)
	}

	a.day("2026-06-15")
	next := hire("Next")
	a.leaves(next, "2026-07-01")
	equal(t, "leaves later", spaced(a.dueOf(next), a.standing(next, "pay")), " 1  ")
	back := hire("Back")
	a.leaves(back, "2015-01-01")
	equal(t, "before the return", a.dueOf(back), "job pay voluntary profile")
	ada.want(200, "POST", people+"/"+back+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Full-Time"}`)
	equal(t, "hired again", a.dueOf(back), "")
	twice := hire("Twice")
	a.leaves(twice, "2015-01-01")
	a.leaves(twice, "2022-06-15")
	equal(t, "two ends", a.standing(twice, "pay"), "1 2027-06-15 2027-06-15")
	none := a.hire(ada, "None", "Example", "")
	equal(t, "only a name", a.dueOf(none), "")
	a.leaves(none, "2015-01-01")
	equal(t, "only a name, and left", a.dueOf(none), "profile")

	// What was made after they left counts from then.
	late := hire("Late")
	a.leaves(late, "2015-01-01")
	ada.want(200, "POST", people+"/"+late+"/tables/compensation", `{"date":"2014-01-01","rate":"60000 USD","type":"Salary","paidPer":"Year"}`)
	a.exec("UPDATE pay_rows SET made_at = '2024-02-01T12:00:00Z' WHERE made_at IS NOT NULL")
	equal(t, "a late row", a.standing(late, "pay"), "2 2029-02-01 2029-02-01")
	equal(t, "the profile waits", a.dueOf(late), "job voluntary")
	equal(t, "the list", a.list(), "Dana Example, Late Example, None Example, Twice Example")

	// Files have the longest periods of where they were.
	medical, general, tax := categoryIDBySlug(t, ada, "medical"), categoryIDBySlug(t, ada, "general"), categoryIDBySlug(t, ada, "tax")
	file := hire("File")
	a.leaves(file, "2015-01-01")
	up, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+file+"/files", medical, "x.pdf", "", []byte("made up"), 201)
	id := up.at("id").(string)
	a.old()
	equal(t, "medical", a.standing(file, "file:"+medical), "1 2045-01-01 2045-01-01")
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+file+"/files/"+id, `{"categoryId":"`+general+`"}`)
	equal(t, "moved", a.standing(file, "file:"+general), "1 2045-01-01 2045-01-01")
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+file+"/files/"+id, `{"categoryId":"`+tax+`"}`)
	moved := ada.want(200, "GET", recordsPath+"/people/"+file, "").at("moved", 0).(map[string]any)
	equal(t, "told", spaced(moved["id"], moved["category"], moved["earlier"]), fmt.Sprintf("%s %s [%s %s]", id, tax, general, medical))
	ada.want(204, "POST", recordsPath+"/files/"+id+"/category", plainJSON(object{"category": moved["category"], "earlier": moved["earlier"]}))
	equal(t, "confirmed", a.standing(file, "file:"+tax), "1 2020-01-01 2020-01-01")
	ada.want(404, "POST", recordsPath+"/files/999/category", `{"category":"1","earlier":[]}`)

	// New categories.
	plain := ada.want(201, "POST", "/api/serenehr/1/file-categories", `{"name":"Parking"}`).at("id").(string)
	doctor := ada.want(201, "POST", "/api/serenehr/1/file-categories", `{"name":"Doctor","isMedical":true}`).at("id").(string)
	periods := func(id string) string {
		return a.text("SELECT required || ' ' || kept FROM retention_periods WHERE category_id = $1::text::bigint", id)
	}
	equal(t, "new categories", spaced(periods(plain), periods(doctor)), "12 36 360 360")
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+plain, `{"name":"Parking","isMedical":true,"archived":false}`)
	equal(t, "medical now", periods(plain), "360 360")
	ada.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", map[string][2]any{"file:" + plain: {0, 1}}))
	equal(t, "its own", periods(plain), "0 1")
}

func TestRecordsImported(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	a.us()
	imported(a.adaC, "Employee #,First name,Last name,Pay rate,Pay type,Paid per,Hire date,Employment status,Termination date\n77,Ivo,Example,52000,Salary,Year,2001-01-01,Terminated,2015-01-01\n", nil, "1+ 0~ 0= 0-; 2 Ivo Example added")
	equal(t, "rows that came", a.text("SELECT count(*)::text FROM pay_rows WHERE made_at IS NULL"), "1")
	ivo := a.text("SELECT id::text FROM employees WHERE first_name = 'Ivo'")
	equal(t, "due", strings.Contains(a.dueOf(ivo), "pay"), true)
}

// recordsRoutes are all operations, each with something that an administrator may send.
func recordsRoutes(id string) [][3]string {
	return [][3]string{
		{"GET", "", ""}, {"GET", "/people/" + id, ""}, {"GET", "/rules", ""}, {"PUT", "/rules", `{"version":1,"preset":"us","periods":[]}`},
		{"POST", "/rules/check", `{"version":1,"preset":"us","periods":[]}`}, {"POST", "/files/1/category", ""},
		{"GET", "/holds", ""}, {"POST", "/holds", `{"name":"x","everybody":true}`}, {"PATCH", "/holds/1", `{}`}, {"POST", "/holds/1/end", ""}, {"GET", "/people/" + id + "/versions", ""},
		{"POST", "/delete", `{"people":[{"id":"` + id + `","kinds":["profile"],"seen":"x"}],"typed":"x"}`}, {"GET", "/deleted", ""}, {"POST", "/log/delete", `{"seen":"x","typed":"1"}`}, {"POST", "/requests", `{}`}, {"POST", "/requests/1/extend", `{}`}, {"POST", "/requests/1/close", ""}, {"GET", "/people/1/copy?language=en", ""}, {"GET", "/people/1/copy/left-out", ""}, {"POST", "/deleted/1/allow", ""},
	}
}

func TestRecordsNotAllowed(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	rosa := a.hire(ada, "Rosa", "Diaz", "")
	mei := a.hire(ada, "Mei", "Tanaka", `,"supervisor":"Rosa Diaz"`)
	left := a.hire(ada, "Jonas", "Weber", "")
	a.addUser("rosa@example.com", "Rosa Diaz", false)
	a.addUser("jonas@example.com", "Jonas Weber", false)
	a.link(ada, rosa, "rosa@example.com")
	a.link(ada, mei, "mei@example.com")
	a.link(ada, left, "jonas@example.com")
	a.leaves(left, "2015-01-01")
	a.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'rosa@example.com'")
	a.exec("UPDATE roles SET permissions = '{employees.add,lists.manage,timeoff.manage,log.view,files.manage,jobs.manage,reviews.manage}' WHERE name = 'HR'")
	for _, one := range recordsRoutes(left) {
		for who, status := range map[string]int{"rosa@example.com": 403, "mei@example.com": 403, "jonas@example.com": 403} {
			a.signIn(who).want(status, one[0], recordsPath+one[1], one[2])
		}
		a.anonymous().want(401, one[0], recordsPath+one[1], one[2])
	}
	ada.want(404, "GET", recordsPath+"/people/999999", "")
	ada.want(404, "GET", recordsPath+"/people/x", "")
}
