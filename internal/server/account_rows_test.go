package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/bamboohr/bamboohrtest"
	"github.com/occupysaas/serenehr/internal/imports"
)

// workshop is an account with one person and every kind of table.
func workshop() *bamboohrtest.Fake {
	fake := acme()
	column := func(id int, name, kind, alias string) object {
		return object{"id": id, "name": name, "type": kind, "alias": alias}
	}
	fake.Fields = append(fake.Fields[:2:2], fake.Fields[3], fake.Fields[5])
	fake.Lists = fake.Lists[1:]
	fake.Tables = append(fake.Tables[:3:3], object{"alias": "customReviews", "fields": []object{column(140, "Date", "date", "date"), column(141, "Grade", "list", "customGrade")}},
		object{"alias": "customKit", "fields": []object{column(150, "Item", "text", "customItem"), column(151, "Given", "date", "customGiven")}})
	fake.People = []object{person("11", "Noor", "Haddad", object{"employeeNumber": "1", "hireDate": "2020-01-06"})}
	fake.Rows = map[string][]object{
		"jobInfo": {job("501", "2020-01-06", "Designer", "Design"), job("502", "2021-01-01", "Designer", "Design"), job("503", "2027-01-01", "Head", "Design"),
			job("505", "2022-01-01", "Lead", "Design"), job("504", "2022-01-01", "Lead", "Print")},
		"compensation":     {pay("601", "2020-01-06", "50000.00", "Start"), pay("602", "", "51000.00", ""), pay("603", "2021-01-01", "", "")},
		"employmentStatus": {status("701", "2020-01-06", "Full-Time")},
		"customReviews":    {{"id": "801", "employeeId": "11", "date": "2023-01-01", "customGrade": "A"}},
		"customKit":        {{"id": "901", "employeeId": "11", "customItem": "Laptop", "customGiven": "2020-02-02"}, {"id": "902", "employeeId": "11", "customItem": "Phone", "customGiven": nil}},
	}
	return fake
}

func job(id, day, title, department string) object {
	return object{"id": id, "employeeId": "11", "date": day, "jobTitle": title, "department": department, "division": nil, "location": nil, "reportsTo": nil}
}

func pay(id, day, rate, comment string) object {
	return object{"id": id, "employeeId": "11", "date": day, "rate": object{"value": rate, "currency": "EUR"}, "type": "Salary", "paidPer": "Year", "exempt": nil, "reason": nil, "comment": comment}
}

func status(id, day, name string) object {
	return object{"id": id, "employeeId": "11", "date": day, "employmentStatus": name, "comment": nil}
}

// everythingNew are the suggested choices, with whatever is unclear added.
func everythingNew(c *client, read any) *imports.AccountChoices {
	c.site.t.Helper()
	with := suggested(c, read)
	for _, u := range again[[]imports.Unclear](c.site.t, account(c, 200, "/preview", read, with).at("unclear")) {
		add(with, u.Field, u.Value)
	}
	return with
}

// rowsTold is what happens to the rows of a person.
func rowsTold(r reply, at int) string {
	r.t.Helper()
	text := func(v *string) string {
		if v == nil {
			return "-"
		}
		return *v
	}
	var all []string
	for _, row := range again[imports.Person](r.t, r.at("people", at)).Rows {
		line := strings.Join(strings.Fields(row.Table+" "+row.Date+" "+row.What), " ")
		if row.What != "added" {
			for _, c := range row.Changes {
				line += " " + c.Field + ":" + text(c.From) + ">" + text(c.To)
			}
		}
		for _, p := range row.Problems {
			line += " !" + p.Field + ":" + p.Code
		}
		all = append(all, line)
	}
	return strings.Join(all, "; ")
}

// next reads the account again and imports it with what is suggested then.
func next(c *client, want, rows string) reply {
	c.site.t.Helper()
	read := readAll(c)
	r := bring(c, read, everythingNew(c, read), want)
	equal(c.site.t, "rows", rowsTold(r, 0), rows)
	return r
}

