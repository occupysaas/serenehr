package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/retention"
)

// removal is the body that deletes kinds of somebody as the page shows them now.
func (a *archive) removal(id, kinds, more string) string {
	a.t.Helper()
	p := a.adaC.want(200, "GET", recordsPath+"/people/"+id, "")
	return fmt.Sprintf(`{"people":[{"id":%q,"kinds":%s,"seen":%q}],"typed":%q%s}`, id, asJSON(strings.Fields(kinds)), p.at("seen"), p.at("name"), more)
}

// erases deletes kinds of somebody.
func (a *archive) erases(id, kinds, more string) {
	a.t.Helper()
	a.adaC.want(200, "POST", recordsPath+"/delete", a.removal(id, kinds, more))
}

// refuses tells why kinds of somebody can't be deleted.
func (a *archive) refuses(id, kinds, more string) string {
	a.t.Helper()
	return conflict(a.adaC, "POST", recordsPath+"/delete", a.removal(id, kinds, more))
}

// all are the kinds that there are about somebody.
func (a *archive) all(id string) string {
	a.t.Helper()
	all := []string{}
	for _, k := range a.adaC.want(200, "GET", recordsPath+"/people/"+id, "").at("kinds").([]any) {
		if k := k.(map[string]any); k["count"].(float64) > 0 {
			all = append(all, k["kind"].(string))
		}
	}
	return strings.Join(all, " ")
}

// former is somebody with a bit of every simple kind, who left in 2015.
func (a *archive) former(name string) string {
	a.t.Helper()
	id := a.hire(a.adaC, name, "Example", `,"hireDate":"2010-01-01","birthDate":"1980-01-01","mobilePhone":"555-0100","jobTitle":"`+a.title()+`"`+paid)
	a.exec("INSERT INTO goals (employee_id, title, due) VALUES ($1::text::bigint, 'A goal', '2014-12-31')", id)
	up, _ := uploadMultipart(a.t, a.adaC, "/api/serenehr/1/employees/"+id+"/files", categoryIDBySlug(a.t, a.adaC, "tax"), "x.pdf", "", []byte("made up"), 201)
	_ = up
	a.leaves(id, "2015-01-01")
	return id
}

// title is a job title that there is.
func (a *archive) title() string {
	a.t.Helper()
	if a.text("SELECT count(*)::text FROM list_options WHERE name = 'Mechanic'") == "0" {
		a.options(a.adaC, "jobTitle", "Mechanic")
	}
	return "Mechanic"
}

