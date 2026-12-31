package server

import (
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/imports"
)

// office signs in somebody who may add employees and edit only these fields of everyone.
func (s *site) office(names ...string) *client {
	s.t.Helper()
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	if _, err := s.db.Exec(s.t.Context(), `WITH r AS (INSERT INTO roles (name, permissions) VALUES ('Office', '{employees.add}') RETURNING id),
		m AS (INSERT INTO role_members (role_id, user_id) SELECT r.id, u.id FROM r, users u WHERE u.email = 'rosa@example.com')
		INSERT INTO role_access (role_id, scope, field, level) SELECT r.id, 'everyone', f, 'edit' FROM r, unnest($1::text[]) f`, names); err != nil {
		s.t.Fatal(err)
	}
	return s.signIn("rosa@example.com")
}

func TestAccountStatusAccess(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = nil
	fake.People[0]["status"], fake.People[0]["terminationDate"] = "Inactive", "2022-05-31"
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "employmentStatus 2022-05-31 added")
	rosa := s.office("firstName", "lastName", "employeeNumber")
	fake.People[0]["status"], fake.People[0]["terminationDate"] = "Active", nil
	read := readAll(rosa)
	r := bring(rosa, read, suggested(rosa, read), "0+ 0~ 1= 0-; 1 Noor Haddad same")
	equal(t, "nothing told", rowsTold(r, 0), "")
	equal(t, "still away", s.value(ada, s.idOf("1"), "status"), "Inactive")
	// What is said about who left doesn't depend on what is here.
	fake.People[0]["status"] = "Inactive"
	read = readAll(rosa)
	foresee(rosa, read, suggested(rosa, read), "0+ 0~ 0= 1-; 1 Noor Haddad leftOut !status:leftSince:Inactive")
}

func TestAccountForgedTable(t *testing.T) {
	t.Parallel()
	fake := workshop()
	s, ada, _ := newAccount(t, fake)
	rosa := s.office("firstName", "lastName", "employeeNumber")
	read := readAll(ada)
	for i := range read.Tables {
		read.Tables[i].Label = ""
	}
	with := onlyPeople(rosa, read)
	with.Tables["customKit"] = imports.TableChoice{To: "new", Label: "Mine", Kind: "grid", Columns: map[string]string{"150": "new"}}
	account(rosa, 403, "/preview", read, with)
}

func TestAccountManagerReplaced(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:1]
	fake.People = append(fake.People, person("12", "Ivo", "Marin", nil))
	row := job("501", "2020-01-06", "Designer", "Design")
	row["reportsTo"] = "Ivo Marin"
	fake.Rows = map[string][]object{"jobInfo": {row}}
	s, ada, _ := newAccount(t, fake)
	manager := func() string {
		return s.text("SELECT coalesce((SELECT first_name FROM employees WHERE id = manager_id), '-') FROM job_rows")
	}
	next(ada, "2+ 0~ 0= 0-; 1 Noor Haddad added; 2 Ivo Marin added", "jobInfo 2020-01-06 added")
	equal(t, "by name", manager(), "Ivo")
	// The same name isn't sure anymore, but it is still his.
	fake.People = append(fake.People, person("13", "Pia", "Holm", nil))
	fake.Hide("13", "lastName")
	next(ada, "0+ 0~ 2= 1-; 1 Noor Haddad same; 2 Ivo Marin same; 3 Pia leftOut !lastName:nameHidden:", "jobInfo 2020-01-06 same !supervisor:managerUnsure")
	equal(t, "still", manager(), "Ivo")
	fake.ShowAll()

	// A row that is left out keeps its manager too.
	row["date"], row["reportsToId"] = nil, "13"
	next(ada, "1+ 0~ 2= 0-; 1 Noor Haddad same; 2 Ivo Marin same; 3 Pia Holm added", "jobInfo leftOut !date:noDay")
	equal(t, "left out", manager(), "Ivo")
	// Somebody else, whom we don't know, isn't Ivo.
	row["date"], row["reportsToId"] = "2020-01-06", "99"
	next(ada, "0+ 1~ 2= 0-; 1 Noor Haddad changed; 2 Ivo Marin same; 3 Pia Holm same", "jobInfo 2020-01-06 changed supervisor:Ivo Marin>- !supervisor:managerUnknown")
	equal(t, "nobody", manager(), "-")
}

func TestAccountLeftButHere(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[2:3]
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "employmentStatus 2020-01-06 added")
	ada.want(200, "POST", people+"/"+s.idOf("1")+"/tables/employmentStatus", `{"date":"2025-01-01","employmentStatus":"Part-Time"}`)
	fake.People[0]["status"], fake.People[0]["terminationDate"] = "Inactive", "2024-01-01"
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed !status:differs:Inactive", "employmentStatus 2024-01-01 added; employmentStatus 2025-01-01 onlyHere")
}

