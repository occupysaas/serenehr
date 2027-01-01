package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/bamboohr/bamboohrtest"
	"github.com/occupysaas/serenehr/internal/imports"
)

// resting is an account with time off. Noor has days that accrue, Ivo has hours, Pia left.
func resting() *bamboohrtest.Fake {
	fake := acme()
	fake.Tables, fake.Rows, fake.Lists = nil, nil, fake.Lists[1:]
	fake.Fields = append(fake.Fields[:6:6], object{"id": 77, "name": "Department", "type": "list", "alias": "department"})
	fake.Types = []object{{"id": 78, "name": "Vacation", "units": "days"}, {"id": 79, "name": "Sick", "units": "hours"}, {"id": 80, "name": "Parental", "units": "days"}}
	fake.Policies = []object{{"id": 5, "timeOffTypeId": 78, "name": "Full-time", "type": "accruing"}, {"id": 6, "timeOffTypeId": 79, "name": "Sick", "type": "manual"},
		{"id": 7, "timeOffTypeId": 80, "name": "Open", "type": "discretionary"}, {"id": 8, "timeOffTypeId": 78, "name": "Nobody's", "type": "manual"}}
	fake.Assigned = map[string][]object{"11": {{"timeOffPolicyId": 5, "timeOffTypeId": 78}, {"timeOffPolicyId": 7, "timeOffTypeId": 80}}, "12": {{"timeOffPolicyId": 5, "timeOffTypeId": 78}, {"timeOffPolicyId": 6, "timeOffTypeId": 79}}}
	fake.Balances = map[string][]object{
		"11": {balance(78, "days", "12.5", "3", "accruing"), balance(80, "days", "0", "0", "discretionary")},
		"12": {balance(78, "days", "-1.25", "0", "accruing"), balance(79, "hours", "20.3333", "4", "manual")},
	}
	fake.Requests = []object{
		leave("901", "11", 78, "approved", "days", "2025-12-30", "1", "2025-12-31", "1"),
		leave("902", "11", 78, "approved", "days", "2026-06-12", "1", "2026-06-15", "1", "2026-06-16", "1"),
		leave("903", "11", 78, "approved", "days", "2026-02-02", "1"),
		leave("904", "12", 79, "approved", "hours", "2026-03-03", "4"),
		leave("905", "11", 78, "denied", "days", "2026-07-01", "1"),
		leave("906", "13", 78, "approved", "days", "2022-03-01", "1"),
	}
	return fake
}

func balance(kind int, units, amount, used, policy string) object {
	return object{"timeOffType": fmt.Sprint(kind), "name": "x", "units": units, "balance": amount, "policyType": policy, "usedYearToDate": used}
}

// leave is a request. days are pairs of a day and what it takes.
func leave(id, person string, kind int, state, units string, days ...string) object {
	dates, all := object{}, []string{}
	var sum float64
	for i := 0; i < len(days); i += 2 {
		var n float64
		_, _ = fmt.Sscan(days[i+1], &n)
		dates[days[i]] = days[i+1]
		all, sum = append(all, days[i]), sum+n
	}
	name := map[int]string{78: "Vacation", 79: "Sick", 80: "Parental", 81: "Jury duty"}[kind]
	return object{"id": id, "employeeId": person, "name": "x", "start": all[0], "end": all[len(all)-1], "created": "2025-11-01", "status": object{"status": state}, "type": object{"id": kind, "name": name},
		"amount": object{"unit": units, "amount": sum}, "dates": dates, "notes": object{"employee": "my knee"}}
}

// movedIn is a site whose people came from the account already.
func movedIn(t *testing.T, fake *bamboohrtest.Fake) (*site, *client, *clock) {
	t.Helper()
	s, ada, now := newAccount(t, fake)
	read := readAll(ada)
	with := everythingNew(ada, read)
	with.Seen = account(ada, 200, "/preview", read, with).at("digest").(string)
	account(ada, 200, "", read, with)
	return s, ada, now
}

// readAway reads time off and holidays, as the page does.
func readAway(c *client, day string) *imports.AwaySnapshot {
	t := c.site.t
	t.Helper()
	s := &imports.AwaySnapshot{Day: day, Notes: true, Holidays: []bamboohr.Holiday{}, Requests: []bamboohr.AwayRequest{}, People: []imports.AwayPerson{}}
	s.Read.TimeOff, s.Read.Holidays = true, true
	layout := ask(c, 200, "time-off/layout", nil)
	s.Site = "acme"
	s.Types, s.Policies = again[[]bamboohr.AwayType](t, layout.at("types")), again[[]bamboohr.AwayPolicy](t, layout.at("policies"))
	parts := c.want(200, "GET", readPath+"/parts?site=acme", "")
	for _, id := range parts.at("people").([]any) {
		one := again[imports.AwayPerson](t, ask(c, 200, "time-off/person", object{"person": id, "day": day}).body)
		one.ID = id.(string)
		s.People = append(s.People, one)
	}
	for year := again[int](t, parts.at("from")); year <= 2028; year++ {
		for _, q := range again[[]bamboohr.AwayRequest](t, ask(c, 200, "time-off/requests", object{"year": year, "notes": true}).at("requests")) {
			if !slices.ContainsFunc(s.Requests, func(o bamboohr.AwayRequest) bool { return o.ID == q.ID }) {
				s.Requests = append(s.Requests, q)
			}
		}
	}
	s.Holidays = append(s.Holidays, again[[]bamboohr.Holiday](t, ask(c, 200, "holidays", object{"page": 1}).at("holidays"))...)
	return s
}