func TestErase(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	tax := "file:" + categoryIDBySlug(t, ada, "tax")
	dana := a.former("Dana")
	equal(t, "without rules", conflict(ada, "POST", recordsPath+"/delete", a.removal(dana, "pay", "")), "rules")
	a.us()
	everything := "job pay reviews " + tax + " voluntary profile"
	equal(t, "what there is", a.all(dana), everything)

	// Each kind alone, and everything else stays.
	left := strings.Fields(everything)
	for _, kind := range []string{"voluntary", "reviews", "pay", tax, "job"} {
		a.erases(dana, kind, "")
		rest := []string{}
		for _, k := range left {
			if k != kind {
				rest = append(rest, k)
			}
		}
		left = rest
		equal(t, "after "+kind, a.all(dana), strings.Join(left, " "))
	}
	equal(t, "the name is there", a.value(ada, dana, "firstName"), "Dana")
	equal(t, "gone already", a.refuses(dana, "pay", ""), "changed")
	a.erases(dana, "profile", "")
	ada.want(404, "GET", recordsPath+"/people/"+dana, "")
	ada.want(404, "GET", people+"/"+dana, "")

	// Everything at once, and several people.
	ivo, noor, kai := a.former("Ivo"), a.former("Noor"), a.former("Kai")
	equal(t, "the profile goes last", a.refuses(ivo, "profile pay", ""), "profile")
	a.erases(ivo, a.all(ivo), "")
	two := func(typed string) string {
		t.Helper()
		var list []string
		for _, one := range ada.want(200, "GET", recordsPath, "").at("due").([]any) {
			one := one.(map[string]any)
			list = append(list, fmt.Sprintf(`{"id":%q,"kinds":%s,"seen":%q}`, one["id"], asJSON(one["kinds"]), one["seen"]))
		}
		return fmt.Sprintf(`{"people":[%s],"typed":%q}`, strings.Join(list, ","), typed)
	}
	ada.want(400, "POST", recordsPath+"/delete", two("3"))
	ada.want(400, "POST", recordsPath+"/delete", two("Noor Example"))
	equal(t, "still two", a.list(), "Kai Example, Noor Example")
	equal(t, "deleted", ada.want(200, "POST", recordsPath+"/delete", two(" 2 ")).at("deleted"), 2.0)
	for _, id := range []string{noor, kai} {
		ada.want(404, "GET", people+"/"+id, "")
	}

	// What isn't allowed.
	zoe := a.former("Zoe")
	right := a.removal(zoe, "pay", "")
	for what, body := range map[string]string{
		"another name":     strings.Replace(right, "Zoe Example", "Zoe", 1),
		"nobody":           `{"people":[],"typed":"0"}`,
		"nothing":          strings.Replace(right, `["pay"]`, `[]`, 1),
		"passed to nobody": strings.Replace(right, `"typed"`, `"passTo":"x","typed"`, 1),
		"a long reason":    strings.Replace(right, `"typed"`, `"reason":"`+strings.Repeat("x", 1001)+`","typed"`, 1),
		"twice":            strings.Replace(right, `"people":[`, `"people":[{"id":"`+zoe+`","kinds":["pay"],"seen":"x"},`, 1),
	} {
		t.Run(what, func(t *testing.T) { ada.want(400, "POST", recordsPath+"/delete", body) })
	}
	equal(t, "an unknown kind", a.refuses(zoe, "shoes", ""), "changed")
	a.adaC.want(200, "POST", recordsPath+"/delete", strings.Replace(right, "Zoe Example", " zOE example ", 1))
	here := a.hire(ada, "Here", "Example", `,"mobilePhone":"555-0100"`+paid)
	equal(t, "works here", a.refuses(here, "pay", ""), "here")
	equal(t, "works here, voluntary", a.refuses(here, "voluntary", ""), "here")

	young := a.hire(ada, "Young", "Example", `,"hireDate":"2010-01-01"`+paid)
	a.leaves(young, "2022-06-15")
	equal(t, "required", a.refuses(young, "pay", ""), "required")
	equal(t, "required, with a reason", a.refuses(young, "pay", `,"reason":"They asked"`), "required")
	ada.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", map[string][2]any{"pay": {12, 120}}))
	equal(t, "kept", a.refuses(young, "pay", ""), "kept")

	// The list of what was deleted.
	got := ada.want(200, "GET", recordsPath+"/deleted", "")
	equal(t, "the last", spaced(got.at("deleted", 0, "employee"), got.at("deleted", 0, "kinds"), got.at("deleted", 0, "whole"), got.at("deleted", 0, "by"), got.at("more")), zoe+" [pay] false Ada Bello false")
	equal(t, "how many", len(got.at("deleted").([]any)), 10)
	status, file := ada.try("GET", recordsPath+"/deleted?format=csv", "")
	equal(t, "a file", spaced(status, strings.Count(file, "\r\n"), strings.Contains(file, zoe+",,pay,false,delete,2")), "200 11 true")
	first := got.at("deleted", 0, "id").(string)
	ada.want(204, "POST", recordsPath+"/deleted/"+first+"/allow", "")
	ada.want(204, "POST", recordsPath+"/deleted/"+first+"/allow", "")
	equal(t, "allowed", ada.want(200, "GET", recordsPath+"/deleted", "").at("deleted", 0, "allowed") != nil, true)
	ada.want(404, "POST", recordsPath+"/deleted/999/allow", "")
}

func TestEraseEarly(t *testing.T) {
	t.Parallel()
	a := newArchiveWith(t, retention.Settings{Early: true})
	a.us()
	young := a.hire(a.adaC, "Young", "Example", `,"hireDate":"2010-01-01"`+paid)
	a.leaves(young, "2026-01-01")
	a.adaC.want(400, "POST", recordsPath+"/delete", a.removal(young, "pay", ""))
	a.adaC.want(400, "POST", recordsPath+"/delete", a.removal(young, "pay", `,"reason":"  "`))
	a.erases(young, "pay", `,"reason":"They asked"`)
	equal(t, "the reason", a.text("SELECT reason FROM erased"), "They asked")
	here := a.hire(a.adaC, "Here", "Example", paid)
	equal(t, "still nobody who works here", a.refuses(here, "pay", `,"reason":"They asked"`), "here")
}

