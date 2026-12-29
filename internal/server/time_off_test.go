package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

func TestTimeOff(t *testing.T) {
	t.Parallel()
	s := newSiteOf(t, &company.Company{Now: func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }})
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	ada, rosa, mei := s.signIn("ada@example.com"), s.signIn("rosa@example.com"), s.signIn("mei@example.com")
	const settings, types = "/api/serenehr/1/time-off", "/api/serenehr/1/time-off/types"
	boss := s.hire(ada, "Rosa", "Diaz", `,"hireDate":"2020-01-01"`)
	own := s.hire(ada, "Mei", "Tanaka", `,"hireDate":"2020-01-01"`)
	other := s.hire(ada, "Jonas", "Weber", `,"hireDate":"2020-01-01"`)
	s.link(ada, boss, "rosa@example.com")
	s.link(ada, own, "mei@example.com")
	ada.want(200, "POST", people+"/"+own+"/tables/jobInfo", `{"date":"2020-01-01","reportsTo":"`+boss+`"}`)

	add := func(path, body string) string {
		t.Helper()
		return ada.want(201, "POST", path, body).at("id").(string)
	}
	vacation := add(types, `{"name":"Vacation","units":"days"}`)
	sick := add(types, `{"name":"Sick leave","units":"hours"}`)
	add(types, `{"name":"Volunteering","units":"hours"}`)
	full := add(types+"/"+vacation+"/policies", `{"name":"Full-time","kind":"manual"}`)
	part := add(types+"/"+vacation+"/policies", `{"name":"Part-time","kind":"manual"}`)
	open := add(types+"/"+sick+"/policies", `{"name":"As needed","kind":"discretionary"}`)
	ada.want(409, "POST", types, `{"name":"vacation","units":"days"}`)
	ada.want(409, "POST", types+"/"+vacation+"/policies", `{"name":"FULL-TIME","kind":"manual"}`)
	ada.want(400, "POST", types, `{"name":" ","units":"days"}`)
	ada.want(400, "POST", types, `{"name":"X","units":"weeks"}`)
	ada.want(400, "POST", types+"/"+vacation+"/policies", `{"name":"X","kind":"accruing"}`)
	ada.want(404, "POST", types+"/999/policies", `{"name":"X","kind":"manual"}`)
	ada.want(404, "PUT", types+"/999", `{"name":"X","units":"days"}`)
	ada.want(404, "PUT", settings+"/policies/999", `{"name":"X","archived":false}`)

	assigned := func(id string) string { return "/api/v1_1/employees/" + id + "/time_off/policies" }
	adjust := func(id string) string { return "/api/v1/employees/" + id + "/time_off/balance_adjustment" }
	calculator := func(id string) string { return "/api/v1/employees/" + id + "/time_off/calculator" }
	shown := func(id string) string { return "/api/serenehr/1/employees/" + id + "/time-off" }
	give := func(policy string) string { return `[{"timeOffPolicyId":` + policy + `,"accrualStartDate":null}]` }
	entry := func(kind, day, amount string) string {
		return fmt.Sprintf(`{"date":%q,"timeOffTypeId":%s,"amount":%s,"note":"Agreed"}`, day, kind, amount)
	}

	// Policies. The other one of the same type takes its place.
	ada.want(200, "PUT", assigned(own), `[{"timeOffPolicyId":`+full+`,"accrualStartDate":"2026-01-01"},{"timeOffPolicyId":`+open+`,"accrualStartDate":null}]`)
	got := ada.want(200, "PUT", assigned(own), give(part))
	equal(t, "assigned", len(got.body.([]any)), 2)
	equal(t, "as a number", fmt.Sprint(got.at(0, "timeOffPolicyId")), part)
	equal(t, "as text", mei.want(200, "GET", assigned(own), "").at(0, "timeOffPolicyId"), part)
	ada.want(400, "PUT", assigned(own), `[{"timeOffPolicyId":`+full+`,"accrualStartDate":null},{"timeOffPolicyId":`+part+`,"accrualStartDate":null}]`)
	for _, body := range []string{`[]`, `{}`, give("999"), `[{"accrualStartDate":null}]`, `[{"timeOffPolicyId":` + full + `,"accrualStartDate":"soon"}]`} {
		ada.want(400, "PUT", assigned(own), body)
	}
	equal(t, "nothing changed", ada.want(200, "GET", assigned(own), "").at(0, "timeOffPolicyId"), part)

	// Balances are exact, and rounded only when they are shown.
	for _, one := range [][2]string{{"2026-01-01", "20"}, {"2026-02-01", "0.3333"}, {"2026-03-01", "0.3333"}, {"2026-04-01", "-0.0016"}, {"2026-07-01", "5"}} {
		ada.want(201, "PUT", adjust(own), entry(vacation, one[0], one[1]))
	}
	s.exec("INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount) VALUES ($1::text::bigint, $2::text::bigint, '2025-12-30', 'used', -1), ($1::text::bigint, $2::text::bigint, '2026-05-04', 'used', -2.5)", own, vacation)
	balance := func(query string) string {
		t.Helper()
		one := mei.want(200, "GET", calculator(own)+query, "").at(1)
		return fmt.Sprint(one.(map[string]any)["balance"], " ", one.(map[string]any)["usedYearToDate"])
	}
	equal(t, "today", balance(""), "17.17 2.50")
	equal(t, "rounded", balance("?precision=0"), "17 3")
	equal(t, "exactly", balance("?precision=4"), "17.1650 2.5000")
	equal(t, "before", balance("?end=2025-12-31"), "-1.00 1.00")
	equal(t, "later", balance("?end=2026-12-31"), "22.17 2.50")
	equal(t, "not limited", mei.want(200, "GET", calculator(own), "").at(0, "policyType"), "discretionary")
	for _, query := range []string{"?precision=5", "?end=tomorrow", "?start=2026-01-01"} {
		mei.want(400, "GET", calculator(own)+query, "")
	}
	mei.want(404, "GET", calculator("0"), "")
	ada.want(404, "GET", calculator("999"), "")

	// Every number is explained, also what was planned.
	explained := mei.want(200, "GET", shown(own)+"/"+vacation+"/entries", "")
	equal(t, "entries", len(explained.at("entries").([]any)), 7)
	equal(t, "newest", explained.at("entries", 0, "balance"), "22.165")
	equal(t, "amount", explained.at("entries", 0, "amount"), "5")
	equal(t, "note", explained.at("entries", 0, "note"), "Agreed")
	equal(t, "by", explained.at("entries", 0, "by"), "Ada Bello")
	equal(t, "today's", explained.at("entries", 1, "balance"), "17.165")
	equal(t, "of another", len(ada.want(200, "GET", shown(other)+"/"+vacation+"/entries", "").at("entries").([]any)), 0)

	for _, body := range []string{entry(vacation, "2026-01-01", "1.23456"), entry(vacation, "2026-01-01", "100000"), entry(vacation, "2026-01-01", `"x"`), entry(vacation, "2026-13-01", "1"),
		entry("999", "2026-01-01", "1"), entry(sick, "2026-01-01", "1"), `{"timeOffTypeId":` + vacation + `,"date":"2026-01-01"}`} {
		ada.want(400, "PUT", adjust(own), body)
	}
	ada.want(400, "PUT", adjust(other), entry(vacation, "2026-01-01", "1"))

	// The units say what the entries mean.
	ada.want(409, "PUT", types+"/"+vacation, `{"name":"Vacation","units":"hours"}`)
	ada.want(204, "PUT", types+"/"+sick, `{"name":"Sick","units":"days"}`)

	// Without the policy the entries stay, and count again with the next.
	ada.want(204, "DELETE", shown(own)+"/"+vacation+"/policy", "")
	equal(t, "only the other", len(mei.want(200, "GET", calculator(own), "").body.([]any)), 1)
	equal(t, "still there", mei.want(200, "GET", shown(own), "").at("balances", 1, "balance"), "17.17")
	equal(t, "no policy", mei.want(200, "GET", shown(own), "").at("balances", 1, "policyId"), nil)
	ada.want(200, "PUT", assigned(own), give(full))
	equal(t, "again", balance(""), "17.17 2.50")

	// What is listed. Without the permission, only what one has.
	names := func(c *client, query string) (names string) {
		t.Helper()
		for _, one := range c.want(200, "GET", "/api/v1/meta/time_off/types"+query, "").at("timeOffTypes").([]any) {
			names += one.(map[string]any)["name"].(string) + ";"
		}
		return names
	}
	equal(t, "types", names(ada, ""), "Sick;Vacation;Volunteering;")
	equal(t, "Ada can request", names(ada, "?mode=request"), "")
	equal(t, "Mei's types", names(mei, ""), "Sick;Vacation;")
	equal(t, "Monday", mei.want(200, "GET", "/api/v1/meta/time_off/types", "").at("defaultHours", 0, "name"), "Monday")
	equal(t, "Sunday", mei.want(200, "GET", "/api/v1/meta/time_off/types", "").at("defaultHours", 6, "amount"), "0")
	ada.want(400, "GET", "/api/v1/meta/time_off/types?mode=all", "")
	equal(t, "policies", len(ada.want(200, "GET", "/api/v1/meta/time_off/policies", "").body.([]any)), 3)

	// Archived: nobody new gets it, and whoever has it keeps it.
	ada.want(204, "PUT", settings+"/policies/"+full, `{"name":"Full-time","archived":true}`)
	equal(t, "policies left", len(ada.want(200, "GET", "/api/v1/meta/time_off/policies", "").body.([]any)), 2)
	ada.want(400, "PUT", assigned(other), give(full))
	equal(t, "kept", balance(""), "17.17 2.50")
	equal(t, "people", ada.want(200, "GET", types, "").at("types", 1, "policies", 1, "people"), float64(1))

	// Someone who isn't allowed. A manager sees the balances of their people by default, and
	// can't change them.
	rosa.want(200, "GET", calculator(own), "")
	equal(t, "Rosa can't edit", rosa.want(200, "GET", shown(own), "").at("canEdit"), false)
	for _, c := range []*client{mei, rosa} {
		c.want(403, "PUT", adjust(own), entry(vacation, "2026-01-01", "100"))
		c.want(403, "PUT", assigned(own), give(part))
		c.want(403, "DELETE", shown(own)+"/"+vacation+"/policy", "")
		for _, path := range []string{calculator(other), assigned(other), shown(other), shown(other) + "/" + vacation + "/entries", types, "/api/v1/meta/time_off/policies"} {
			c.want(403, "GET", path, "")
		}
		c.want(403, "POST", types, `{"name":"X","units":"days"}`)
		c.want(403, "PUT", types+"/"+vacation, `{"name":"X","units":"days"}`)
		c.want(403, "POST", types+"/"+vacation+"/policies", `{"name":"X","kind":"manual"}`)
		c.want(403, "PUT", settings+"/policies/"+part, `{"name":"X","archived":false}`)
	}
	for _, path := range []string{calculator(own), assigned(own), shown(own), shown(own) + "/" + vacation + "/entries", types, "/api/v1/meta/time_off/policies", "/api/v1/meta/time_off/types"} {
		s.anonymous().want(401, "GET", path, "")
	}
	// Seeing someone isn't enough to see their time off.
	s.role(ada, "Reception", s.number(ada, "mei@example.com"), "", `{"scope":"everyone","field":"jobTitle","level":"view"}`)
	mei.want(200, "GET", people+"/"+other, "")
	mei.want(403, "GET", calculator(other), "")
	equal(t, "profile", mei.want(200, "GET", "/api/serenehr/1/employees/"+other+"/profile", "").at("canSeeTimeOff"), false)
	s.role(ada, "Time", s.number(ada, "mei@example.com"), `"timeoff.manage"`, `{"scope":"everyone","field":"timeOff","level":"edit"}`)
	mei.want(200, "PUT", assigned(other), give(part))
	mei.want(201, "PUT", adjust(other), entry(vacation, "2026-01-01", "3"))
	mei.want(200, "GET", types, "")
}