func TestAwayParts(t *testing.T) {
	t.Parallel()
	s, ada, _ := newAccount(t, resting())
	s.hire(ada, "Lena", "Koch", `,"hireDate":"2001-05-01"`)
	parts := ada.want(200, "GET", readPath+"/parts?site=acme", "")
	equal(t, "before", plainJSON(parts.body), `{"can":{"files":true,"holidays":true,"newTypes":true,"timeOff":true},"from":2026,"last":{"files":null,"people":null,"timeOff":null},"people":[]}`)
	s, ada, _ = movedIn(t, resting())
	parts = ada.want(200, "GET", readPath+"/parts?site=https://acme.bamboohr.com", "")
	equal(t, "after", fmt.Sprint(parts.at("people"), parts.at("from"), parts.at("last", "people") != nil), "[11 12 13] 2019 true")
	equal(t, "another account", fmt.Sprint(ada.want(200, "GET", readPath+"/parts?site=other", "").at("people")), "[]")
	equal(t, "without one", fmt.Sprint(ada.want(200, "GET", readPath+"/parts", "").at("people")), "[]")
	s.signIn("mei@example.com").want(403, "GET", readPath+"/parts?site=acme", "")
	s.anonymous().want(401, "GET", readPath+"/parts?site=acme", "")
}

func TestAwayReport(t *testing.T) {
	t.Parallel()
	fake := resting()
	s, ada, _ := movedIn(t, fake)
	const types = "/api/serenehr/1/time-off/types"
	vacation := ada.want(201, "POST", types, `{"name":"vacation","units":"days"}`).at("id").(string)
	ada.want(201, "POST", types, `{"name":"Sick","units":"days"}`)
	r := account(ada, 200, "/time-off/report", readAway(ada, "2026-06-15"), nil)
	equal(t, "counts", plainJSON([]any{r.at("people"), r.at("requests"), r.at("holidays")}), `[3,{"approved":5,"denied":1},0]`)
	equal(t, "categories", plainJSON(r.at("suggested", "types")), `{"78":"`+vacation+`","79":"new","80":"new"}`)
	equal(t, "policies", plainJSON(r.at("suggested", "policies")), `{"5":{"earning":"2026-06-16","to":""},"6":{"earning":"","to":"new"},"7":{"earning":"","to":"new"}}`)
	equal(t, "what there is", plainJSON(r.at("policies")), `[{"id":"5","kind":"accruing","name":"Full-time","people":2,"type":"78"},{"id":"6","kind":"manual","name":"Sick","people":1,"type":"79"},{"id":"7","kind":"discretionary","name":"Open","people":1,"type":"80"}]`)
	gaps := func(r reply) string {
		return plainJSON([]any{r.at("strangers"), r.at("hidden"), r.at("lacking"), r.at("unseen"), r.at("waiting"), r.at("odd"), r.at("gaps")})
	}
	equal(t, "no gaps", gaps(r), `[0,[],[],[],[],[],false]`)

	fake.Hide("12", "timeOff")
	fake.Balances["11"] = fake.Balances["11"][1:]
	fake.Balances["13"] = []object{balance(79, "hours", "1", "2", "manual")}
	odd := leave("907", "11", 81, "approved", "days", "2026-04-01", "1")
	odd["amount"] = object{"unit": "days", "amount": 2}
	fake.Requests = append(fake.Requests, odd, leave("908", "12", 78, "requested", "days", "2026-08-03", "1", "2026-08-04", "1"), leave("909", "99", 78, "approved", "days", "2026-08-03", "1"))
	r = account(ada, 200, "/time-off/report", readAway(ada, "2026-06-15"), nil)
	equal(t, "gaps", gaps(r), `[1,["Ivi Marin"],[{"name":"Noor Haddad","type":"Vacation"}],[{"name":"Pia Holm","type":"Sick"}],[{"end":"2026-08-04","name":"Ivi Marin","start":"2026-08-03","type":"Vacation"}],`+
		`[{"end":"2026-04-01","name":"Noor Haddad","start":"2026-04-01","type":"Jury duty"}],true]`)
	equal(t, "a deleted category", plainJSON(r.at("types", 3)), `{"deleted":true,"id":"81","name":"Jury duty","units":"days"}`)
	equal(t, "without a policy that is known", plainJSON(r.at("policies", 2)), `{"id":"t79","kind":"manual","name":"","people":1,"type":"79"}`)

	// What became of a category and a policy counts, whatever they are called now.
	ill := ada.want(201, "POST", types, `{"name":"Illness","units":"hours"}`).at("id").(string)
	byHand := ada.want(201, "POST", types+"/"+vacation+"/policies", `{"name":"Kept","kind":"manual"}`).at("id").(string)
	if _, err := s.db.Exec(t.Context(), "INSERT INTO imported_ids (site, kind, source, ours) VALUES ('acme', 'timeOffType', '79', $1), ('acme', 'timeOffPolicy', '5', $2)", ill, byHand); err != nil {
		t.Fatal(err)
	}
	fake.Balances["11"] = append(fake.Balances["11"], balance(78, "days", "1", "0", "accruing"))
	r = account(ada, 200, "/time-off/report", readAway(ada, "2026-06-15"), nil)
	equal(t, "what it became", plainJSON([]any{r.at("suggested", "types", "79"), r.at("suggested", "policies", "5", "to"), r.at("lacking")}), `["`+ill+`","`+byHand+`",[]]`)

	// Somebody who may not make categories, and somebody who may not see time off.
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	s.role(ada, "Movers", s.number(ada, "rosa@example.com"), `"employees.add"`, `{"scope":"everyone","field":"timeOff","level":"edit"}`)
	rosa := s.signIn("rosa@example.com")
	read := readAway(rosa, "2026-06-15")
	account(rosa, 403, "/time-off/report", read, nil)
	read.Read.Holidays, read.Holidays = false, []bamboohr.Holiday{}
	r = account(rosa, 200, "/time-off/report", read, nil)
	equal(t, "nothing new for Rosa", plainJSON([]any{r.at("suggested", "types"), r.at("ours", "canAdd")}), `[{"78":"`+vacation+`","79":"`+ill+`","80":"","81":""},false]`)
	s.role(ada, "Hands", s.number(ada, "mei@example.com"), `"employees.add","holidays.manage"`, "")
	mei := s.signIn("mei@example.com")
	account(mei, 403, "/time-off/report", read, nil)
	account(s.anonymous(), 401, "/time-off/report", read, nil)
}

