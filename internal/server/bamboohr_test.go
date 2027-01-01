package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"net/http/httptest"

	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/bamboohr/bamboohrtest"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

const (
	readPath = "/api/serenehr/1/imports/bamboohr"
	theKey   = "k3y-that-nobody-may-see"
)

type object = bamboohrtest.Object

// acme is a made-up account.
func acme() *bamboohrtest.Fake {
	field := func(id any, name, kind, alias string) object {
		one := object{"id": id, "name": name, "type": kind}
		if alias != "" {
			one["alias"] = alias
		}
		return one
	}
	return &bamboohrtest.Fake{
		Site: "acme", Key: theKey,
		Fields: []object{
			field(1, "First Name", "text", "firstName"), field(2, "Last Name", "text", "lastName"), field(5, "Preferred Name", "text", "preferredName"),
			field(3, "Employee #", "employee_number", "employeeNumber"), field(4, "Work Email", "email", "workEmail"),
			field(6, "Hire Date", "date", "hireDate"), field(8, "Address Line 1", "text", "address1"), field(9, "Birth Date", "date", "dateOfBirth"),
			field(10, "Mobile Phone", "phone", "mobilePhone"), field(11, "Age", "int", "age"), field(12, "SSN", "ssn", "ssn"),
			field("4340", "Favorite Tea", "list", ""), field("4341.1", "Desk", "text", "customDesk"), field(4342, "Languages", "multilist", "customLanguages"),
			field(4343, "Moving Budget", "currency", "customBudget"), field(4344, "Buddy", "employee", "customBuddy"),
		},
		Tables: []object{
			{"alias": "jobInfo", "fields": []object{field(100, "Effective Date", "date", "date"), field(101, "Job Title", "list", "jobTitle"),
				field(102, "Department", "list", "department"), field(103, "Division", "list", "division"), field(104, "Location", "list", "location"), field(105, "Reporting to", "employee", "reportsTo")}},
			{"alias": "compensation", "fields": []object{field(110, "Pay Rate", "currency", "rate"), field(111, "Pay Type", "list", "type"), field(112, "Paid per", "list", "paidPer"),
				field(113, "Overtime Status", "list", "exempt"), field(114, "Change Reason", "list", "reason"), field(115, "Comment", "textarea", "comment")}},
			{"alias": "employmentStatus", "fields": []object{field(120, "Effective Date", "date", "date"), field(121, "Status", "list", "employmentStatus"), field(122, "Comment", "textarea", "comment")}},
			{"alias": "employeeEducation", "fields": []object{field(130, "School", "text", "college"), field(131, "Finished", "date", "endDate"), field(132, "SSN", "ssn", "ssn")}},
			{"alias": "customReviews", "fields": []object{field(140, "Date", "date", "date"), field(141, "Grade", "list", "customGrade")}},
			{"alias": "employeeCreditCards", "fields": []object{field(150, "Number", "text", "number")}},
		},
		Lists: []object{
			{"id": 7, "fieldId": 4340, "name": "Favorite Tea", "alias": nil, "manageable": "yes", "multiple": "no", "options": []object{
				{"id": 71, "name": "Green", "archived": "no"}, {"id": 72, "name": "Oolong", "archived": "yes"}}},
			{"id": 8, "fieldId": 102, "name": "Department", "alias": "department", "options": []object{{"id": 81, "name": "Design", "archived": "no"}, {"id": 82, "name": "Print", "archived": "yes"}}},
		},
		People: []object{
			{"id": "11", "firstName": "Noor", "lastName": "Haddad", "preferredName": nil, "status": "Active", "employeeNumber": "1", "workEmail": "noor@acme.example",
				"addressLine1": "1 Quay St", "birthDate": "1990-02-03", "hireDate": "2020-01-06", "photoUrl": "https://photos.example/11", "age": "36", "ssn": "000-12-3456",
				"4340": "Oolong", "customDesk": "", "customLanguages": []string{"Arabic", "Dutch, old"}, "customBudget": object{"currency": "EUR", "value": "1200.50"},
				"jobTitleName": "Head of Design", "payRate": "90000.00 USD", "reportsToId": nil},
			{"id": "12", "firstName": "Ivo", "lastName": "Marin", "preferredName": "Ivi", "status": "Active", "employeeNumber": "", "workEmail": nil,
				"addressLine1": nil, "birthDate": "0000-00-00", "hireDate": "2021-03-01", "4340": nil, "customDesk": 42, "customBuddy": "11", "jobTitleName": "Designer", "payRate": "70000.00 USD", "reportsToId": "11"},
			{"id": "13", "firstName": "Pia", "lastName": "Holm", "status": "Inactive", "hireDate": "2019-01-01", "terminationDate": "2022-05-31"},
		},
		Rows: map[string][]object{
			"jobInfo": {{"id": "501", "employeeId": "11", "date": "2020-01-06", "jobTitle": "Head of Design", "department": "Design", "division": "", "location": nil, "reportsTo": ""},
				{"id": "502", "employeeId": "12", "date": "2021-03-01", "jobTitle": "Designer", "department": "Print", "reportsTo": "Noor Haddad"}},
			"compensation":        {{"id": "601", "employeeId": "11", "date": "2020-01-06", "rate": object{"currency": "USD", "value": "90000.00"}, "type": "Salary", "paidPer": "Year", "unheardOf": "x"}},
			"employmentStatus":    {{"id": "701", "employeeId": "11", "date": "2020-01-06", "employmentStatus": "Full-Time", "comment": nil}},
			"employeeEducation":   {{"id": "801", "employeeId": "12", "college": "Split", "endDate": "0000-00-00", "ssn": "000-12-9999"}},
			"customReviews":       {},
			"employeeCreditCards": {{"id": "901", "employeeId": "11", "number": "4111"}},
		},
	}
}