func TestEraseMoment(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	for what, change := range map[string]func(id string){
		"held": func(id string) { holds(ada, id) },
		"hired again": func(id string) {
			ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Full-Time"}`)
		},
		"new rules": func(string) {
			ada.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", map[string][2]any{"log": {0, 99}}))
		},
		"a new record": func(id string) {
			ada.want(200, "POST", people+"/"+id+"/tables/compensation", `{"date":"2014-01-01","rate":"60000 USD","type":"Salary","paidPer":"Year"}`)
		},
		"another name": func(id string) { ada.want(200, "POST", people+"/"+id, `{"firstName":"Other"}`) },
	} {
		id := a.former("Dana")
		body := a.removal(id, a.all(id), "")
		rows := func() string {
			return a.text("SELECT (SELECT count(*) FROM pay_rows WHERE employee_id = $1::text::bigint AND made_at IS NULL) || ' ' || (SELECT count(*) FROM goals WHERE employee_id = $1::text::bigint) || ' ' || (SELECT count(*) FROM employee_files WHERE employee_id = $1::text::bigint)", id)
		}
		change(id)
		status, text := ada.try("POST", recordsPath+"/delete", body)
		if want := 409; status != want && (what != "another name" || status != 400) {
			t.Errorf("%s: %d %s", what, status, text)
		}
		equal(t, what+": everything is there", rows(), "1 1 1")

		// The same while the deletion waits.
		if what != "held" {
			continue
		}
		ada.want(204, "POST", holdsPath+"/"+a.text("SELECT max(id)::text FROM holds")+"/end", "")
		tx, err := a.db.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtext('serenehr.retention'))"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "WITH h AS (INSERT INTO holds (name) VALUES ('Late') RETURNING id) INSERT INTO hold_people SELECT id, $1::text::bigint FROM h", id); err != nil {
			t.Fatal(err)
		}
		body = a.removal(id, a.all(id), "")
		done := make(chan string)
		go func() { status, text := ada.try("POST", recordsPath+"/delete", body); done <- fmt.Sprint(status, text) }()
		a.waits("retention")
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := <-done; !strings.HasPrefix(got, "409") || !strings.Contains(got, "held") {
			t.Errorf("held while it waited: %s", got)
		}
		equal(t, "everything is there", rows(), "1 1 1")
	}

	// Two administrators at once.
	a.addUser("eli@example.com", "Eli", true)
	eli, id := a.signIn("eli@example.com"), a.former("Twice")
	body := a.removal(id, a.all(id), "")
	var both sync.WaitGroup
	codes := make([]int, 2)
	for i, c := range []*client{ada, eli} {
		both.Go(func() { codes[i], _ = c.try("POST", recordsPath+"/delete", body) })
	}
	both.Wait()
	equal(t, "one of them", codes[0]+codes[1], 200+409)
	equal(t, "one entry", a.text("SELECT count(*)::text FROM erased"), "1")
}

// waits returns when a request waits for a lock.
func (s *site) waits(string) {
	s.t.Helper()
	ctx, stop := context.WithTimeout(s.t.Context(), 20*time.Second)
	defer stop()
	for {
		var waiting bool
		if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_locks l WHERE NOT l.granted AND l.locktype = 'advisory' AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database()))").Scan(&waiting); err != nil {
			s.t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEraseFails(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	a.us()
	id := a.former("Dana")
	a.exec("CREATE TABLE later (employee_id bigint REFERENCES employees)")
	a.exec("INSERT INTO later VALUES ($1::text::bigint)", id)
	before := a.everything()
	status, text := a.adaC.try("POST", recordsPath+"/delete", a.removal(id, a.all(id), ""))
	if status < 400 {
		t.Errorf("%d %s", status, text)
	}
	equal(t, "nothing changed", a.everything() == before, true)
}

func TestErasePassOn(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	for _, one := range [][2]string{{"dana@example.com", "Dana"}, {"ivo@example.com", "Ivo"}, {"noor@example.com", "Noor"}} {
		a.addUser(one[0], one[1], false)
	}
	dana, mei := a.former("Dana"), a.hire(ada, "Mei", "Tanaka", "")
	a.link(ada, dana, "dana@example.com")
	a.link(ada, mei, "mei@example.com")
	d, i := strings.Trim(a.number(ada, "dana@example.com"), `"`), strings.Trim(a.number(ada, "ivo@example.com"), `"`)
	person := func(id string) string { return `{"kind":"person","id":"` + id + `"}` }
	a.exec("UPDATE approval_rules SET steps = $1::text::jsonb WHERE kind = 'timeOff'", `[{"all":false,"approvers":[`+person(d)+`,`+person(i)+`]},{"all":false,"approvers":[{"kind":"manager","id":""}]}]`)
	steps := `[{"all":true,"approvers":[` + person(i) + `,` + person(d) + `]},{"all":false,"approvers":[` + person(d) + `]}]`
	a.exec("INSERT INTO approvals (kind, employee_id, steps) VALUES ('details', $1::text::bigint, $2::text::jsonb)", mei, steps)
	waiting := a.text("SELECT max(id)::text FROM approvals")
	a.exec("INSERT INTO change_requests (approval_id, employee_id, fields) VALUES ($1::text::bigint, $2::text::bigint, '{\"lastName\":\"Berg\"}')", waiting, mei)
	a.exec("INSERT INTO approvals (kind, employee_id, steps, step, state) VALUES ('details', $1::text::bigint, $2::text::jsonb, 1, 'approved')", mei, steps)
	ivo := a.signIn("ivo@example.com")
	ivo.want(200, "PUT", changes+"/"+waiting, `{"status":"approved"}`)
	a.old()

	got := ada.want(200, "GET", recordsPath+"/people/"+dana, "")
	equal(t, "what to pass on", asJSON(got.at("passOn")), `[{"count":1,"kind":"timeOff","what":"rule"},{"count":1,"kind":"details","what":"waiting"}]`)
	equal(t, "first", a.refuses(dana, a.all(dana), ""), "passOn")
	ada.want(400, "POST", recordsPath+"/delete", a.removal(dana, a.all(dana), `,"passTo":"`+d+`"`))
	ada.want(400, "POST", recordsPath+"/delete", a.removal(dana, a.all(dana), `,"passTo":"999"`))
	a.erases(dana, a.all(dana), `,"passTo":"`+i+`"`)
	equal(t, "the rule", a.text("SELECT steps::text FROM approval_rules WHERE kind = 'timeOff'"), `[{"all": false, "approvers": [{"id": "`+i+`", "kind": "person"}]}, {"all": false, "approvers": [{"id": "", "kind": "manager"}]}]`)
	equal(t, "what waits", a.text("SELECT steps #>> '{0,approvers,1,id}' || (steps #>> '{1,approvers,0,id}') FROM approvals WHERE state = 'pending'"), i+i)
	equal(t, "what is over", a.text("SELECT steps #>> '{0,approvers,1,id}' || (steps #>> '{1,approvers,0,id}') FROM approvals WHERE state = 'approved'"), "")
	ivo.want(200, "PUT", changes+"/"+waiting, `{"status":"approved"}`)
	ivo.want(200, "PUT", changes+"/"+waiting, `{"status":"approved"}`)
	equal(t, "decided", a.text("SELECT state FROM approvals WHERE id = $1::text::bigint", waiting), "approved")
}