func TestAccountRows(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Hide("", "compensation.comment")
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "jobInfo 2020-01-06 added; jobInfo 2021-01-01 added; jobInfo 2022-01-01 added; jobInfo 2022-01-01 added; jobInfo 2027-01-01 added; "+
		"compensation leftOut !date:noDay; compensation 2020-01-06 added; compensation 2021-01-01 leftOut !payRate:noValue; employmentStatus 2020-01-06 added; "+
		"new:customReviews 2023-01-01 added; new:customKit added; new:customKit added")
	noor := s.idOf("1")
	equal(t, "jobs", s.rowsOf(ada, noor, "jobInfo", "jobTitle", "department"), "2020-01-06 Designer Design; 2021-01-01 Designer Design; 2022-01-01 Lead Print; 2022-01-01 Lead Design; 2027-01-01 Head Design")
	equal(t, "now", spaced(s.value(ada, noor, "jobTitle"), s.value(ada, noor, "department"), s.value(ada, noor, "status")), "Lead Design Active")
	equal(t, "pay", s.rowsOf(ada, noor, "compensation", "rate", "type", "comment"), "2020-01-06 50000.00 EUR Salary <nil>")
	equal(t, "reviews", s.rowsOf(ada, noor, "custom_table_custom_reviews", "grade"), "2023-01-01 A")
	equal(t, "kit", s.rowsOf(ada, noor, "custom_table_custom_kit", "item", "given"), "<nil> Laptop 2020-02-02; <nil> Phone <nil>")
	equal(t, "archived", s.text("SELECT string_agg(name || archived, ' ' ORDER BY name) FROM list_options WHERE list = 'department'"), "Designfalse Printtrue")

	before := s.tables()
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "compensation leftOut !date:noDay; compensation 2021-01-01 leftOut !payRate:noValue")
	equal(t, "nothing written", s.tables(), bump(t, before, "imports"))
}

func TestAccountRowsAgain(t *testing.T) {
	t.Parallel()
	fake := workshop()
	s, ada, _ := newAccount(t, fake)
	fake.Rows["compensation"] = fake.Rows["compensation"][:1]
	fake.Rows["jobInfo"] = []object{job("501", "2020-01-06", "Designer", "Design"), job("502", "2022-01-01", "A", "Design"), job("503", "2022-01-01", "B", "Design"), job("504", "2022-01-01", "C", "Design")}
	read := readAll(ada)
	bring(ada, read, everythingNew(ada, read), "1+ 0~ 0= 0-; 1 Noor Haddad added")
	noor := s.idOf("1")
	same := func(name string) {
		t.Helper()
		next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "")
		t.Log(name)
	}
	same("nothing changed")

	// The middle one of a day is deleted here. It comes back, and the last one still counts.
	if _, err := s.db.Exec(t.Context(), "DELETE FROM job_rows WHERE job_title_id = (SELECT id FROM list_options WHERE name = 'B')"); err != nil {
		t.Fatal(err)
	}
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2022-01-01 added")
	equal(t, "in order", s.rowsOf(ada, noor, "jobInfo", "jobTitle"), "2020-01-06 Designer; 2022-01-01 A; 2022-01-01 B; 2022-01-01 C")
	same("in order")

	// Corrected, moved, emptied and added there.
	fake.Rows["jobInfo"][1] = job("502", "2021-05-05", "A", "Print")
	fake.Rows["compensation"][0] = pay("601", "2020-01-06", "52000.00", "")
	fake.Rows["compensation"] = append(fake.Rows["compensation"], pay("604", "2023-01-01", "60000.00", "Raise"))
	fake.Rows["customKit"][1]["customItem"] = "Old phone"
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2021-05-05 changed date:2022-01-01>2021-05-05 department:Design>Print; "+
		"compensation 2020-01-06 changed payRate:50000.00 EUR>52000.00 EUR compensationComment:Start>-; compensation 2023-01-01 added; "+
		"custom_table_custom_kit changed custom_t"+s.text("SELECT id::text FROM custom_tables WHERE name = 'custom_table_custom_kit'")+"_item:Phone>Old phone")
	equal(t, "jobs", s.rowsOf(ada, noor, "jobInfo", "jobTitle", "department"), "2020-01-06 Designer Design; 2021-05-05 A Print; 2022-01-01 B Design; 2022-01-01 C Design")
	equal(t, "what it said", s.text("SELECT before->>'rate' || ' ' || (before->>'comment') FROM history_changes WHERE table_name = 'compensation'"), "50000.00 EUR Start")
	entry := s.text("SELECT string_agg(l::text, ' ') FROM log l WHERE action = 'view'")
	equal(t, "the old pay was opened", strings.Contains(entry, "payRate"), true)
	same("corrected")

	// Changed here: BambooHR's counts. A row that is gone there stays.
	if _, err := s.db.Exec(t.Context(), "UPDATE pay_rows SET rate = 1.00 WHERE rate = 60000"); err != nil {
		t.Fatal(err)
	}
	fake.Rows["jobInfo"] = fake.Rows["jobInfo"][:3]
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2022-01-01 notReturned; compensation 2023-01-01 changed payRate:1.00 EUR>60000.00 EUR")
	equal(t, "it stays", s.rowsOf(ada, noor, "jobInfo", "jobTitle"), "2020-01-06 Designer; 2021-05-05 A; 2022-01-01 B; 2022-01-01 C")

	// A hidden column or table takes nothing.
	fake.Hide("", "compensation.rate")
	fake.Hide("", "jobInfo.department")
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "jobInfo 2022-01-01 notReturned")
	fake.ShowAll()
	fake.Rows["customReviews"] = nil
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "jobInfo 2022-01-01 notReturned")

	// Somebody added the same by hand, before it came from there.
	if _, err := s.db.Exec(t.Context(), `INSERT INTO custom_table_rows (table_id, employee_id, values) SELECT id, $1::bigint, '{"item": "Bag"}' FROM custom_tables WHERE name = 'custom_table_custom_kit'`, noor); err != nil {
		t.Fatal(err)
	}
	fake.Rows["customKit"] = append(fake.Rows["customKit"], object{"id": "903", "employeeId": "11", "customItem": "Bag", "customGiven": nil})
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "jobInfo 2022-01-01 notReturned")
	equal(t, "one bag", s.text("SELECT count(*)::text FROM custom_table_rows WHERE values->>'item' = 'Bag'"), "1")
	fake.Rows["customKit"][2]["customItem"] = "Backpack"
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2022-01-01 notReturned; "+
		"custom_table_custom_kit changed custom_t"+s.text("SELECT id::text FROM custom_tables WHERE name = 'custom_table_custom_kit'")+"_item:Bag>Backpack")
}