// newAccount is a site that reads from a made-up BambooHR.
func newAccount(t *testing.T, fake *bamboohrtest.Fake) (*site, *client, *clock) {
	t.Helper()
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	s := &site{t: t, db: storetest.New(t)}
	handler, err := New(Config{App: fstest.MapFS{}, DB: s.db, Company: &company.Company{Now: func() time.Time { return *now.at.Load() }}, BambooHR: fake})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s.url = srv.URL
	s.ada = s.addUser("ada@example.com", "Ada Bello", true)
	s.mei = s.addUser("mei@example.com", "Mei Tanaka", false)
	return s, s.signIn("ada@example.com"), now
}

// ask is one request of the page while it reads.
func ask(c *client, status int, what string, with object) reply {
	c.site.t.Helper()
	body := object{"site": "acme", "key": theKey}
	for name, value := range with {
		body[name] = value
	}
	text, err := json.Marshal(body)
	if err != nil {
		c.site.t.Fatal(err)
	}
	return c.want(status, "POST", readPath+"/"+what, string(text))
}

func plainJSON(v any) string {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(v)
	return strings.TrimSpace(text.String())
}

func TestBambooHRSite(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"acme", " Acme ", "acme.bamboohr.com", "https://acme.bamboohr.com/", "https://ACME.bamboohr.com/home"} {
		if got, ok := bamboohr.Site(text); !ok || got != "acme" {
			t.Errorf("Site(%q) = %q, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "evil.example/", "localhost#", "a.b", "acme.bamboohr.com.evil.example", "acme:8080", "-a", "a-", "ä", "acme@evil", "acme/../b",
		"http://acme.bamboohr.com", "https://u:p@acme.bamboohr.com", "https://acme.bamboohr.com:444", "acme\n", strings.Repeat("a", 64)} {
		if got, ok := bamboohr.Site(text); ok && text != "acme\n" {
			t.Errorf("Site(%q) = %q, want a refusal", text, got)
		}
	}
}

func TestBambooHRRead(t *testing.T) {
	t.Parallel()
	fake := acme()
	_, ada, _ := newAccount(t, fake)

	layout := ask(ada, 200, "layout", object{"site": "https://Acme.bamboohr.com/"})
	equal(t, "site", layout.at("site"), "acme")
	var fields []string
	for _, f := range layout.at("fields").([]any) {
		f := f.(map[string]any)
		text := fmt.Sprintf("%v %v %v %v", f["key"], f["name"], f["type"], f["listed"])
		if f["never"] == true {
			text += " never"
		}
		fields = append(fields, text)
	}
	equal(t, "fields", strings.Join(fields[3:], "; "), "3 employeeNumber employee_number true; 4 workEmail email true; 6 hireDate date true; 8 address1 text true; "+
		"9 dateOfBirth date true; 10 mobilePhone phone true; 11 age int true; 12 ssn ssn true never; 4340 4340 list false; 4341.1 customDesk text false; "+
		"4342 customLanguages multilist false; 4343 customBudget currency false; 4344 customBuddy employee false")
	equal(t, "choices", plainJSON(layout.at("fields", 11, "options")), `[{"archived":false,"id":"71","name":"Green"},{"archived":true,"id":"72","name":"Oolong"}]`)
	var tables []string
	for _, f := range layout.at("tables").([]any) {
		f := f.(map[string]any)
		tables = append(tables, fmt.Sprintf("%v (%v) %v %v", f["name"], f["label"], f["dated"], f["never"]))
	}
	equal(t, "tables", strings.Join(tables, "; "), "jobInfo (Job info) true false; compensation (Compensation) false false; employmentStatus (Employment status) true false; "+
		"employeeEducation (Employee education) false false; customReviews (Custom reviews) true false; employeeCreditCards (Employee credit cards) false true")
	equal(t, "a column with choices", layout.at("tables", 0, "columns", 2, "options", 1, "name"), "Print")
	equal(t, "a column that is never read", layout.at("tables", 3, "columns", 2, "never"), true)

	fake.PageSize = 2
	names := []string{"firstName", "lastName", "address1", "dateOfBirth", "employeeNumber"}
	fake.Hide("12", "birthDate")
	fake.Hide("", "photoUrl")
	first := ask(ada, 200, "people", object{"fields": names, "tables": []string{}})
	equal(t, "people", plainJSON(first.body), `{"next":"after 2","people":[`+
		`{"held":[],"id":"11","values":{"address1":"1 Quay St","dateOfBirth":"1990-02-03","employeeNumber":"1","firstName":"Noor","lastName":"Haddad","status":"Active","terminationDate":null}},`+
		`{"held":["dateOfBirth"],"id":"12","values":{"address1":null,"employeeNumber":null,"firstName":"Ivo","lastName":"Marin","status":"Active","terminationDate":null}}],"total":3}`)
	rest := ask(ada, 200, "people", object{"fields": names, "cursor": "after 2", "tables": []string{"jobInfo"}})
	equal(t, "the last page", rest.at("next"), nil)
	equal(t, "who left", rest.at("people", 0, "values", "terminationDate"), "2022-05-31")
	values := rest.at("people", 0, "values").(map[string]any)
	if _, asked := values["reportsToId"]; !asked {
		t.Errorf("the current job isn't there: %v", values)
	}
	if _, asked := values["payRate"]; asked {
		t.Errorf("pay came without its table: %v", values)
	}
	here, elsewhere := fake.Asked()
	last := here[len(here)-1]
	if strings.Count(last, "fields=") != 1 || !strings.Contains(last, "page%5Blimit%5D=250") || strings.Contains(last, "filter") || strings.Contains(last, "sort") {
		t.Errorf("the request was %s", last)
	}
	equal(t, "elsewhere", len(elsewhere), 0)

	equal(t, "one person", plainJSON(ask(ada, 200, "person", object{"person": "11", "fields": []string{"4340", "customDesk", "customLanguages", "customBudget", "customBuddy"}}).body),
		`{"hidden":false,"values":{"4340":"Oolong","customBudget":"1200.50 EUR","customDesk":null,"customLanguages":["Arabic","Dutch, old"]}}`)
	equal(t, "a number", ask(ada, 200, "person", object{"person": "12", "fields": []string{"customDesk"}}).at("values", "customDesk"), "42")
	fake.Hide("12", "")
	equal(t, "a person who is refused", plainJSON(ask(ada, 200, "person", object{"person": "12", "fields": []string{"customDesk"}}).body), `{"hidden":true,"values":{}}`)

	pay := ask(ada, 200, "table", object{"table": "compensation", "columns": []string{"rate", "type", "comment"}})
	equal(t, "pay", plainJSON(pay.body), `{"hidden":false,"more":["paidPer","unheardOf"],"rows":[{"id":"601","person":"11","values":{"date":"2020-01-06","rate":"90000.00 USD","type":"Salary"}}]}`)
	fake.ShowAll()
	school := ask(ada, 200, "table", object{"table": "employeeEducation", "columns": []string{"college", "endDate"}})
	equal(t, "school", plainJSON(school.body), `{"hidden":false,"more":[],"rows":[{"id":"801","person":"12","values":{"college":"Split","endDate":null}}]}`)
	equal(t, "an empty table", plainJSON(ask(ada, 200, "table", object{"table": "customReviews", "columns": []string{"customGrade"}}).body), `{"hidden":false,"more":[],"rows":[]}`)
	equal(t, "a table that is refused", ask(ada, 200, "table", object{"table": "customGone", "columns": []string{"a"}}).at("hidden"), true)

	fake.Next(nil, nil, bamboohrtest.Says(403, ""))
	equal(t, "without lists", ask(ada, 200, "layout", nil).at("fields", 11, "options"), nil)
}

func TestBambooHRRefuses(t *testing.T) {
	t.Parallel()
	fake := acme()
	_, ada, _ := newAccount(t, fake)
	script := "<script>alert('" + theKey + "')</script>"
	in := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	for name, test := range map[string]struct {
		answer bamboohrtest.Answer
		status int
		reason string
		wait   []string
	}{
		"key":         {bamboohrtest.Says(401, script), 422, "key", nil},
		"forbidden":   {bamboohrtest.Says(403, script), 422, "forbidden", nil},
		"missing":     {bamboohrtest.Says(404, script), 422, "missing", nil},
		"redirect":    {bamboohrtest.Says(302, script, "Location", "http://127.0.0.1/secret"), 422, "moved", nil},
		"kept method": {bamboohrtest.Says(307, "", "Location", "https://evil.example/"), 422, "moved", nil},
		"busy":        {bamboohrtest.Says(429, script), 429, "busy", []string{""}},
		"busy number": {bamboohrtest.Says(429, "", "Retry-After", "17"), 429, "busy", []string{"17"}},
		"busy date":   {bamboohrtest.Says(503, "", "Retry-After", in), 429, "busy", []string{"88", "89", "90"}},
		"busy long":   {bamboohrtest.Says(503, "", "Retry-After", "86400"), 429, "busy", []string{"600"}},
		"busy wrong":  {bamboohrtest.Says(503, "", "Retry-After", script), 429, "busy", []string{""}},
		"error":       {bamboohrtest.Says(500, script), 502, "down", nil},
		"no answer":   {bamboohrtest.NoConnection, 502, "down", nil},
		"breaks off":  {bamboohrtest.BreaksOff, 502, "down", nil},
		"a page":      {bamboohrtest.Says(200, script), 502, "unreadable", nil},
		"other JSON":  {bamboohrtest.Says(200, `{"data": 5}`), 502, "unreadable", nil},
		"too large":   {bamboohrtest.Says(200, `{"data": "`+strings.Repeat("x", 16<<20)), 502, "tooLarge", nil},
	} {
		fake.Next(test.answer)
		r := ask(ada, test.status, "people", object{"fields": []string{"firstName"}})
		equal(t, name, r.at("error", "fields", "reason"), test.reason)
		if test.wait != nil {
			wait, _ := r.at("error", "fields", "wait").(string)
			if !slices.Contains(test.wait, wait) {
				t.Errorf("%s: wait = %q, want one of %q", name, wait, test.wait)
			}
		}
		if text := plainJSON(r.body); strings.Contains(text, "script") || strings.Contains(text, theKey) || strings.Contains(text, "127.0.0.1") {
			t.Errorf("%s shows what came: %s", name, text)
		}
	}
	equal(t, "a wrong key", ask(ada, 422, "layout", object{"key": "other"}).at("error", "fields", "reason"), "key")
	equal(t, "a cursor that ended", ask(ada, 422, "people", object{"fields": []string{"firstName"}, "cursor": "old"}).at("error", "fields", "reason"), "cursor")
	if _, elsewhere := fake.Asked(); len(elsewhere) > 0 {
		t.Errorf("requests went to %v", elsewhere)
	}
	before, _ := fake.Asked()
	for name, with := range map[string]object{
		"site": {"site": "evil.example/"}, "no key": {"key": ""}, "a key with a line break": {"key": "a\r\nHost: b"}, "a key with a colon": {"key": "a:b"}, "a long key": {"key": strings.Repeat("a", 201)},
	} {
		if r := ask(ada, 400, "layout", with); r.at("error", "fields", "site") == nil && r.at("error", "fields", "key") == nil {
			t.Errorf("%s: %v", name, r.body)
		}
	}
	ask(ada, 400, "person", object{"person": "11/../../meta", "fields": []string{"a"}})
	ask(ada, 400, "person", object{"person": "11", "fields": []string{"a&b"}})
	ask(ada, 400, "person", object{"person": "11", "fields": []string{"a,b"}})
	ask(ada, 400, "person", object{"person": "11", "fields": slices.Repeat([]string{"a"}, 401)})
	ask(ada, 400, "table", object{"table": "../x", "columns": []string{"a"}})
	after, _ := fake.Asked()
	equal(t, "requests for what is wrong", len(after), len(before))
}

func TestBambooHRNever(t *testing.T) {
	t.Parallel()
	fake := acme()
	_, ada, _ := newAccount(t, fake)
	for _, name := range []string{"ssn", "SIN", "nin", "nationalId", "ein"} {
		ask(ada, 400, "people", object{"fields": []string{"firstName", name}})
		ask(ada, 400, "person", object{"person": "11", "fields": []string{name}})
		ask(ada, 400, "table", object{"table": "employeeEducation", "columns": []string{name}})
	}
	for _, name := range []string{"employeeCreditCards", "EmployeeCreditCards", "employeePassports"} {
		ask(ada, 400, "table", object{"table": name, "columns": []string{"number"}})
	}
	if here, _ := fake.Asked(); len(here) > 0 {
		t.Errorf("asked for %v", here)
	}
	if r := ask(ada, 200, "table", object{"table": "employeeEducation", "columns": []string{"college"}}); strings.Contains(plainJSON(r.body), "9999") {
		t.Errorf("a number came to the page: %v", r.body)
	}
}

// Not parallel, because it looks at the log of the whole process.
func TestBambooHRKey(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	fake := acme()
	s, ada, _ := newAccount(t, fake)
	answers := plainJSON(ask(ada, 200, "layout", nil).body) + plainJSON(ask(ada, 200, "people", object{"fields": []string{"firstName"}}).body)
	for _, answer := range []bamboohrtest.Answer{bamboohrtest.NoConnection, bamboohrtest.BreaksOff} {
		fake.Next(answer)
		answers += plainJSON(ask(ada, 502, "layout", nil).body)
	}
	fake.Next(bamboohrtest.Says(401, theKey))
	answers += plainJSON(ask(ada, 422, "layout", nil).body)
	here, _ := fake.Asked()
	for name, text := range map[string]string{"answers": answers, "log": log.String(), "addresses": strings.Join(here, "\n"), "database": s.everything()} {
		if strings.Contains(text, theKey) {
			t.Errorf("the key is in the %s", name)
		}
	}
}

// everything is the text of all tables.
func (s *site) everything() string {
	s.t.Helper()
	var all string
	if err := s.db.QueryRow(s.t.Context(), "SELECT database_to_xml(true, false, '')::text").Scan(&all); err != nil {
		s.t.Fatal(err)
	}
	return all
}

func TestBambooHRAccess(t *testing.T) {
	t.Parallel()
	fake := acme()
	s, _, _ := newAccount(t, fake)
	mei := s.signIn("mei@example.com")
	for _, what := range []string{"layout", "people", "table", "person"} {
		ask(mei, 403, what, object{"fields": []string{"a"}, "table": "jobInfo", "columns": []string{"a"}, "person": "11"})
		ask(s.anonymous(), 401, what, nil)
	}
	if here, _ := fake.Asked(); len(here) > 0 {
		t.Errorf("asked for %v", here)
	}
}

func TestBambooHRTimeOff(t *testing.T) {
	t.Parallel()
	fake := acme()
	_, ada, _ := newAccount(t, fake)
	fake.Types = []object{{"id": "78", "name": "Vacation", "units": "days", "color": nil, "icon": "palm"}, {"id": 79, "name": "Sick", "units": "hours"}}
	fake.Policies = []object{{"id": 5, "timeOffTypeId": 78, "name": "Full-time", "effectiveDate": nil, "type": "accruing"}, {"id": 6, "timeOffTypeId": "79", "name": "Sick", "type": "discretionary"}}
	fake.Balances = map[string][]object{"11": {{"timeOffType": "78", "name": "Vacation", "units": "days", "balance": "12.5000", "policyType": "accruing", "usedYearToDate": "3"},
		{"timeOffType": "79", "name": "Sick", "units": "hours", "balance": -3, "policyType": "discretionary", "usedYearToDate": json.Number("2.66667")}}}
	fake.Assigned = map[string][]object{"11": {{"timeOffPolicyId": "5", "timeOffTypeId": 78, "accrualStartDate": "2020-01-06"}, {"timeOffPolicyId": "6", "timeOffTypeId": 79, "accrualStartDate": nil}}}
	away := func(id, start, end, state string, dates any) object {
		return object{"id": id, "employeeId": "11", "name": "Noor Haddad", "start": start, "end": end, "created": "2026-01-02", "status": object{"status": state, "lastChanged": "2026-01-03", "lastChangedByUserId": "9"},
			"type": object{"id": "78", "name": "Vacation", "icon": "palm"}, "amount": object{"unit": "days", "amount": "1.5"}, "dates": dates, "notes": object{"employee": "my knee", "manager": "fine"}}
	}
	fake.Requests = []object{away("901", "2025-12-31", "2026-01-02", "approved", object{"2025-12-31": "1", "2026-01-01": "0", "2026-01-02": 0.5}), away("902", "2024-05-01", "2024-05-01", "denied", []any{})}

	equal(t, "categories", plainJSON(ask(ada, 200, "time-off/layout", nil).body), `{"policies":[{"id":"5","kind":"accruing","name":"Full-time","type":"78"},{"id":"6","kind":"discretionary","name":"Sick","type":"79"}],`+
		`"site":"acme","types":[{"id":"78","name":"Vacation","units":"days"},{"id":"79","name":"Sick","units":"hours"}]}`)
	noor := object{"person": "11", "day": "2026-06-15"}
	equal(t, "a person", plainJSON(ask(ada, 200, "time-off/person", noor).body), `{"balances":[{"amount":"12.5","kind":"accruing","type":"78","units":"days","used":"3"},`+
		`{"amount":"-3","kind":"discretionary","type":"79","units":"hours","used":"2.6667"}],"hidden":false,"policies":[{"policy":"5","type":"78"},{"policy":"6","type":"79"}]}`)
	here, _ := fake.Asked()
	equal(t, "asked", strings.Join(here[len(here)-2:], " "), "/api/v1/employees/11/time_off/calculator?end=2026-06-15&precision=4 /api/v1_1/employees/11/time_off/policies")
	fake.Hide("11", "timeOff")
	equal(t, "a refused person", plainJSON(ask(ada, 200, "time-off/person", noor).body), `{"balances":[],"hidden":true,"policies":[]}`)

	const one = `{"amount":"1.5","answer":"%s","created":"2026-01-02","days":[{"amount":"1","day":"2025-12-31"},{"amount":"0.5","day":"2026-01-02"}],"end":"2026-01-02","id":"901","note":"%s","person":"11","start":"2025-12-31","state":"approved","type":"78","typeName":"Vacation","units":"days"}`
	equal(t, "requests", plainJSON(ask(ada, 200, "time-off/requests", object{"year": 2026, "notes": true}).body), `{"requests":[`+fmt.Sprintf(one, "fine", "my knee")+`]}`)
	equal(t, "without notes", plainJSON(ask(ada, 200, "time-off/requests", object{"year": 2026}).body), `{"requests":[`+fmt.Sprintf(one, "", "")+`]}`)
	here, _ = fake.Asked()
	equal(t, "asked without notes", here[len(here)-1], "/api/v1/time_off/requests?end=2026-12-31&excludeNote=1&start=2026-01-01")
	equal(t, "no days", plainJSON(ask(ada, 200, "time-off/requests", object{"year": 2024}).at("requests", 0, "days")), `[]`)
	equal(t, "nothing", plainJSON(ask(ada, 200, "time-off/requests", object{"year": 2020}).body), `{"requests":[]}`)
	fake.Requests = []object{away("903", "2026-02-02", "2026-02-02", "pondered", object{})}
	equal(t, "an unknown state", ask(ada, 502, "time-off/requests", object{"year": 2026}).at("error", "fields", "reason"), "unreadable")
	fake.Next(bamboohrtest.Says(403, ""))
	equal(t, "requests that are refused", ask(ada, 422, "time-off/requests", object{"year": 2026}).at("error", "fields", "reason"), "forbidden")
	for name, with := range map[string]object{"year": {"year": 1900}, "day": {"person": "11", "day": "2026-02-30"}, "person": {"person": "../1", "day": "2026-06-15"}} {
		step := "time-off/person"
		if name == "year" {
			step = "time-off/requests"
		}
		if ask(ada, 400, step, with).at("error", "fields", name) == nil {
			t.Errorf("%v isn't refused for its %s", with, name)
		}
	}

	everyone := object{"mode": "ALL_EMPLOYEES", "filterListValueIds": []int{}, "specificEmployeeIds": []int{}, "additionalEmployeeIds": []int{}, "exemptEmployeeIds": []int{}}
	for i := range 101 {
		fake.Holidays = append(fake.Holidays, object{"id": 1000 + i, "name": fmt.Sprint("Day ", i), "startDate": "2026-07-03", "endDate": nil, "isPublic": true, "countryCodes": []string{}, "audience": everyone, "holidayPay": nil})
	}
	fake.Holidays[100] = object{"id": "1100", "name": "Print Day", "startDate": "2026-08-03", "endDate": "2026-08-04", "isPublic": false, "countryCodes": []string{"US"},
		"audience":   object{"mode": "FILTERED", "filterListValueIds": []int{81}, "specificEmployeeIds": nil, "additionalEmployeeIds": []any{12}, "exemptEmployeeIds": []any{}},
		"holidayPay": object{"mode": "HOURS_BY_STATUS", "defaultHours": "8.00", "hoursByEmploymentStatus": []object{{"employmentStatusListValueId": 9, "hours": 4}}, "multiplier": nil}}
	days := ask(ada, 200, "holidays", object{"page": 1})
	equal(t, "pages", fmt.Sprint(days.at("pages"), len(days.at("holidays").([]any))), "2 100")
	equal(t, "a holiday", plainJSON(ask(ada, 200, "holidays", object{"page": 2}).at("holidays", 0)), `{"audience":{"additional":["12"],"exempt":[],"lists":["81"],"mode":"FILTERED","specific":[]},"countries":["US"],"end":"2026-08-04",`+
		`"id":"1100","name":"Print Day","pay":{"hours":"8.00","mode":"HOURS_BY_STATUS","multiplier":null,"statuses":[{"hours":"4","status":"9"}]},"public":false,"start":"2026-08-03"}`)

	s := ada.site
	for what, with := range map[string]object{"time-off/layout": nil, "time-off/person": noor, "time-off/requests": {"year": 2026}, "holidays": {"page": 1}} {
		ask(s.signIn("mei@example.com"), 403, what, with)
		ask(s.anonymous(), 401, what, with)
	}
}