func TestEraseAccount(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	own := a.former("Ada")
	a.link(ada, own, "ada@example.com")
	a.exec("UPDATE employees SET user_id = (SELECT id FROM users WHERE email = 'ada@example.com') WHERE id = $1::text::bigint", own)
	if status, text := ada.try("POST", recordsPath+"/delete", a.removal(own, "account", "")); status != 409 || !strings.Contains(text, "yourself") {
		t.Errorf("yourself: %d %s", status, text)
	}
	a.addUser("dana@example.com", "Dana", true)
	dana := a.former("Dana")
	a.exec("UPDATE employees SET user_id = (SELECT id FROM users WHERE email = 'dana@example.com') WHERE id = $1::text::bigint", dana)
	a.exec("INSERT INTO saved_lists (owner_id, name, shared, choices) SELECT id, x.name, x.shared, '{}' FROM users, (VALUES ('Shared', true), ('Own', false)) x(name, shared) WHERE email = 'dana@example.com'")
	a.exec("INSERT INTO sessions (token_hash, user_id, expires_at) SELECT 'made up', id, now() + interval '1 day' FROM users WHERE email = 'dana@example.com'")
	a.exec("INSERT INTO notification_deliveries (kind, user_id) SELECT 'deadline', id FROM users WHERE email = 'dana@example.com'")
	a.erases(dana, "account", "")
	equal(t, "lists", a.text("SELECT string_agg(l.name || ' ' || u.email, ',') FROM saved_lists l JOIN users u ON u.id = l.owner_id"), "Shared ada@example.com")
	equal(t, "nothing to sign in with or to send", a.text("SELECT (SELECT count(*) FROM sessions WHERE token_hash = 'made up') || ' ' || (SELECT count(*) FROM notification_deliveries) || ' ' || (SELECT count(*) FROM users WHERE email = 'dana@example.com')"), "0 0 0")
	equal(t, "the person is there", a.value(ada, dana, "firstName"), "Dana")
}

func TestEraseLog(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	id := a.former("Dana")
	a.addUser("dana@example.com", "Dana", false)
	a.exec("UPDATE employees SET user_id = (SELECT id FROM users WHERE email = 'dana@example.com') WHERE id = $1::text::bigint", id)
	before := a.text("SELECT count(*)::text FROM log")
	kinds := a.all(id)
	a.erases(id, kinds, "")
	equal(t, "one more", a.text("SELECT (count(*) - 1)::text FROM log"), before)
	got := ada.want(200, "GET", logPath, "")
	equal(t, "what it says", spaced(got.at("results", 0, "by"), got.at("results", 0, "action"), got.at("results", 0, "subject"), got.at("results", 0, "people", 0, "name"), got.at("results", 0, "people", 0, "id")), "Ada Bello remove records [Redacted] "+id)
	equal(t, "an entry from before", ada.want(200, "GET", logPath+"?employee="+id, "").at("results", 1, "people", 0, "name"), "[Redacted]")
	a.hire(ada, "Next", "Example", "")
	equal(t, "the log goes on", ada.want(200, "GET", logPath, "").at("results", 0, "subject"), "employee")
}
