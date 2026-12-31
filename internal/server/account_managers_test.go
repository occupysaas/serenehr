package server

import (
	"strings"
	"testing"
)

func TestAccountManagers(t *testing.T) {
	t.Parallel()
	fake := workshop()
	fake.Tables = append(fake.Tables[:1:1], object{"alias": "customMentors", "fields": []object{{"id": 160, "name": "Mentor", "type": "employee", "alias": "customMentor"}}})
	fake.Lists = nil
	fake.Fields = append(fake.Fields, object{"id": 4344, "name": "Buddy", "type": "employee", "alias": "customBuddy"})
	s, ada, _ := newAccount(t, fake)
	// Our ids 1 to 3 are other people than BambooHR's.
	for _, name := range []string{"One", "Two", "Three"} {
		s.hire(ada, name, "Local", "")
	}
	who := func(id, first, last string, more object) object {
		one := person(id, first, last, object{"employeeNumber": "n" + id, "hireDate": "2020-01-01"})
		for k, v := range more {
			one[k] = v
		}
		return one
	}
	row := func(id, employee, day string, more object) object {
		one := object{"id": id, "employeeId": employee, "date": day, "jobTitle": nil, "reportsTo": nil}
		for k, v := range more {
			one[k] = v
		}
		return one
	}
	by := func(id string) object { return object{"reportsToId": id} }
	named := func(name string) object { return object{"reportsTo": name} }
	fake.People = []object{
		who("1", "Top", "Boss", nil),
		who("2", "Mid", "Lead", object{"reportsToId": "1", "customBuddy": "3"}),
		who("3", "Sam", "Same", nil),
		who("4", "Sam", "Same", nil),
		who("5", "Work", "Er", object{"customBuddy": "99"}),
		who("6", "Old", "Timer", object{"status": "Inactive", "terminationDate": "2022-01-01"}),
		who("7", "Not", "Known", object{"status": "Inactive"}),
		who("8", "Swap", "A", nil), who("9", "Swap", "B", nil),
		who("10", "Ring", "A", nil), who("11", "Ring", "B", nil),
		who("12", "Later", "A", nil), who("13", "Later", "B", nil),
	}
	fake.Rows = map[string][]object{
		"jobInfo": {
			row("1", "1", "2020-01-01", nil),
			// The list has the id of today's manager, and a name says the earlier one.
			row("2", "2", "2020-01-01", named("Old Timer")), row("3", "2", "2021-01-01", named("Sam Same")),
			row("4", "5", "2020-01-01", by("2")), row("5", "5", "2021-01-01", named("Same, Sam")), row("6", "5", "2022-01-01", named("Nobody Here")), row("7", "5", "2023-01-01", by("7")),
			row("8", "5", "2024-01-01", named("Lead, Mid")), row("9", "5", "2025-01-01", nil),
			row("10", "8", "2020-01-01", by("9")), row("11", "9", "2020-01-01", nil), row("12", "8", "2022-01-01", nil), row("13", "9", "2022-01-01", by("8")),
			row("14", "10", "2020-01-01", by("11")), row("15", "11", "2020-01-01", by("10")),
			row("16", "12", "2020-01-01", by("13")), row("17", "13", "2020-01-01", nil), row("18", "13", "2027-01-01", by("12")),
			row("19", "3", "2020-01-01", by("3")),
		},
		"customMentors": {{"id": "1", "employeeId": "5", "customMentor": "1"}, {"id": "2", "employeeId": "5", "customMentor": "Sam Same"}},
	}
	managers := func(number string) string {
		return s.text(`SELECT coalesce(string_agg(to_char(j.starts, 'YYYY') || ' ' || coalesce(m.first_name || ' ' || m.last_name, '-'), '; ' ORDER BY j.starts, j.id), '')
			FROM job_rows j JOIN employees e ON e.id = j.employee_id LEFT JOIN employees m ON m.id = j.manager_id WHERE e.employee_number = $1`, number)
	}
	read := readAll(ada)
	with := everythingNew(ada, read)
	with.SameName = true
	r := account(ada, 200, "/preview", read, with)
	with.Seen = r.at("digest").(string)
	first := account(ada, 200, "", read, with)
	equal(t, "how many", spaced(first.at("added"), first.at("leftOut")), "12 1")
	for number, want := range map[string]string{
		"n1": "2020 -", "n2": "2020 Old Timer; 2021 Top Boss", "n5": "2020 Mid Lead; 2021 -; 2022 -; 2023 -; 2024 Mid Lead; 2025 -", "n8": "2020 Swap B; 2022 -", "n9": "2020 -; 2022 Swap A",
		"n10": "2020 -", "n11": "2020 -", "n12": "2020 Later B", "n13": "2020 -; 2027 -", "n3": "2020 -",
	} {
		equal(t, number, managers(number), want)
	}
	problems := func(at int) string {
		var some []string
		for _, one := range strings.Split(rowsTold(first, at), "; ") {
			if strings.Contains(one, "!") {
				some = append(some, one)
			}
		}
		return strings.Join(some, "; ")
	}
	equal(t, "why not", problems(4), "jobInfo 2021-01-01 added !supervisor:managerSeveral; jobInfo 2022-01-01 added !supervisor:managerUnknown; jobInfo 2023-01-01 added !supervisor:managerLeftOut; "+
		"new:customMentors added !new:customMentors/160:managerSeveral")
	equal(t, "oneself", problems(2), "jobInfo 2020-01-01 added !supervisor:managerCircle")
	equal(t, "a circle", problems(9)+" "+problems(10), "jobInfo 2020-01-01 added !supervisor:managerCircle jobInfo 2020-01-01 added !supervisor:managerCircle")
	// In 2027 A would report to B, and B to A. Both rows are from there.
	equal(t, "a circle to come", problems(12), "jobInfo 2027-01-01 added !supervisor:managerCircle")
	equal(t, "a buddy", s.text("SELECT e.first_name || ' ' || (SELECT employee_number FROM employees WHERE id::text = v.value) FROM custom_field_values v JOIN employees e ON e.id = v.employee_id"), "Mid n3")
	equal(t, "an unknown one", first.at("people", 4, "problems", 0, "code"), "managerUnknown")
	equal(t, "a mentor", s.text("SELECT string_agg(coalesce((SELECT employee_number FROM employees WHERE id::text = r.values->>'mentor'), '-'), ' ' ORDER BY id) FROM custom_table_rows r"), "n1 -")

	run := func(want string) reply {
		t.Helper()
		read := readAll(ada)
		with := everythingNew(ada, read)
		with.SameName = true
		with.Seen = account(ada, 200, "/preview", read, with).at("digest").(string)
		r := account(ada, 200, "", read, with)
		equal(t, "how many", spaced(r.at("added"), r.at("changed"), r.at("same"), r.at("leftOut")), want)
		return r
	}
	before := s.tables()
	run("0 0 12 1")
	equal(t, "nothing written", s.tables(), bump(t, before, "imports"))

	// Without the names of everyone none is sure. What can't be seen takes nothing.
	fake.Hide("4", "lastName")
	fake.Hide("", "jobInfo.reportsToId")
	fake.Hide("2", "reportsToId")
	fake.Hide("", "jobInfo.reportsTo")
	run("0 0 11 2")
	equal(t, "still", managers("n5"), "2020 Mid Lead; 2021 -; 2022 -; 2023 -; 2024 Mid Lead; 2025 -")
	fake.ShowAll()
	fake.Hide("4", "lastName")
	fake.Rows["jobInfo"][8]["reportsTo"] = "Top Boss"
	r = run("0 0 11 2")
	equal(t, "unsure", strings.Contains(rowsTold(r, 4), "jobInfo 2025-01-01 same !supervisor:managerUnsure"), true)
	fake.ShowAll()
	r = run("0 1 11 1")
	equal(t, "sure", strings.Contains(rowsTold(r, 4), "jobInfo 2025-01-01 changed supervisor:->Top Boss"), true)
	fake.Rows["jobInfo"][8]["reportsTo"] = nil
	r = run("0 1 11 1")
	equal(t, "nobody again", strings.Contains(rowsTold(r, 4), "jobInfo 2025-01-01 changed supervisor:Top Boss>-"), true)
	equal(t, "what it said", s.text("SELECT string_agg(coalesce(before->>'reportsTo', '-'), ' ' ORDER BY id) FROM history_changes"), "- Top Boss")
}
