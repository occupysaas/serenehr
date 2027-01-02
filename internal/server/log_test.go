package server

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/auth"
)

const logPath = "/api/serenehr/1/log"

func TestLog(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	const pay = `,"payRate":"52000","payType":"Salary","paidPer":"Year"`
	own := s.hire(ada, "Mei", "Tanaka", `,"birthDate":"1990-02-03"`+pay)
	other := s.hire(ada, "Jonas", "Weber", `,"birthDate":"1980-02-03","city":"Portland"`+pay)
	none := s.hire(ada, "Noa", "Levi", "")
	s.link(ada, own, "mei@example.com")

	// What the last entries say, newest first: who, what, about whom and which fields.
	last := func(count int, query string) string {
		t.Helper()
		var all []string
		for _, e := range ada.want(200, "GET", logPath+"?"+query, "").at("results").([]any) {
			e := e.(map[string]any)
			text := fmt.Sprint(e["by"], " ", e["action"], " ", e["subject"])
			for _, p := range e["people"].([]any) {
				text += fmt.Sprint(" ", p.(map[string]any)["name"])
			}
			for _, name := range []string{"label", "account"} {
				if e[name] != nil && e[name] != "" {
					text += fmt.Sprint(" ", e[name])
				}
			}
			if fields := fmt.Sprint(e["fields"]); fields != "[]" {
				text += " " + fields
			}
			if all = append(all, text); len(all) == count {
				break
			}
		}
		return strings.Join(all, "; ")
	}
	size := func() int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(t.Context(), "SELECT count(*) FROM log").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// silent checks that something isn't noted.
	silent := func(name string, do func()) {
		t.Helper()
		before := size()
		do()
		equal(t, name, size(), before)
	}

	equal(t, "account", last(1, ""), "Ada Bello change employee Mei Tanaka [account]")
	equal(t, "added", last(9, "employee="+none), "Ada Bello add employee Noa Levi [firstName lastName]")
	ada.want(200, "POST", people+"/"+other, `{"city":"Denver","state":"CO"}`)
	equal(t, "changed", last(1, ""), "Ada Bello change employee Jonas Weber [city state]")
	silent("nothing changed", func() { ada.want(200, "POST", people+"/"+other, `{"city":"Denver"}`) })
	ada.want(200, "POST", people+"/"+other+"/tables/compensation", `{"date":"2020-01-01","rate":"60000 USD","type":"Salary","paidPer":"Year"}`)
	if text := last(1, ""); !strings.HasPrefix(text, "Ada Bello add compensation Jonas Weber [") || !strings.Contains(text, "payRate") {
		t.Fatal(text)
	}

	// Each way to someone's pay and private fields is noted, once, and never one's own.
	const opened = "Ada Bello view  Jonas Weber "
	for path, fields := range map[string]string{
		people + "/" + other + "?fields=payRate,birthDate,firstName": "[birthDate payRate]",
		people + "?fields=payRate&filter[ids]=" + other:              "[payRate]",
		people + "?filter[birthDate]=1980-02-03":                     "[birthDate]",
		people + "/" + other + "/tables/compensation":                "[paidPer payRate payType]",
		"/api/serenehr/1/employees/" + other + "/history":            "[paidPer payRate payType]",
		"/api/serenehr/1/employees/" + other + "/profile":            "[birthDate city compensationEffectiveDate paidPer payRate payType state]",
	} {
		before := size()
		ada.want(200, "GET", path, "")
		equal(t, path, last(1, ""), opened+fields)
		equal(t, "once: "+path, size(), before+1)
	}
	for _, path := range []string{people + "/changed/tables/compensation?since=2000-01-01", people + "/all/tables/compensation"} {
		ada.want(200, "GET", path, "")
		equal(t, path, last(1, ""), "Ada Bello view  Mei Tanaka Jonas Weber [paidPer payRate payType]")
	}
	silent("one's own", func() {
		mei.want(200, "GET", people+"/"+own+"?fields=payRate,birthDate", "")
		mei.want(200, "GET", "/api/serenehr/1/employees/"+own+"/profile", "")
		mei.want(200, "GET", "/api/serenehr/1/employees/"+own+"/history", "")
	})
	silent("nothing sensitive", func() {
		ada.want(200, "GET", people, "")
		ada.want(200, "GET", people+"/"+other+"?fields=firstName,jobTitle,workEmail", "")
		ada.want(200, "GET", people+"/"+none+"?fields=payRate,birthDate", "")
	})
	silent("refused", func() { mei.want(403, "GET", people+"/"+other+"?fields=payRate", "") })

	// Removed rows still show what they said.
	row := ada.want(200, "GET", people+"/"+none+"/tables/compensation", "")
	equal(t, "no rows", len(row.body.([]any)), 0)
	ada.want(200, "POST", people+"/"+none+"/tables/compensation", `{"date":"2020-01-01","rate":"1 USD","type":"Hourly","paidPer":"Hour"}`)
	id := ada.want(200, "GET", people+"/"+none+"/tables/compensation", "").at(0, "id").(string)
	ada.want(200, "DELETE", people+"/"+none+"/tables/compensation/"+id, "")
	equal(t, "removed", last(1, ""), "Ada Bello remove compensation Noa Levi")
	ada.want(200, "GET", "/api/serenehr/1/employees/"+none+"/history", "")
	if text := last(1, ""); !strings.HasPrefix(text, "Ada Bello view  Noa Levi [") || !strings.Contains(text, "payRate") {
		t.Fatal(text)
	}

	// Time off, with notes that can be medical.
	const types = "/api/serenehr/1/time-off/types"
	kind := ada.want(201, "POST", types, `{"name":"Sick","units":"days"}`).at("id").(string)
	policy := ada.want(201, "POST", types+"/"+kind+"/policies", `{"name":"All","kind":"manual"}`).at("id").(string)
	equal(t, "policy", last(2, ""), "Ada Bello add timeOffPolicy All [below name]; Ada Bello add timeOffType Sick [name]")
	grows := ada.want(201, "POST", types+"/"+kind+"/policies", `{"name":"Grows","kind":"accruing","schedule":`+monthly+`}`).at("id").(string)
	ada.want(204, "PUT", policyPath+grows, `{"name":"Grows","archived":false,"from":"`+time.Now().UTC().AddDate(0, 0, 9).Format(time.DateOnly)+`","schedule":`+monthly+`}`)
	equal(t, "schedule", last(1, ""), "Ada Bello change timeOffPolicy Grows [schedule]")
	ada.want(200, "PUT", "/api/v1_1/employees/"+other+"/time_off/policies", `[{"timeOffPolicyId":`+policy+`,"accrualStartDate":null}]`)
	ada.want(201, "PUT", "/api/v1/employees/"+other+"/time_off/balance_adjustment", `{"date":"2026-01-01","timeOffTypeId":`+kind+`,"amount":2}`)
	ada.want(200, "GET", "/api/serenehr/1/employees/"+other+"/time-off/"+kind+"/entries", "")
	equal(t, "time off", last(3, ""), opened+"[timeOff]; Ada Bello add timeOffEntry Jonas Weber [amount date]; Ada Bello add timeOffAssignment Jonas Weber")

	// Roles: only what differs.
	hr := s.role(ada, "Pay", s.number(ada, "mei@example.com"), `"log.view"`, `{"scope":"everyone","field":"payRate","level":"view"},{"scope":"self","field":"city","level":"view"}`)
	equal(t, "role", last(4, ""), "Ada Bello add roleMember Pay Mei Tanaka; Ada Bello change roleAccess Pay [everyone.payRate self.city]; Ada Bello change role Pay [permissions]; Ada Bello add role Pay [name]")
	ada.want(204, "PUT", roles+"/"+hr, `{"name":"Pay","permissions":["log.view"],"members":[`+s.number(ada, "mei@example.com")+`],"access":[{"scope":"everyone","field":"payRate","level":"edit"},{"scope":"self","field":"city","level":"view"}]}`)
	equal(t, "one field", last(2, ""), "Ada Bello change roleAccess Pay [everyone.payRate]; Ada Bello add roleMember Pay Mei Tanaka")

	// With the permission, Mei reads the log. Names that she may not see are left out.
	got := mei.want(200, "GET", logPath+"?employee="+other, "")
	equal(t, "no name", got.at("results", 0, "people", 0, "name"), nil)
	mei.want(200, "GET", people+"/"+other+"?fields=payRate", "")
	equal(t, "by Mei", last(9, "by="+own), "Mei Tanaka view  Jonas Weber [payRate]")
	ada.want(404, "DELETE", logPath, "")
	ada.want(204, "DELETE", roles+"/"+hr, "")
	equal(t, "role removed", last(1, ""), "Ada Bello remove role Pay")
	mei.want(403, "GET", logPath, "")
	s.anonymous().want(401, "GET", logPath, "")

	// What the server does by itself has nobody, also right after someone's change.
	s.exec("UPDATE users SET administrator = true WHERE email = 'mei@example.com'")
	equal(t, "nobody", last(1, "kind=changes"), "<nil> change account Mei Tanaka [administrator]")
	if err := auth.SetPassword(t.Context(), s.db, "mei@example.com", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	equal(t, "password", last(1, ""), "<nil> change account Mei Tanaka [password]")

	for _, query := range []string{"kind=all", "employee=x", "by=x", "cursor=x", "limit=5"} {
		ada.want(400, "GET", logPath+"?"+query, "")
	}
	for _, sql := range []string{"UPDATE log SET user_id = NULL", "DELETE FROM log", "TRUNCATE log", "DELETE FROM log WHERE false"} {
		if _, err := s.db.Exec(t.Context(), sql); err == nil || !strings.Contains(err.Error(), "can't be changed") {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// Pages, without gaps.
	s.exec("INSERT INTO log (action, subject, employees, fields) SELECT 'view', '', ARRAY[$1::text::bigint], '{payRate}' FROM generate_series(1, 150)", none)
	page := ada.want(200, "GET", logPath+"?kind=views&employee="+none, "")
	equal(t, "first page", len(page.at("results").([]any)), 100)
	page = ada.want(200, "GET", page.at("_links", "next").(string), "")
	equal(t, "second page", len(page.at("results").([]any)), 52)
}

// Requests at the same time use the same connections, one after another.
func TestLogKnowsWho(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("rosa@example.com", "Rosa Diaz", true)
	id := s.hire(ada, "Mei", "Tanaka", "")
	var all sync.WaitGroup
	for _, one := range []struct{ email, field string }{{"ada@example.com", "city"}, {"rosa@example.com", "state"}} {
		c := s.signIn(one.email)
		all.Go(func() {
			for i := range 40 {
				c.want(200, "POST", people+"/"+id, fmt.Sprintf(`{%q:"%d"}`, one.field, i))
			}
		})
	}
	all.Wait()
	rows, err := s.db.Query(t.Context(), "SELECT DISTINCT u.name || ' ' || array_to_string(l.fields, ',') || ' ' || count(*) FROM log l JOIN users u ON u.id = l.user_id WHERE l.action = 'change' GROUP BY u.name, l.fields ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "who", strings.Join(found, "; "), "Ada Bello city 40; Rosa Diaz state 40")
}

// Every table is in the log, or here with the reason why not.
func TestLogHasEveryTable(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	without := map[string]string{
		"log": "is the log", "time_off_schedules": "is told with its policy, whose schedule changes", "time_off_cuts": "is what a policy does by itself, and the entries tell it", "time_off_request_days": "belongs to a request that is in the log, and is never changed", "approval_decisions": "says itself who decided what and when, and is never changed", "schema_migrations": "is about the server", "history_changes": "comes with a change to a row that is in the log",
		"sessions": "is signing in", "oidc_attempts": "is signing in", "sign_in_attempts": "is signing in", "known_browsers": "is signing in",
		"employee_file_blobs":     "holds raw file bytes; employee_files alone is in the log without turning 25 MiB into JSON",
		"notifications":           "is derived from requests and decisions that are already in the log",
		"notification_deliveries": "is the server's email outbox for requests and decisions already in the log",
		"imports":                 "is itself the list of who imported what, and each change is in the log",
		"imported_ids":            "only has ids, and each change is in the log",
		"imported_files":          "only has ids and sizes, and each file is in the log",
		"retention_settings":      "gets an entry of its own when somebody confirms the rules",
		"retention_periods":       "gets an entry of its own when somebody confirms the rules",
		"holds":                   "gets entries of its own, without the reason",
		"record_requests":         "gets entries of its own",
		"erased":                  "has the entry that says what was deleted",
		"erased_sources":          "goes with erased",
		"kept_versions":           "is what a hold keeps of changes that are in the log",
		"hold_people":             "is told with its hold",
		"notification_sent":       "tracks per-recipient email message ids for the outbox",
		"review_questions":        "is told with its round, whose form_version changes",
		"review_people":           "has a trigger for what somebody decides, and rows only go with a round or a person that is in the log",
		"review_papers":           "has a trigger for a review that somebody else gets; who wrote when is in the row itself",
		"review_answers":          "is what somebody wrote, which is never in the log",
		"review_told":             "is who already got which message",
		"review_ended":            "is what a round that ended looked like, and its end is in the log",
		"review_ended_people":     "is what a round that ended looked like, and its end is in the log",
	}
	rows, err := s.db.Query(t.Context(), `SELECT c.relname FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace
		AND (SELECT coalesce(bit_or(g.tgtype), 0) & 28 FROM pg_trigger g WHERE g.tgrelid = c.oid AND g.tgname LIKE 'log\_%' AND NOT g.tgisinternal) <> 28`)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range found {
		if without[name] == "" {
			t.Errorf("changes to %s aren't in the log: add a trigger like those in migration 0008", name)
		}
	}
}