func TestAccountNowHere(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:1]
	rows := fake.Rows["jobInfo"][:1]
	fake.Rows["jobInfo"] = nil
	fake.People[0]["jobTitleName"], fake.People[0]["jobInformationEffectiveDate"] = "Lead", "2024-01-01"
	s, ada, _ := newAccount(t, fake)
	s.options(ada, "location", "Quay")
	noor := s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1"`)
	ada.want(200, "POST", people+"/"+noor+"/tables/jobInfo", `{"date":"2024-01-01","location":"Quay"}`)
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed hireDate:<nil>>2020-01-06", "jobInfo 2024-01-01 changed jobTitle:->Lead")
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "")
	// The real rows come, and what was here before stays.
	fake.Rows["jobInfo"] = rows
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "jobInfo 2020-01-06 added; jobInfo 2024-01-01 onlyHere")
	equal(t, "both", s.rowsOf(ada, noor, "jobInfo", "jobTitle", "location"), "2020-01-06 Designer <nil>; 2024-01-01 Lead Quay")
}

func TestAccountHireDateHidden(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:1]
	fake.Rows["jobInfo"] = nil
	fake.People[0]["jobTitleName"] = "Designer"
	fake.People[0]["hireDate"] = nil
	s, ada, _ := newAccount(t, fake)
	s.options(ada, "jobTitle", "Designer")
	s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1","hireDate":"2019-09-09"`)
	rosa := s.office("firstName", "lastName", "employeeNumber", "jobTitle", "department", "division", "location", "supervisor")
	read := readAll(rosa)
	r := account(rosa, 200, "/preview", read, suggested(rosa, read))
	equal(t, "without a day", rowsTold(r, 0), "jobInfo leftOut !date:noDay")
	if strings.Contains(plainJSON(r.body), "2019-09-09") {
		t.Error("Rosa learns the hire date")
	}
}

func TestAccountOtherSnapshot(t *testing.T) {
	t.Parallel()
	fake := workshop()
	_, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := everythingNew(ada, read)
	with.Seen = account(ada, 200, "/preview", read, with).at("digest").(string)
	read.Tables[4].Columns = append([]bamboohr.Field{}, read.Tables[4].Columns...)
	read.Tables[4].Columns[0].Label = "Something else"
	account(ada, 409, "", read, with)
}

func TestAccountPartOfRow(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[4:]
	kit := fake.Rows["customKit"][:1]
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "new:customKit added; new:customKit added")
	if _, err := s.db.Exec(t.Context(), `INSERT INTO custom_table_rows (table_id, employee_id, values) SELECT table_id, employee_id, v::jsonb FROM custom_table_rows, unnest('{"{\"item\":\"Bag\",\"given\":\"2020-01-01\"}","{\"item\":\"Bag\",\"given\":\"2021-01-01\"}"}'::text[]) v WHERE values->>'item' = 'Phone'`); err != nil {
		t.Fatal(err)
	}
	fake.Rows["customKit"] = append(kit[:1:1], object{"id": "903", "employeeId": "11", "customItem": "Bag"})
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "custom_table_custom_kit added; custom_table_custom_kit notReturned")
	equal(t, "bags", s.text("SELECT count(*)::text FROM custom_table_rows WHERE values->>'item' = 'Bag'"), "3")
}

func TestAccountBetween(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:1]
	fake.Rows["jobInfo"] = []object{job("501", "2023-01-01", "Designer", "Design"), job("502", "2028-01-01", "Head", "Design")}
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "jobInfo 2023-01-01 added; jobInfo 2028-01-01 added")
	for _, day := range []string{"2022-01-01", "2025-01-01"} {
		ada.want(200, "POST", people+"/"+s.idOf("1")+"/tables/jobInfo", `{"date":"`+day+`","department":"Design"}`)
	}
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same", "jobInfo 2025-01-01 onlyHere")
}

func TestAccountRetry(t *testing.T) {
	t.Parallel()
	s, ada, _ := newAccount(t, workshop())
	read := readAll(ada)
	with := everythingNew(ada, read)
	bring(ada, read, with, "1+ 0~ 0= 0-; 1 Noor Haddad added")
	count := func() string {
		return s.text("SELECT concat_ws(' ', (SELECT count(*) FROM custom_fields), (SELECT count(*) FROM custom_tables), (SELECT count(*) FROM custom_table_rows))")
	}
	before := count()
	// The answer was lost, and the page sends the same again.
	r := account(ada, 409, "", read, with)
	equal(t, "the new preview", told(reply{t, r.at("result")}), "0+ 0~ 1= 0-; 1 Noor Haddad same")
	with.Seen = r.at("result", "digest").(string)
	r = account(ada, 200, "", read, with)
	equal(t, "nothing twice", count(), before)
	equal(t, "nothing new", strings.Contains(plainJSON(r.body), `"made"`), false)
}

