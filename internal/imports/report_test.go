package imports

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

const small = `{"site": "acme", "total": 2,
	"fields": [{"key": "1", "name": "firstName", "label": "First Name", "type": "text", "listed": true, "options": null, "never": false},
		{"key": "12", "name": "ssn", "label": "SSN", "type": "ssn", "listed": true, "options": null, "never": true}],
	"tables": [{"name": "jobInfo", "label": "Job info", "dated": true, "never": false, "columns": []}],
	"people": [{"id": "11", "values": {"firstName": "Noor", "tea": ["a", "b"], "none": null}, "held": []}, {"id": "12", "values": {}, "held": ["firstName"]}],
	"rows": {"jobInfo": [{"id": "5", "person": "11", "values": {"date": "2020-01-01"}}]}, "more": {}}`

func TestSnapshot(t *testing.T) {
	t.Parallel()
	s, err := readSnapshot([]byte(small))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(s.People[0].Values["tea"], s.Rows["jobInfo"][0].Values["date"]); got != "[a b]2020-01-01" && got != "[a b] 2020-01-01" {
		t.Errorf("values = %s", got)
	}
	if _, ok := s.People[0].Values["tea"].([]string); !ok {
		t.Errorf("a list is a %T", s.People[0].Values["tea"])
	}
	for name, change := range map[string][2]string{
		"site":                  {`"acme"`, `"evil.example/"`},
		"JSON":                  {`"total": 2,`, `"total": 2`},
		"unknown":               {`"total": 2,`, `"total": 2, "x": 1,`},
		"a person's id":         {`"id": "12", "values"`, `"id": "x", "values"`},
		"a person twice":        {`"id": "12", "values"`, `"id": "11", "values"`},
		"a row's id":            {`"id": "5"`, `"id": ""`},
		"a value":               {`"none": null`, `"none": 5`},
		"a list in a list":      {`["a", "b"]`, `[["a"]]`},
		"never":                 {`"none": null`, `"SSN": "000"`},
		"a column never":        {`"date": "2020-01-01"`, `"sin": "1"`},
		"a table never":         {`"rows": {"jobInfo"`, `"rows": {"employeeCreditCards"`},
		"a table that isn't":    {`"rows": {"jobInfo"`, `"rows": {"other"`},
		"a field without a key": {`"key": "12"`, `"key": ""`},
		"a choice twice":        {`"type": "text", "listed": true, "options": null`, `"type": "list", "listed": true, "options": [{"id": "1", "name": "A", "archived": false}, {"id": "1", "name": "B", "archived": false}]`},
		"a field twice":         {`"key": "12"`, `"key": "1"`},
		"a control character":   {`"Noor"`, `"No\u0000or"`},
	} {
		text := strings.Replace(small, change[0], change[1], 1)
		if text == small {
			t.Fatalf("%s changes nothing", name)
		}
		var known *httpapi.Error
		if _, err := readSnapshot([]byte(text)); !errors.As(err, &known) || known.Status != 400 || known.Fields["reason"] != "snapshot" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s, err := readSnapshot([]byte(strings.Replace(small, `"person": "11"`, `"person": "99"`, 1))); err != nil || s.strangers != 1 || len(s.Rows["jobInfo"]) != 0 {
		t.Errorf("a row of somebody who didn't come: %v", err)
	}
	row := `{"id": "5", "person": "11", "values": {"date": "2020-01-01"}}`
	if _, err := readSnapshot([]byte(strings.Replace(small, row, row+","+row, 1))); err == nil {
		t.Error("a row is there twice")
	}
	var many Snapshot
	if err := json.Unmarshal([]byte(small), &many); err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		p := many.People[0]
		p.ID = fmt.Sprint(1000 + i)
		many.People = append(many.People, p)
	}
	text, _ := json.Marshal(many)
	var known *httpapi.Error
	if _, err := readSnapshot(text); !errors.As(err, &known) || known.Fields["reason"] != "people" {
		t.Errorf("2002 people: %v", err)
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	ctx, db := t.Context(), storetest.New(t)
	viewer := func(role string) *access.Viewer {
		t.Helper()
		id, err := auth.AddUser(ctx, db, auth.User{Email: role + "@example.com", Name: role, Administrator: strings.HasPrefix(role, "admin")}, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		if role == "hr" {
			if _, err := db.Exec(ctx, "INSERT INTO role_members (role_id, user_id) SELECT id, $1::uuid FROM roles WHERE name = 'HR'", id); err != nil {
				t.Fatal(err)
			}
		}
		v, err := access.Load(ctx, db, auth.User{ID: id, Administrator: strings.HasPrefix(role, "admin")}, "2026-06-15")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	field := func(key, name, kind string) string {
		return fmt.Sprintf(`{"key": %q, "name": %q, "label": %q, "type": %q, "listed": true, "options": null, "never": %v}`, key, name, name, kind, name == "ssn")
	}
	text := `{"site": "acme", "total": 4, "fields": [` + strings.Join([]string{field("1", "firstName", "text"), field("2", "lastName", "text"), field("3", "address1", "text"),
		field("4", "dateOfBirth", "date"), field("5", "age", "int"), field("6", "ssn", "ssn"), field("7", "7", "list"), field("8", "customThing", "hologram"), field("9", "jobTitle", "list"),
		field("10", "teamId", "int"), field("11", "team", "text"), field("12", "displayName", "text"), field("13", "customBudget", "currency")}, ",") + `],
	"tables": [
		{"name": "jobInfo", "label": "Job info", "dated": true, "never": false, "columns": [` + strings.Join([]string{field("100", "date", "date"), field("101", "jobTitle", "list"), field("102", "reportsTo", "employee"), field("103", "teams", "multilist")}, ",") + `]},
		{"name": "compensation", "label": "Compensation", "dated": false, "never": false, "columns": [` + strings.Join([]string{field("110", "effectiveDate", "date"), field("111", "rate", "currency"), field("112", "type", "list"), field("113", "payPer", "list"), field("114", "comment", "text"), field("115", "overtimeRate", "currency")}, ",") + `]},
		{"name": "employmentStatus", "label": "Employment status", "dated": true, "never": false, "columns": [` + strings.Join([]string{field("120", "date", "date"), field("121", "status", "list"), field("122", "terminationTypeId", "list"), field("123", "terminationReasonId", "list"), field("124", "comment", "text")}, ",") + `]},
		{"name": "employeeEducation", "label": "Employee education", "dated": false, "never": false, "columns": [` + strings.Join([]string{field("130", "college", "text"), field("131", "ssn", "ssn"), field("132", "site", "url")}, ",") + `]},
		{"name": "customReviews", "label": "Reviews", "dated": true, "never": false, "columns": [` + strings.Join([]string{field("140", "date", "date"), field("141", "grade", "list")}, ",") + `]},
		{"name": "employeeCreditCards", "label": "Cards", "dated": false, "never": true, "columns": []}],
	"people": [
		{"id": "1", "values": {"firstName": "Noor", "lastName": "Haddad", "address1": "Quay", "dateOfBirth": null, "status": "Active", "7": null, "customThing": "x", "team": "A", "customBudget": "5.00 USD"}, "held": []},
		{"id": "2", "values": {"firstName": "Ivo", "lastName": "Marin", "dateOfBirth": "1990-01-01", "status": "Inactive", "7": "Oolong", "customThing": null, "team": "B", "customBudget": null}, "held": ["address1"]},
		{"id": "3", "values": {"address1": null, "dateOfBirth": null, "team": null}, "held": ["firstName", "lastName", "status"]}],
	"rows": {"compensation": [{"id": "1", "person": "1", "values": {"effectiveDate": "2020-01-01", "rate": "1.00 USD", "type": "Salary", "payPer": "Year", "comment": null, "overtimeRate": null}},
		{"id": "2", "person": "2", "values": {"effectiveDate": "2020-01-01", "type": "Salary", "payPer": "Year", "comment": "x", "overtimeRate": null}}], "jobInfo": []}, "more": {"compensation": ["payGrade"]}}`
	s, err := readSnapshot([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	r := report(viewer("admin"), s, nil)
	if got := fmt.Sprint(r.People, r.Left, r.NoName, r.NoStatus, r.NotCame, r.NotHere); got != "3 1 1 1 1 [timeOff files]" {
		t.Errorf("people = %s", got)
	}
	said := func(all []FieldReport) string {
		var lines []string
		for _, f := range all {
			lines = append(lines, strings.TrimSpace(fmt.Sprint(f.Name, " ", f.People, "/", f.Missing, " ", f.Out)))
		}
		return strings.Join(lines, "; ")
	}
	want := "firstName 2/1; lastName 2/1; address1 1/1; dateOfBirth 1/0; age 0/0 derived; ssn 0/0 never; 7 1/1; customThing 1/1 type; jobTitle 0/0 table; teamId 0/0 derived; team 2/0; displayName 0/0 derived; customBudget 1/1"
	if got := said(r.Fields); got != want {
		t.Errorf("fields = %s\nwant %s", got, want)
	}
	var tables []string
	for _, one := range r.Tables {
		tables = append(tables, strings.TrimSpace(fmt.Sprint(one.Name, " ", one.Rows, " ", one.Out, " [", said(one.Columns), "] ", one.More)))
	}
	if got, want := strings.Join(tables, "\n"), `jobInfo 0  [date 0/0; jobTitle 0/0; reportsTo 0/0; teams 0/0 place] []
compensation 2  [effectiveDate 2/0; rate 1/1; type 2/0; payPer 2/0; comment 1/0; overtimeRate 0/0 place] [payGrade]
employmentStatus 0  [date 0/0; status 0/0; terminationTypeId 0/0; terminationReasonId 0/0; comment 0/0] []
employeeEducation 0  [college 0/0; ssn 0/0 never; site 0/0] []
customReviews 0  [date 0/0; grade 0/0] []
employeeCreditCards 0 never [] []`; got != want {
		t.Errorf("tables = %s\nwant %s", got, want)
	}
	if !r.Gaps {
		t.Error("there are gaps")
	}
	pairs := func(all map[string]string) string {
		var text []string
		for _, key := range slices.Sorted(maps.Keys(all)) {
			text = append(text, key+"="+all[key])
		}
		return strings.Join(text, " ")
	}
	if got, want := pairs(r.Suggested.Fields), "1=firstName 10= 11=new 12= 13=new 2=lastName 3=address1 4=birthDate 5= 6= 7=new 8= 9="; got != want {
		t.Errorf("suggested = %s\nwant %s", got, want)
	}
	choice := func(r Report, name string) string {
		c := r.Suggested.Tables[name]
		return strings.TrimSpace(c.To + " " + c.Label + " " + c.Kind + " " + pairs(c.Columns))
	}
	for name, want := range map[string]string{
		"jobInfo":             "jobInfo   100=date 101=jobTitle 102=reportsTo 103=",
		"compensation":        "compensation   110=date 111=rate 112=type 113=paidPer 114=comment 115=",
		"employmentStatus":    "employmentStatus   120=date 121=employmentStatus 122=terminationType 123=terminationReason 124=comment",
		"employeeEducation":   "new Employee education grid 130=new 131= 132=new",
		"customReviews":       "new Reviews history 140=date 141=new",
		"employeeCreditCards": "",
	} {
		if got := choice(r, name); got != want {
			t.Errorf("%s = %s\nwant %s", name, got, want)
		}
	}

	hr := report(viewer("hr"), s, nil)
	if got, want := pairs(hr.Suggested.Fields), "1=firstName 10= 11= 12= 13= 2=lastName 3=address1 4=birthDate 5= 6= 7= 8= 9="; got != want {
		t.Errorf("suggested to HR = %s\nwant %s", got, want)
	}
	if got := hr.Fields[6].Out + " " + hr.Tables[4].Out + " " + choice(hr, "customReviews") + choice(hr, "compensation"); got != "admin admin compensation   110=date 111=rate 112=type 113=paidPer 114=comment 115=" {
		t.Errorf("HR gets %s", got)
	}

	// What was made in an earlier import is suggested again, also under another name.
	if _, err := db.Exec(ctx, `INSERT INTO custom_fields (name, label, type) VALUES ('custom_tea', 'Tea', 'list');
		INSERT INTO custom_tables (name, label, kind) VALUES ('custom_table_reviews', 'Our reviews', 'grid');
		INSERT INTO custom_table_fields (table_id, name, alias, label, type) SELECT id, 'custom_t1_grade', 'grade', 'Grade', 'list' FROM custom_tables`); err != nil {
		t.Fatal(err)
	}
	noted := map[string]string{"field/7": "custom_tea", "field/13": "custom_gone", "table/customReviews": "custom_table_reviews", "column/customReviews/141": "grade"}
	again := report(viewer("admin2"), s, func(kind, source string) string { return noted[kind+"/"+source] })
	if got := again.Suggested.Fields["7"] + " " + again.Suggested.Fields["13"] + " " + choice(again, "customReviews"); got != "custom_tea new custom_table_reviews   140= 141=grade" {
		t.Errorf("the second time = %s", got)
	}
}

// Many days to come don't make it slow: with a full search for each it would be 100 million steps.
func TestCirclesOnManyDays(t *testing.T) {
	t.Parallel()
	var all []*jobRow
	for i := range int64(2000) {
		for n := range int64(5) {
			id := i*5 + n
			all = append(all, &jobRow{id: id + 1, employee: i + 1, starts: fmt.Sprintf("%04d-01-01", 3000+id%5*1000+i), to: i, theirs: true})
		}
	}
	all[0].to = 0
	steps := breakCircles(all, "2026-01-01")
	if steps > 200_000 {
		t.Errorf("%d steps", steps)
	}
	// The first of the company reports to the last from the last day on.
	all[4].to = 2000
	breakCircles(all, "2026-01-01")
	refused := 0
	for _, j := range all {
		if j.problem != "" {
			refused++
		}
	}
	if refused == 0 || refused > 2 {
		t.Errorf("%d are refused", refused)
	}
}

// Two rows on one day with the same manager are still a change since the day before.
func TestCircleOfTwoOnADay(t *testing.T) {
	t.Parallel()
	all := []*jobRow{
		{id: 1, employee: 1, starts: "2020-01-01", manager: 2, to: 2},
		{id: 2, employee: 2, starts: "2030-01-01", to: 1, theirs: true},
		{id: 3, employee: 2, starts: "2030-01-01", to: 1, theirs: true},
	}
	breakCircles(all, "2026-01-01")
	if all[2].to != 0 || all[2].problem != "managerCircle" {
		t.Errorf("the last row is %+v", all[2])
	}
}
