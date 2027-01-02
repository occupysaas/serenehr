package server

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/imports"
	"github.com/occupysaas/serenehr/internal/retention"
)

// numbers are how many people and parts an import leaves out because they were deleted here.
func numbers(r reply) string {
	r.t.Helper()
	return fmt.Sprint(r.at("erased", "people"), " ", r.at("erased", "parts"))
}

func TestImportErased(t *testing.T) {
	t.Parallel()
	// Ivo is deleted, Noor loses some kinds, Pia only details, and Tess is scrubbed.
	fake := resting()
	full := acme()
	fake.Fields, fake.Tables, fake.Lists = append(full.Fields[:6:6], full.Fields[8], full.Fields[12]), full.Tables[:2], nil
	fake.Rows = map[string][]object{
		"jobInfo": {{"id": "501", "employeeId": "11", "date": "2020-01-06", "jobTitle": "Head", "reportsTo": "Ivo Marin"}, {"id": "503", "employeeId": "13", "date": "2019-01-01", "jobTitle": "Designer", "reportsTo": "12"}},
		"compensation": {{"id": "601", "employeeId": "11", "date": "2020-01-06", "rate": object{"currency": "USD", "value": "90000.00"}, "type": "Salary", "paidPer": "Year"},
			{"id": "602", "employeeId": "13", "date": "2019-01-01", "rate": object{"currency": "USD", "value": "50000.00"}, "type": "Salary", "paidPer": "Year"}},
	}
	fake.Requests = append(fake.Requests[:1:1], fake.Requests[2], fake.Requests[3]) // the others end later than today
	left := object{"status": "Inactive", "terminationDate": "2022-05-31", "mobilePhone": "555-0100", "customDesk": "By the door"}
	for _, one := range fake.People {
		maps.Copy(one, left)
		for _, name := range []string{"addressLine1", "birthDate", "4340", "customLanguages", "customBudget", "customBuddy", "jobTitleName", "payRate", "reportsToId"} {
			delete(one, name)
		}
	}
	fake.People = append(fake.People, person("14", "Tess", "Okafor", object{"hireDate": "2018-01-01"}))
	maps.Copy(fake.People[3], left)
	fake.Files = map[string][]object{
		"11": {{"id": 31, "name": "Contracts", "files": []object{paper("501", "contract.pdf", "2020-01-15T12:30:00+0000", "no", contract)}}, {"id": 32, "name": "Health", "files": []object{paper("503", "letter.pdf", "2020-03-01T00:00:00+0000", "no", letter)}}},
		"12": {{"id": 31, "name": "Contracts", "files": []object{paper("504", "ivo.pdf", "2021-04-01T00:00:00+0000", "no", []byte("ivo"))}}},
	}
	m := newMoving(t, fake)
	f := &filing{site: m.site, ada: m.ada, fake: fake, noor: m.noor}
	a := &archive{m.site, m.now, m.ada}
	m.bring(nil)
	f.match()
	overview := func() reply {
		t.Helper()
		some := []object{}
		for _, person := range []string{"11", "12"} {
			for _, one := range f.listed(person) {
				some = append(some, object{"id": one["id"], "size": one["size"], "category": one["category"], "person": person})
			}
		}
		return m.ada.want(200, "POST", filesPath+"/overview", plainJSON(object{"site": "acme", "files": some}))
	}
	copies := func(status int, person string, at int) reply {
		t.Helper()
		return f.copy(m.ada, status, person, f.listed(person)[at])
	}
	for _, at := range []int{0, 1} {
		equal(t, "copied", copies(200, "11", at).at("copied"), true)
	}
	equal(t, "copied", copies(200, "12", 0).at("copied"), true)

	a.each(0)
	a.old()
	tess := m.text("SELECT ours FROM imported_ids WHERE kind = 'person' AND source = '14'")
	equal(t, "the manager", m.text("SELECT string_agg(DISTINCT coalesce(manager_id::text, '-'), ' ') FROM job_rows"), m.ivo)

	// Somebody is deleted between the preview and the import.
	read := readAll(m.ada)
	with := everythingNew(m.ada, read)
	preview := account(m.ada, 200, "/preview", read, with)
	equal(t, "nobody yet", numbers(preview), "0 0")
	with.Seen = preview.at("digest").(string)
	away := readAway(m.ada, m.day)
	choices := m.suggests(away)
	choices.Seen = account(m.ada, 200, "/time-off/preview", away, choices).at("digest").(string)
	a.erases(m.ivo, a.all(m.ivo), "")
	equal(t, "meanwhile", numbers(reply{t, account(m.ada, 409, "", read, with).at("result")}), "1 0")
	a.erases(m.noor, "pay timeOff file:"+f.contracts, "")
	a.erases(m.pia, "voluntary custom", "")
	equal(t, "time off meanwhile", numbers(reply{t, account(m.ada, 409, "/time-off", away, choices).at("result")}), "1 1")
	a.restarts(retention.Settings{Action: retention.Redact}, fake)
	m.ada, a.adaC = m.signIn("ada@example.com"), m.signIn("ada@example.com")
	a.erases(tess, a.all(tess), "")
	f.ada = m.ada

	state := func() string {
		t.Helper()
		return m.text(`SELECT (SELECT string_agg(first_name, ' ' ORDER BY id) FROM employees WHERE redacted_at IS NULL) || ' ' || (SELECT count(*) FROM employees) || '; pay ' || (SELECT coalesce(string_agg(employee_id::text, ' '), '') FROM pay_rows)
			|| '; requests ' || (SELECT count(*) FROM time_off_requests WHERE employee_id IN ($1::text::bigint, $2::text::bigint)) || '; policies ' || (SELECT count(*) FROM time_off_assignments WHERE employee_id = $1::text::bigint)
			|| '; details ' || (SELECT coalesce(string_agg(mobile_phone, ' '), '') FROM employees) || '; desks ' || (SELECT count(*) FROM custom_field_values) || '; managers ' || (SELECT count(manager_id) FROM job_rows)`, m.noor, m.ivo) + "; files " + f.stored()
	}
	gone := fmt.Sprintf("Noor Pia 3; pay %s; requests 0; policies 0; details 555-0100; desks 1; managers 0; files letter.pdf Health 7", m.pia)
	equal(t, "deleted", state(), gone)
	// A new row, request and file of what was deleted.
	fake.Rows["compensation"] = append(fake.Rows["compensation"], object{"id": "603", "employeeId": "11", "date": "2021-01-06", "rate": object{"currency": "USD", "value": "95000.00"}, "type": "Salary", "paidPer": "Year"})
	fake.Requests = append(fake.Requests, leave("907", "11", 78, "approved", "days", "2022-02-02", "1"))
	fake.Files["11"][0]["files"] = append(fake.Files["11"][0]["files"].([]object), paper("505", "new.pdf", "2022-01-01T00:00:00+0000", "no", []byte("new")))
	people := func(want, erased string, change func(*imports.AccountChoices)) {
		t.Helper()
		read := readAll(m.ada)
		with := everythingNew(m.ada, read)
		if change != nil {
			change(with)
		}
		equal(t, "left out", numbers(bring(m.ada, read, with, want)), erased)
	}
	for range 2 {
		people("0+ 0~ 2= 0-; 1 Noor Haddad same; 2 Pia Holm same", "2 2", nil)
		read := readAway(m.ada, m.day)
		equal(t, "parts of time off", numbers(account(m.ada, 200, "/time-off/preview", read, m.suggests(read))), "1 1")
		equal(t, "no time off", strings.Contains(m.bring(nil), "Noor"), false)
		equal(t, "a file", copies(422, "11", 0).at("error", "fields", "reason"), "erased")
		equal(t, "a new file", copies(422, "11", 1).at("error", "fields", "reason"), "erased")
		equal(t, "somebody's file", copies(422, "12", 0).at("error", "fields", "reason"), "person")
		r := overview()
		equal(t, "files", plainJSON([]any{r.at("here"), r.at("deleted"), r.at("erased"), r.at("known")}), `[1,0,3,["501","505","503","504"]]`)
		equal(t, "nothing is back", state(), gone)
	}

	// The account gets another name.
	again := readAll(m.ada)
	again.Site = "acme2"
	choice := suggested(m.ada, again)
	choice.SameSite = "acme"
	equal(t, "another name", numbers(bring(m.ada, again, choice, "0+ 0~ 2= 0-; 1 Noor Haddad same; 2 Pia Holm same")), "2 2")
	m.exec("UPDATE imported_ids SET site = 'acme'")
	m.exec("UPDATE imported_files SET site = 'acme'")
	equal(t, "the list has it too", m.text("SELECT string_agg(DISTINCT site, ' ') FROM erased_sources"), "acme2")
	m.exec("UPDATE erased_sources SET site = 'acme'")

	// An administrator lets them come again.
	for _, one := range m.ada.want(200, "GET", recordsPath+"/deleted", "").at("deleted").([]any) {
		m.ada.want(204, "POST", recordsPath+"/deleted/"+one.(map[string]any)["id"].(string)+"/allow", "")
	}
	people("2+ 2~ 0= 0-; 1 Noor Haddad changed; 2 Ivo Marin added; 3 Pia Holm changed mobilePhone:<nil>>555-0100 custom_desk:<nil>>By the door; 4 Tess Okafor added", "0 0", nil)
	equal(t, "time off is back", strings.Contains(m.bring(nil), "Noor"), true)
	equal(t, "the file is back", copies(200, "11", 0).at("copied"), true)
	equal(t, "once", copies(200, "11", 0).at("copied"), false)
	equal(t, "Ivo's too", copies(200, "12", 0).at("copied"), true)
}