func TestAccountPartOfHistory(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables, fake.Rows = fake.Tables[1:2], nil
	fake.People[0]["payRate"], fake.People[0]["compensationEffectiveDate"] = object{"value": "60000.00", "currency": "EUR"}, "2025-01-01"
	fake.People[0]["payType"], fake.People[0]["paidPer"] = "Salary", "Year"
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "compensation 2025-01-01 added")
	// An earlier row can be seen, and the one that counts still can't.
	fake.Rows = map[string][]object{"compensation": {pay("601", "2022-01-01", "50000.00", "")}}
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "compensation 2022-01-01 added")
	equal(t, "still", s.value(ada, s.idOf("1"), "payRate"), "60000.00 EUR")
	fake.Rows["compensation"] = append(fake.Rows["compensation"], pay("602", "2025-01-01", "60000.00", ""))
	next(ada, "0+ 1~ 0= 0-; 1 Noor Haddad changed", "compensation 2025-01-01 added; compensation 2025-01-01 removed payRate:60000.00 EUR>- payType:Salary>- paidPer:Year>-")
	// Without the history, what the list says about today is still compared.
	fake.Rows = nil
	fake.People[0]["payRate"] = object{"value": "70000.00", "currency": "EUR"}
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same !payRate:differs:70000.00 EUR", "")
}

func TestAccountCircleByDay(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = fake.Tables[:1]
	fake.People = append(fake.People, person("12", "Ivo", "Marin", nil))
	by := func(id, person, day string, manager any) object {
		row := job(id, day, "Designer", "Design")
		row["employeeId"], row["reportsToId"] = person, manager
		return row
	}
	rows := []object{by("501", "11", "2020-01-01", "12"), by("502", "11", "2022-01-01", nil), by("503", "12", "2021-01-01", "11")}
	fake.Rows = map[string][]object{"jobInfo": rows}
	s, ada, _ := newAccount(t, fake)
	next(ada, "2+ 0~ 0= 0-; 1 Noor Haddad added; 2 Ivo Marin added", "jobInfo 2020-01-01 added; jobInfo 2022-01-01 added")
	rows[0]["date"] = "2023-01-01"
	read := readAll(ada)
	with := everythingNew(ada, read)
	for key, to := range with.Tables["jobInfo"].Columns {
		if to == "reportsTo" {
			with.Tables["jobInfo"].Columns[key] = ""
		}
	}
	bringAny(ada, read, with)
	equal(t, "managers", s.text(`SELECT count(manager_id)::text FROM (SELECT DISTINCT ON (employee_id) manager_id FROM job_rows ORDER BY employee_id, starts DESC, id DESC) j`), "1")
}

func TestAccountOnlyManager(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables, fake.Rows = fake.Tables[:1], nil
	fake.People = append(fake.People, person("12", "Ivo", "Marin", nil))
	fake.People[0]["reportsToId"], fake.People[0]["jobInformationEffectiveDate"] = "12", "2024-01-01"
	s, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := everythingNew(ada, read)
	for key, to := range with.Tables["jobInfo"].Columns {
		if to != "reportsTo" && to != "date" {
			with.Tables["jobInfo"].Columns[key] = ""
		}
	}
	bringAny(ada, read, with)
	equal(t, "manager", s.text("SELECT string_agg(e.first_name || ' ' || j.starts, ' ') FROM job_rows j JOIN employees e ON e.id = j.manager_id"), "Ivo 2024-01-01")
}

func TestAccountLinked(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = nil
	s, ada, _ := newAccount(t, fake)
	s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1","hireDate":"2020-01-06"`)
	read := readAll(ada)
	r := bring(ada, read, everythingNew(ada, read), "0+ 0~ 1= 0-; 1 Noor Haddad same")
	equal(t, "linked", r.at("linked"), true)
	read = readAll(ada)
	r = bring(ada, read, everythingNew(ada, read), "0+ 0~ 1= 0-; 1 Noor Haddad same")
	equal(t, "nothing to link", strings.Contains(plainJSON(r.body), `"linked"`), false)
	// The id finds her when nothing else does.
	fake.People[0]["employeeNumber"], fake.People[0]["lastName"] = "77", "Aziz"
	next(ada, "0+ 1~ 0= 0-; 1 Noor Aziz changed lastName:Haddad>Aziz employeeNumber:1>77", "")
}

func TestAccountLeftWithoutDay(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = nil
	fake.People[0]["status"], fake.People[0]["terminationDate"] = "Inactive", "2022-05-31"
	s, ada, _ := newAccount(t, fake)
	next(ada, "1+ 0~ 0= 0-; 1 Noor Haddad added", "employmentStatus 2022-05-31 added")
	ada.want(200, "POST", people+"/"+s.idOf("1")+"/tables/employmentStatus", `{"date":"2025-01-01","employmentStatus":"Full-Time"}`)
	fake.Hide("11", "terminationDate")
	next(ada, "0+ 0~ 1= 0-; 1 Noor Haddad same !status:differs:Inactive", "")
}

// bringAny imports without looking at the numbers.
func bringAny(c *client, read any, with *imports.AccountChoices) {
	c.site.t.Helper()
	with.Seen, _ = account(c, 200, "/preview", read, with).at("digest").(string)
	account(c, 200, "", read, with)
}