func TestAccountAfterFile(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:3]
	fake.Rows["jobInfo"] = []object{job("501", "2020-01-06", "Designer", "Design"), job("502", "2022-01-01", "Lead", "Design")}
	fake.Rows["compensation"] = fake.Rows["compensation"][:1]
	s, ada, _ := newAccount(t, fake)
	upload(ada, 200, "/columns", "Employee #\n1\n", nil)
	file := "Employee #,First name,Last name,Hire date,Job title,Job since\n1,Noor,Haddad,2020-01-06,Junior,2020-01-06\n"
	yes := map[string]any{"jobTitle": map[string]any{"Junior": map[string]any{"add": true}, "Boss": map[string]any{"add": true}}}
	imported(ada, file, choices{"values": yes}, "1+ 0~ 0= 0-; 2 Noor Haddad added")
	imported(ada, "Employee #,Job title\n1,Boss\n", choices{"values": yes}, "0+ 1~ 0= 0-; 2 Noor Haddad changed jobTitle:Junior>Boss")
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2020-01-06 changed jobTitle:Junior>Designer department:->Design; jobInfo 2022-01-01 added; jobInfo 2026-06-15 onlyHere; "+
		"compensation 2020-01-06 added; employmentStatus 2020-01-06 added")
	equal(t, "no row twice", s.rowsOf(ada, s.idOf("1"), "jobInfo", "jobTitle"), "2020-01-06 Designer; 2022-01-01 Lead; 2026-06-15 Boss")
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "jobInfo 2026-06-15 onlyHere")
}

func TestAccountLeft(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[2:3]
	s, ada, _ := newAccount(t, fake)
	who := func(id, name, state string, more object) object {
		one := person(id, name, "Marin", object{"employeeNumber": id, "status": state, "hireDate": "2020-01-01"})
		for k, v := range more {
			one[k] = v
		}
		return one
	}
	row := func(id, employee, day, name string) object {
		one := status(id, day, name)
		one["employeeId"] = employee
		return one
	}
	fake.People = []object{who("1", "Gone", "Inactive", object{"terminationDate": "2022-05-31"}), who("2", "Only", "Inactive", object{"terminationDate": "2023-05-31"}), who("3", "Unknown", "Inactive", nil), who("4", "Back", "Active", nil),
		who("5", "Ada", "Active", object{"workEmail": "ada@example.com"})}
	fake.Rows = map[string][]object{"employmentStatus": {row("1", "1", "2020-01-01", "Full-Time"), row("2", "1", "2022-05-31", "Terminated"), row("3", "2", "2020-01-01", "Full-Time"), row("4", "3", "2020-01-01", "Full-Time"),
		row("5", "4", "2020-01-01", "Full-Time"), row("6", "4", "2021-01-01", "Terminated"), row("7", "4", "2022-01-01", "Part-Time"), row("8", "5", "2019-01-01", "Terminated"), row("9", "5", "2020-01-01", "Full-Time")}}
	read := readAll(ada)
	with := everythingNew(ada, read)
	r := bring(ada, read, with, "4+ 0~ 0= 1-; 1 Gone Marin added; 2 Only Marin added; 3 Unknown Marin leftOut !status:leftSince:Inactive; 4 Back Marin added; 5 Ada Marin added")
	equal(t, "only the last day", rowsTold(r, 1), "employmentStatus 2020-01-01 added; employmentStatus 2023-05-31 added")
	for number, want := range map[string]string{"1": "Inactive 2022-05-31", "2": "Inactive 2023-05-31", "4": "Active <nil>", "5": "Active <nil>"} {
		id := s.idOf(number)
		equal(t, number, spaced(s.value(ada, id, "status"), s.value(ada, id, "terminationDate")), want)
	}
	equal(t, "nobody of them is left over", s.text("SELECT count(*)::text FROM employees"), "4")

	// The last day was corrected, and then the real row came.
	fake.People = fake.People[1:2]
	fake.People[0]["terminationDate"] = "2023-06-30"
	next(ada, "0+ 1~ 0= 0-; 1 Only Marin changed", "employmentStatus 2023-06-30 changed date:2023-05-31>2023-06-30")
	fake.Rows["employmentStatus"] = append(fake.Rows["employmentStatus"][2:3:3], row("20", "2", "2023-06-29", "Terminated"))
	next(ada, "0+ 1~ 0= 0-; 1 Only Marin changed", "employmentStatus 2023-06-29 added; employmentStatus 2023-06-30 removed employmentHistoryStatus:Terminated>-")
	equal(t, "the real one", s.value(ada, s.idOf("2"), "terminationDate"), "2023-06-29")
	next(ada, "0+ 0~ 1= 0-; 1 Only Marin same", "")
}