func TestAwaySnapshot(t *testing.T) {
	t.Parallel()
	_, ada, _ := movedIn(t, resting())
	good := readAway(ada, "2026-06-15")
	for name, spoil := range map[string]func(s *imports.AwaySnapshot){
		"site":           func(s *imports.AwaySnapshot) { s.Site = "evil.example/" },
		"day":            func(s *imports.AwaySnapshot) { s.Day = "2026-02-30" },
		"nothing":        func(s *imports.AwaySnapshot) { s.Read.TimeOff, s.Read.Holidays = false, false },
		"category twice": func(s *imports.AwaySnapshot) { s.Types = append(s.Types, s.Types[0]) },
		"units":          func(s *imports.AwaySnapshot) { s.Types[0].Units = "weeks" },
		"policy twice":   func(s *imports.AwaySnapshot) { s.Policies = append(s.Policies, s.Policies[0]) },
		"kind":           func(s *imports.AwaySnapshot) { s.Policies[0].Kind = "magic" },
		"person twice":   func(s *imports.AwaySnapshot) { s.People = append(s.People, s.People[0]) },
		"balance":        func(s *imports.AwaySnapshot) { s.People[0].Balances[0].Amount = "1e5" },
		"balance twice": func(s *imports.AwaySnapshot) {
			s.People[0].Balances = append(s.People[0].Balances, s.People[0].Balances[0])
		},
		"request twice":     func(s *imports.AwaySnapshot) { s.Requests = append(s.Requests, s.Requests[0]) },
		"state":             func(s *imports.AwaySnapshot) { s.Requests[0].State = "pondered" },
		"amount":            func(s *imports.AwaySnapshot) { s.Requests[0].Days[0].Amount = "-1" },
		"day outside":       func(s *imports.AwaySnapshot) { s.Requests[0].Days[0].Day = "2031-01-01" },
		"day twice":         func(s *imports.AwaySnapshot) { s.Requests[0].Days = append(s.Requests[0].Days, s.Requests[0].Days[0]) },
		"end before start":  func(s *imports.AwaySnapshot) { s.Requests[0].End = "2001-01-01" },
		"zero in a note":    func(s *imports.AwaySnapshot) { s.Requests[0].Note = "a\x00" },
		"notes, not wanted": func(s *imports.AwaySnapshot) { s.Notes = false },
		"holiday":           func(s *imports.AwaySnapshot) { s.Holidays = []bamboohr.Holiday{{ID: "x"}} },
	} {
		bad := again[imports.AwaySnapshot](t, good)
		spoil(&bad)
		if got := account(ada, 400, "/time-off/report", bad, nil).at("error", "fields"); got == nil {
			t.Errorf("%s: no reason", name)
		}
	}
	account(ada, 400, "/time-off/report", strings.Replace(plainJSON(good), `"day"`, `"extra":1,"day"`, 1), nil)
	good.Site = "other"
	equal(t, "nobody is noted", account(ada, 409, "/time-off/report", good, nil).at("error", "fields", "reason"), "people")
}