func TestTimeOffLimit(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	const types, policies = "/api/serenehr/1/time-off/types", "/api/serenehr/1/time-off/policies/"
	vacation := ada.want(201, "POST", types, `{"name":"Vacation","units":"days"}`).at("id").(string)
	add := func(body string) string {
		t.Helper()
		return ada.want(201, "POST", types+"/"+vacation+"/policies", body).at("id").(string)
	}
	full := add(`{"name":"Full-time","kind":"manual","below":"2.5"}`)
	add(`{"name":"Part-time","kind":"manual"}`)
	below := func(at int) any {
		t.Helper()
		return ada.want(200, "GET", types, "").at("types", 0, "policies", at, "below")
	}
	equal(t, "given", below(0), "2.5")
	equal(t, "not given", below(1), "0")
	for _, bad := range []string{"-1", "x", "1.23456", "", "100000"} {
		ada.want(400, "POST", types+"/"+vacation+"/policies", fmt.Sprintf(`{"name":"Other","kind":"manual","below":%q}`, bad))
		ada.want(400, "PUT", policies+full, fmt.Sprintf(`{"name":"Full-time","archived":false,"below":%q}`, bad))
	}
	ada.want(204, "PUT", policies+full, `{"name":"Full-time","archived":false}`)
	equal(t, "kept", below(0), "2.5")
	ada.want(204, "PUT", policies+full, `{"name":"Full-time","archived":false,"below":"0"}`)
	equal(t, "changed", below(0), "0")

	// What waits is in the units of the category too.
	id := s.hire(ada, "Mei", "Tanaka", "")
	s.exec(`INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends) VALUES ($1::text::bigint, $2::text::bigint, 'requested', '2026-01-05', '2026-01-05')`, id, vacation)
	ada.want(409, "PUT", types+"/"+vacation, `{"name":"Vacation","units":"hours"}`)
}