func TestAccountNoHistory(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[1:3]
	fake.People[0]["payRate"], fake.People[0]["payType"], fake.People[0]["paidPer"], fake.People[0]["compensationEffectiveDate"] = "70000.00 EUR", "Salary", "Year", "2024-01-01"
	rows := fake.Rows["compensation"][:1]
	fake.Rows["compensation"] = nil
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "compensation 2024-01-01 added; employmentStatus 2020-01-06 added")
	noor := s.idOf("1")
	equal(t, "today's", s.rowsOf(ada, noor, "compensation", "rate"), "2024-01-01 70000.00 EUR")
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "")
	fake.People[0]["payRate"] = "71000.00 EUR"
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "compensation 2024-01-01 changed payRate:70000.00 EUR>71000.00 EUR")

	// The key sees the history now, which says something else than the list.
	fake.Rows["compensation"] = rows
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed !payRate:differs:71000.00 EUR", "compensation 2020-01-06 added; compensation 2024-01-01 removed payRate:71000.00 EUR>- payType:Salary>- paidPer:Year>-")
	equal(t, "the history", s.rowsOf(ada, noor, "compensation", "rate"), "2020-01-06 50000.00 EUR")
	fake.Rows["compensation"] = nil
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "")
	equal(t, "still", s.rowsOf(ada, noor, "compensation", "rate"), "2020-01-06 50000.00 EUR")
}

func TestAccountRowsAccess(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[1:3]
	fake.Rows["compensation"] = fake.Rows["compensation"][:1]
	s, ada, _ := newAccount(t, fake)
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1","payRate":"99","payType":"Hourly","paidPer":"Hour"`)
	if _, err := s.db.Exec(t.Context(), `WITH u AS (SELECT id FROM users WHERE email = 'rosa@example.com'), r AS (INSERT INTO roles (name, permissions) VALUES ('Office', '{employees.add}') RETURNING id),
		m AS (INSERT INTO role_members (role_id, user_id) SELECT r.id, u.id FROM roles r, u WHERE false UNION ALL SELECT r.id, u.id FROM r, u)
		INSERT INTO role_access (role_id, scope, field, level) SELECT r.id, 'everyone', f, 'edit' FROM r, unnest('{firstName,lastName,employeeNumber,hireDate,employmentHistoryStatus,terminationType,terminationReason,employmentStatusComment}'::text[]) f`); err != nil {
		t.Fatal(err)
	}
	rosa := s.signIn("rosa@example.com")
	read := readAll(rosa)
	hers := suggested(rosa, read)
	if text := plainJSON(account(rosa, 200, "/report", read, nil).at("ours")); strings.Contains(text, "payRate") || !strings.Contains(text, "employmentStatus") {
		t.Errorf("Rosa can match with %s", text)
	}
	equal(t, "pay isn't suggested", hers.Tables["compensation"].To, "")
	r := account(rosa, 200, "/preview", read, hers)
	equal(t, "without pay", rowsTold(r, 0), "employmentStatus 2020-01-06 added")
	if text := fmt.Sprint(r.body); strings.Contains(text, "50000") || strings.Contains(text, "99") {
		t.Errorf("Rosa sees pay: %s", text)
	}
	account(rosa, 403, "/preview", read, suggested(ada, read))
}