// Somebody who has the name of a manager who was deleted doesn't become the manager.
func TestImportErasedNamesake(t *testing.T) {
	t.Parallel()
	fake := resting()
	full := acme()
	fake.Fields, fake.Tables, fake.Lists = append(full.Fields[:6:6], full.Fields[8]), full.Tables[:1], nil
	fake.Rows = map[string][]object{"jobInfo": {{"id": "501", "employeeId": "11", "date": "2020-01-06", "jobTitle": "Head", "reportsTo": "Ivo Marin"}}}
	for _, one := range fake.People {
		for _, name := range []string{"addressLine1", "birthDate", "4340", "customLanguages", "customBudget", "customBuddy", "jobTitleName", "payRate", "reportsToId"} {
			delete(one, name)
		}
	}
	maps.Copy(fake.People[1], object{"status": "Inactive", "terminationDate": "2012-05-31", "hireDate": "2010-01-01"})
	fake.Requests = nil
	m := newMoving(t, fake)
	a := &archive{m.site, m.now, m.ada}
	again := func() {
		t.Helper()
		read := readAll(m.ada)
		with := everythingNew(m.ada, read)
		with.Gaps = true
		with.Seen = account(m.ada, 200, "/preview", read, with).at("digest").(string)
		account(m.ada, 200, "", read, with)
	}
	again()
	a.old()
	a.us()
	equal(t, "the manager", m.text("SELECT string_agg(DISTINCT coalesce(manager_id::text, '-'), ' ') FROM job_rows"), m.ivo)
	a.erases(m.ivo, a.all(m.ivo), "")
	fake.People = append(fake.People, person("15", "Ivo", "Marin", object{"hireDate": "2021-01-01"}))
	again()
	equal(t, "nobody is the manager now", m.text("SELECT count(manager_id)::text FROM job_rows"), "0")
}
