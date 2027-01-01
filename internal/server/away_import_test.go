package server

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	equal(t, "before", plainJSON(parts.body), `{"can":{"files":true,"holidays":true,"newTypes":true,"timeOff":true},"from":2026,"last":{"files":null,"people":null,"timeOff":null},"people":[],"today":"2026-06-15"}`)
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
	read := readAway(ada, "2026-06-15")
	account(rosa, 403, "/time-off/report", read, nil)
	read.Read.Holidays, read.Holidays = false, []bamboohr.Holiday{}
	r = account(rosa, 200, "/time-off/report", read, nil)
	equal(t, "nothing new for Rosa", plainJSON([]any{r.at("suggested", "types"), r.at("ours", "canAdd")}), `[{"78":"`+vacation+`","79":"`+ill+`","80":"","81":""},false]`)
	equal(t, "a name that Rosa may not see", fmt.Sprint(r.at("hidden")), "[#12]")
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

const monthlyTwo = `{"every":"month","carryOver":"01-01","levels":[{"after":0,"unit":"days","amount":"2"}]}`

// moving is an account whose people are here, with a category and a policy that accrues.
type moving struct {
	*site
	ada       *client
	now       *clock
	fake      *bamboohrtest.Fake
	day       string
	vacation  string
	accruing  string
	noor, ivo string
	pia       string
}

func newMoving(t *testing.T, fake *bamboohrtest.Fake) *moving {
	t.Helper()
	m := &moving{fake: fake, day: "2026-06-15"}
	m.site, m.ada, m.now = movedIn(t, fake)
	const types = "/api/serenehr/1/time-off/types"
	m.vacation = m.ada.want(201, "POST", types, `{"name":"Vacation","units":"days"}`).at("id").(string)
	m.accruing = m.ada.want(201, "POST", types+"/"+m.vacation+"/policies", `{"name":"Ours","kind":"accruing","schedule":`+monthlyTwo+`}`).at("id").(string)
	id := func(source string) string {
		return m.text("SELECT ours FROM imported_ids WHERE kind = 'person' AND source = $1", source)
	}
	m.noor, m.ivo, m.pia = id("11"), id("12"), id("13")
	return m
}

// suggests are the suggested choices, with our policy for the one that accrues.
func (m *moving) suggests(read any) *imports.AwayChoices {
	m.t.Helper()
	with := again[imports.AwayChoices](m.t, account(m.ada, 200, "/time-off/report", read, nil).at("suggested"))
	if p, ok := with.Policies["5"]; ok && p.To == "" {
		p.To = m.accruing
		with.Policies["5"] = p
	}
	return &with
}

// bring reads, looks at the preview and imports. It fails if the two aren't the same.
func (m *moving) bring(change func(*imports.AwayChoices)) string {
	m.t.Helper()
	read := readAway(m.ada, m.day)
	with := m.suggests(read)
	if change != nil {
		change(with)
	}
	preview := account(m.ada, 200, "/time-off/preview", read, with)
	with.Seen = preview.at("digest").(string)
	done := account(m.ada, 200, "/time-off", read, with)
	equal(m.t, "the import beside the preview", plainJSON(done.body), plainJSON(preview.body))
	// An answer that was lost: the same again changes nothing.
	writes := func(told string) bool {
		return slices.ContainsFunc([]string{"added", "changed", "+", "made", "given"}, func(word string) bool { return strings.Contains(told, word) })
	}
	told := awayTold(done)
	if writes(told) || done.at("linked") == true {
		twice := account(m.ada, 409, "/time-off", read, with)
		if got := awayTold(reply{m.t, twice.at("result")}); writes(got) || twice.at("result", "linked") == true {
			m.t.Errorf("the same again: %s", got)
		}
	}
	return told
}

// has is the balance and what was used this year for each category, as BambooHR's API has it.
func (m *moving) has(person, day string) string {
	m.t.Helper()
	var all []string
	for _, one := range m.ada.want(200, "GET", "/api/v1/employees/"+person+"/time_off/calculator?precision=4&end="+day, "").body.([]any) {
		one := one.(map[string]any)
		all = append(all, fmt.Sprint(one["name"], " ", one["balance"], " ", one["usedYearToDate"]))
	}
	return strings.Join(all, ", ")
}

// awayTold is a result in short.
func awayTold(r reply) string {
	r.t.Helper()
	result := again[struct {
		Made   []struct{ What, Source, Name string }
		People []struct {
			Name       string
			Categories []struct {
				Type, Policy, Before, Added, After, Problem string
				Given, Kept                                 bool
				Next                                        *struct{ Date, Amount string }
			}
			Requests []struct{ Type, Start, State, What, Problem, Day string }
		}
		Holidays []struct{ Name, Date, What, Problem string }
		Linked   bool
	}](r.t, r.body)
	var all []string
	for _, one := range result.Made {
		all = append(all, "made "+one.What+" "+one.Name)
	}
	for _, p := range result.People {
		all = append(all, p.Name)
		for _, c := range p.Categories {
			line := "  " + strings.TrimSpace(c.Type+" "+c.Policy)
			if c.Given {
				line += " given"
			}
			if c.Kept {
				line += " kept"
			}
			if c.Added != "" {
				line += " " + c.Before + "+" + c.Added + "=" + c.After
			}
			if c.Next != nil {
				line += " next " + c.Next.Date + " " + c.Next.Amount
			}
			if c.Problem != "" {
				line += " !" + c.Problem
			}
			all = append(all, line)
		}
		for _, q := range p.Requests {
			line := "  - " + q.Type + " " + q.Start + " " + q.State + " " + q.What
			if q.Problem != "" {
				line = strings.TrimSuffix(line, "leftOut") + "!" + q.Problem + q.Day
			}
			all = append(all, line)
		}
	}
	for _, h := range result.Holidays {
		line := h.Name + " " + h.Date + " " + h.What
		if h.Problem != "" {
			line += " !" + h.Problem
		}
		all = append(all, line)
	}
	return strings.Join(all, "\n")
}

func lines(all ...string) string { return strings.Join(all, "\n") }

func TestAwayImport(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	m.addUser("noor@example.com", "Noor Haddad", false)
	m.link(m.ada, m.noor, "noor@example.com")
	equal(t, "first", m.bring(nil), lines("made type Sick", "made type Parental", "made policy Sick", "made policy Open",
		"Noor Haddad", "  Vacation Ours given 0+12.5=12.5 next 2026-06-30 1", "  Parental Open given",
		"  - Vacation 2025-12-30 approved added", "  - Vacation 2026-02-02 approved added", "  - Vacation 2026-06-12 approved added", "  - Vacation 2026-07-01 denied added",
		"Ivi Marin", "  Vacation Ours given 0+-1.25=-1.25 next 2026-06-30 1", "  Sick Sick given 0+20.3333=20.3333", "  - Sick 2026-03-03 approved added",
		"Pia Holm", "  - Vacation 2022-03-01 approved added"))
	equal(t, "Noor", m.has(m.noor, "2026-06-15"), "Parental 0.0000 0.0000, Vacation 12.5000 3.0000")
	equal(t, "Noor later", m.has(m.noor, "2026-06-30"), "Parental 0.0000 0.0000, Vacation 12.5000 4.0000")
	equal(t, "Ivo", m.has(m.ivo, "2026-06-15"), "Sick 20.3333 4.0000, Vacation -1.2500 0.0000")
	equal(t, "again", m.bring(nil), "")
	equal(t, "nobody was told", m.text("SELECT (SELECT count(*) FROM notifications) + (SELECT count(*) FROM notification_deliveries) || ''"), "0")
	equal(t, "the list", m.text("SELECT string_agg(source || ' ' || added || ' ' || changed || ' ' || same || ' ' || left_out, ', ' ORDER BY id) FROM imports WHERE source = 'timeOff'"), "timeOff 0 3 0 0, timeOff 0 0 3 0")
	equal(t, "when", m.ada.want(200, "GET", readPath+"/parts?site=acme", "").at("last", "timeOff") != nil, true)
	equal(t, "the note", m.text("SELECT DISTINCT note FROM time_off_requests"), "my knee")
	equal(t, "what was opened is in the log", m.text("SELECT (count(*) > 0)::text FROM log WHERE action = 'view' AND fields = '{timeOff}' AND employees @> ARRAY[$1::text::bigint]", m.noor), "true")
}

func TestAwayAgain(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	m.bring(nil)
	m.now.set(t, "2026-06-20T12:00:00Z")
	m.ada, m.day = m.signIn("ada@example.com"), "2026-06-20"
	// Noor has 11.5 by now. Three days come back, and another one is taken.
	m.fake.Requests[1]["status"] = object{"status": "canceled"}
	m.fake.Requests[3] = leave("904", "12", 79, "approved", "hours", "2026-03-03", "2", "2026-03-04", "2")
	m.fake.Requests = append(m.fake.Requests, leave("910", "11", 78, "approved", "days", "2026-06-10", "1"))
	m.fake.Balances["11"][0] = balance(78, "days", "13.5", "2", "accruing")
	m.fake.Balances["12"][0] = balance(78, "days", "3", "0", "accruing")
	m.ada.want(201, "PUT", "/api/v1/employees/"+m.noor+"/time_off/balance_adjustment", `{"date":"2026-06-18","timeOffTypeId":`+m.vacation+`,"amount":5,"note":"Extra"}`)
	equal(t, "what changed there", m.bring(nil), lines("Noor Haddad", "  Vacation Ours 16.5+-3=13.5", "  - Vacation 2026-06-10 approved added", "  - Vacation 2026-06-12 canceled changed",
		"Ivi Marin", "  Vacation Ours -1.25+4.25=3", "  - Sick 2026-03-03 approved changed"))
	equal(t, "Noor", m.has(m.noor, "2026-06-20"), "Parental 0.0000 0.0000, Vacation 13.5000 2.0000")
	equal(t, "Ivo", m.has(m.ivo, "2026-06-20"), "Sick 20.3333 4.0000, Vacation 3.0000 0.0000")

	// One is canceled only here: what came back stays.
	id := m.text("SELECT id::text FROM time_off_requests WHERE starts = '2026-02-02'")
	m.ada.want(200, "PUT", statusPath(id), `{"status":"canceled"}`)
	equal(t, "after canceling", m.has(m.noor, "2026-06-20"), "Parental 0.0000 0.0000, Vacation 14.5000 1.0000")
	equal(t, "canceled only here", m.bring(nil), lines("Noor Haddad", "  Vacation Ours !canceledHere", "  - Vacation 2026-02-02 approved !canceledHere"))
	equal(t, "it stays", m.has(m.noor, "2026-06-20"), "Parental 0.0000 0.0000, Vacation 14.5000 1.0000")
	m.fake.Requests[2]["status"] = object{"status": "canceled"}
	m.fake.Balances["11"][0] = balance(78, "days", "14.5", "1", "accruing")
	equal(t, "canceled there too", m.bring(nil), "")
	// What was denied or canceled there and is approved now becomes approved.
	m.fake.Requests[2]["status"], m.fake.Requests[4]["status"] = object{"status": "approved"}, object{"status": "approved"}
	m.fake.Balances["11"][0] = balance(78, "days", "13.5", "2", "accruing")
	equal(t, "approved after all", m.bring(nil), lines("Noor Haddad", "  Vacation Ours 14.5+-1=13.5", "  - Vacation 2026-02-02 approved changed", "  - Vacation 2026-07-01 approved changed"))
	equal(t, "Noor in the end", m.has(m.noor, "2026-06-20"), "Parental 0.0000 0.0000, Vacation 13.5000 2.0000")
	equal(t, "Noor in July", m.has(m.noor, "2026-07-01"), "Parental 0.0000 0.0000, Vacation 13.5000 3.0000")
}

func TestAwayLeftOut(t *testing.T) {
	t.Parallel()
	fake := resting()
	fake.Balances["12"] = fake.Balances["12"][:1]
	fake.Requests = append(fake.Requests, leave("907", "11", 81, "approved", "days", "2026-04-01", "1"), leave("908", "12", 78, "requested", "days", "2026-08-03", "1"),
		leave("909", "12", 78, "approved", "days", "2026-07-10", "1"), leave("911", "13", 78, "approved", "days", "2026-08-01", "1"), leave("912", "12", 78, "approved", "days", "2026-07-13", "0.5"))
	m := newMoving(t, fake)
	const types = "/api/serenehr/1/time-off/types"
	open := m.ada.want(201, "POST", types+"/"+m.vacation+"/policies", `{"name":"No limit","kind":"discretionary"}`).at("id").(string)
	m.ada.want(200, "PUT", "/api/v1_1/employees/"+m.noor+"/time_off/policies", `[{"timeOffPolicyId":`+open+`}]`)
	volunteer := m.ada.want(201, "POST", types, `{"name":"Volunteering","units":"hours"}`).at("id").(string)
	free := m.ada.want(201, "POST", types+"/"+volunteer+"/policies", `{"name":"Free","kind":"discretionary"}`).at("id").(string)
	m.ada.want(200, "PUT", "/api/v1_1/employees/"+m.ivo+"/time_off/policies", `[{"timeOffPolicyId":`+free+`}]`)
	m.ada.want(201, "PUT", askPath(m.ivo), asked("approved", volunteer, "2026-07-10", "2026-07-10", ""))

	read := readAway(m.ada, m.day)
	with := m.suggests(read)
	with.Gaps = false
	equal(t, "the gaps have to be seen", account(m.ada, 400, "/time-off/preview", read, with).at("error", "fields", "gaps") != nil, true)
	equal(t, "left out", m.bring(func(c *imports.AwayChoices) { c.Gaps = true }), lines("made type Sick", "made type Parental", "made type Jury duty", "made policy Sick", "made policy Open",
		"Noor Haddad", "  Vacation No limit kept !otherKind", "  Parental Open given", "  - Jury duty 2026-04-01 approved added",
		"Ivi Marin", "  Vacation Ours given 0+-1.25=-1.25 next 2026-06-30 1", "  Sick !noBalance", "  - Vacation 2026-07-10 approved !taken2026-07-10", "  - Vacation 2026-07-13 approved added", "  - Vacation 2026-08-03 requested !waiting",
		"Pia Holm", "  - Vacation 2022-03-01 approved added", "  - Vacation 2026-08-01 approved !noPolicy"))
	equal(t, "the deleted category", m.text("SELECT archived::text FROM time_off_types WHERE name = 'Jury duty'"), "true")
	equal(t, "nothing of those", m.text("SELECT string_agg(starts::text, ' ' ORDER BY starts) FROM time_off_requests WHERE imported"), "2022-03-01 2026-04-01 2026-07-13")

	// Choices that can't be.
	for name, change := range map[string]func(*imports.AwayChoices){
		"types":    func(c *imports.AwayChoices) { delete(c.Types, "80") },
		"policies": func(c *imports.AwayChoices) { c.Policies["5"] = imports.PolicyChoice{} },
		"earning":  func(c *imports.AwayChoices) { c.Policies["5"] = imports.PolicyChoice{To: m.accruing} },
	} {
		with := m.suggests(read)
		with.Gaps = true
		change(with)
		if account(m.ada, 400, "/time-off/preview", read, with).at("error", "fields", name) == nil {
			t.Errorf("%s: no reason", name)
		}
	}
	for name, change := range map[string]func(*imports.AwayChoices){
		"hours for days":         func(c *imports.AwayChoices) { c.Types["78"] = volunteer },
		"one for two":            func(c *imports.AwayChoices) { c.Types["80"] = c.Types["78"] },
		"no limit for a limit":   func(c *imports.AwayChoices) { c.Policies["5"] = imports.PolicyChoice{To: open} },
		"a new one that accrues": func(c *imports.AwayChoices) { c.Policies["5"] = imports.PolicyChoice{To: "new"} },
		"another category's":     func(c *imports.AwayChoices) { c.Policies["7"] = imports.PolicyChoice{To: open} },
	} {
		with := m.suggests(read)
		with.Gaps = true
		change(with)
		if account(m.ada, 400, "/time-off/preview", read, with).at("error", "fields") == nil {
			t.Errorf("%s: no reason", name)
		}
	}
}

func TestAwayKeepOnly(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	// The same request is here already, and the category isn't copied for the others.
	equal(t, "kept", m.bring(func(c *imports.AwayChoices) {
		c.Types["79"], c.Types["80"] = "", ""
		c.Policies["5"] = imports.PolicyChoice{To: "keep"}
	}), lines("made keep Full-time", "Noor Haddad", "  Vacation Full-time given 0+12.5=12.5",
		"  - Vacation 2025-12-30 approved added", "  - Vacation 2026-02-02 approved added", "  - Vacation 2026-06-12 approved added", "  - Vacation 2026-07-01 denied added",
		"Ivi Marin", "  Vacation Full-time given 0+-1.25=-1.25", "Pia Holm", "  - Vacation 2022-03-01 approved added"))
	equal(t, "nobody earns", m.has(m.noor, "2027-12-31"), "Vacation 11.5000 0.0000")
	equal(t, "nothing of the others", m.text("SELECT count(*)::text FROM time_off_types"), "1")
}

func TestAwayHereAlready(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	m.ada.want(200, "PUT", "/api/v1_1/employees/"+m.noor+"/time_off/policies", `[{"timeOffPolicyId":`+m.accruing+`,"accrualStartDate":"2026-06-01"}]`)
	m.ada.want(201, "PUT", "/api/v1/employees/"+m.noor+"/time_off/balance_adjustment", `{"date":"2026-06-01","timeOffTypeId":`+m.vacation+`,"amount":20,"note":""}`)
	m.exec(`WITH q AS (INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends) VALUES ($1::text::bigint, $2::text::bigint, 'approved', '2026-02-02', '2026-02-02') RETURNING id, employee_id, type_id),
		d AS (INSERT INTO time_off_request_days (request_id, day, amount) SELECT id, '2026-02-02', 1 FROM q)
		INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, request_id) SELECT employee_id, type_id, '2026-02-02', 'used', -1, id FROM q`, m.noor, m.vacation)
	equal(t, "found", strings.Split(m.bring(nil), "Ivi Marin")[0], lines("made type Sick", "made type Parental", "made policy Sick", "made policy Open",
		"Noor Haddad", "  Vacation Ours 19+-6.5=12.5", "  Parental Open given", "  - Vacation 2025-12-30 approved added", "  - Vacation 2026-02-02 approved changed", "  - Vacation 2026-06-12 approved added", "  - Vacation 2026-07-01 denied added", ""))
	equal(t, "Noor", m.has(m.noor, "2026-06-15"), "Parental 0.0000 0.0000, Vacation 12.5000 3.0000")
	equal(t, "once, with the note from there", m.text("SELECT string_agg(note, ',') FROM time_off_requests WHERE starts = '2026-02-02'"), "my knee")
	m.exec("UPDATE time_off_requests SET note = 'ours' WHERE starts = '2026-02-02'")
	equal(t, "what was written here stays", m.bring(nil), "")
}

func TestAwayDay(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	read := readAway(m.ada, m.day)
	with := m.suggests(read)
	with.Seen = account(m.ada, 200, "/time-off/preview", read, with).at("digest").(string)
	before := m.tables()
	m.now.set(t, "2026-06-16T00:00:01Z")
	equal(t, "after midnight", account(m.ada, 409, "/time-off", read, with).at("error", "fields", "reason"), "day")
	equal(t, "a preview after midnight", account(m.ada, 409, "/time-off/preview", read, with).at("error", "fields", "reason"), "day")
	equal(t, "nothing was written", m.tables(), before)
}

func TestAwayHolidays(t *testing.T) {
	t.Parallel()
	fake := resting()
	day := func(id int, name, start, mode string, more object) object {
		audience := object{"mode": mode, "filterListValueIds": []int{}, "specificEmployeeIds": []int{}, "additionalEmployeeIds": []int{}, "exemptEmployeeIds": []int{}}
		for name, value := range more {
			audience[name] = value
		}
		return object{"id": id, "name": name, "startDate": start, "endDate": nil, "isPublic": true, "countryCodes": []string{"NL"}, "audience": audience, "holidayPay": nil}
	}
	fake.Holidays = []object{
		day(1, "New Year", "2027-01-01", "ALL_EMPLOYEES", nil),
		day(2, "Print Day", "2027-02-01", "FILTERED", object{"filterListValueIds": []int{81}, "exemptEmployeeIds": []int{12}}),
		day(3, "Founders", "2027-03-01", "SPECIFIC_EMPLOYEES", object{"specificEmployeeIds": []int{11}}),
		day(4, "Nobody's", "2027-04-01", "FILTERED", object{"filterListValueIds": []int{82}}),
		day(5, "A stranger's", "2027-05-01", "SPECIFIC_EMPLOYEES", object{"specificEmployeeIds": []int{11, 99}}),
		day(6, "Paid", "2027-06-01", "ALL_EMPLOYEES", nil),
		day(7, "By Hand", "2027-07-01", "ALL_EMPLOYEES", nil),
		day(8, "Nowhere", "2027-08-01", "ALL_EMPLOYEES", nil),
	}
	fake.Holidays[5]["holidayPay"] = object{"mode": "HOURS_BY_STATUS", "defaultHours": "8", "multiplier": nil, "hoursByEmploymentStatus": []object{{"employmentStatusListValueId": 91, "hours": "4"}}}
	fake.Holidays[7]["countryCodes"] = []string{"XX"}
	m := newMoving(t, fake)
	m.options(m.ada, "department", "Design")
	m.exec("INSERT INTO imported_ids (site, kind, source, ours) VALUES ('acme', 'choice', '77/81', $1), ('acme', 'choice', 'jobInfo/102/81', $1), ('acme', 'choice', 'employmentStatus/121/91', (SELECT min(id)::text FROM list_options WHERE list = 'employmentHistoryStatus'))", m.optionID("department", "Design"))
	m.ada.want(201, "POST", "/api/v1/holidays", `{"name":"by hand","startDate":"2027-07-01","isPublic":false,"audience":{"mode":"ALL_EMPLOYEES"}}`)
	only := func(read *imports.AwaySnapshot) *imports.AwaySnapshot {
		read.Read.TimeOff, read.Types, read.Policies, read.People, read.Requests = false, nil, nil, nil, nil
		return read
	}
	bring := func() string {
		t.Helper()
		read := only(readAway(m.ada, "2020-01-01"))
		with := m.suggests(read)
		with.Seen = account(m.ada, 200, "/time-off/preview", read, with).at("digest").(string)
		return awayTold(account(m.ada, 200, "/time-off", read, with))
	}
	equal(t, "first", bring(), lines("New Year 2027-01-01 added", "Print Day 2027-02-01 added", "Founders 2027-03-01 added", "Nobody's 2027-04-01 leftOut !audience", "A stranger's 2027-05-01 leftOut !audience",
		"Paid 2027-06-01 added", "By Hand 2027-07-01 changed", "Nowhere 2027-08-01 leftOut !countryCodes"))
	equal(t, "they are here", m.text("SELECT string_agg(name, ', ' ORDER BY starts) FROM holidays WHERE deleted_at IS NULL"), "New Year, Print Day, Founders, Paid, By Hand")
	equal(t, "who has it", m.text("SELECT (audience->'filterListValueIds')::text || ' ' || (audience->'exemptEmployeeIds')::text FROM holidays WHERE name = 'Print Day'"), "["+m.optionID("department", "Design")+"] ["+m.ivo+"]")
	equal(t, "how it is paid", m.text("SELECT pay->>'defaultHours' || ' ' || (pay->'hoursByEmploymentStatus'->0->>'hours') FROM holidays WHERE name = 'Paid'"), "8.00 4.00")
	m.exec("UPDATE holidays SET deleted_at = now() WHERE name = 'Founders'")
	fake.Holidays[0]["startDate"] = "2027-01-02"
	equal(t, "again", bring(), lines("New Year 2027-01-02 changed", "Founders 2027-03-01 added", "Nobody's 2027-04-01 leftOut !audience", "A stranger's 2027-05-01 leftOut !audience", "Nowhere 2027-08-01 leftOut !countryCodes"))
}

func TestAwayAccess(t *testing.T) {
	t.Parallel()
	m := newMoving(t, resting())
	read := readAway(m.ada, m.day)
	with := m.suggests(read)
	timeOff := *read
	timeOff.Read.Holidays = false
	const everyone = `{"scope":"everyone","field":"timeOff","level":"edit"}`
	all := `"employees.add","timeoff.manage","holidays.manage"`
	for i, one := range []struct {
		permissions, access string
		read                *imports.AwaySnapshot
	}{
		{`"timeoff.manage","holidays.manage"`, everyone, read},
		{all, "", read},
		{all, `{"scope":"everyone","field":"timeOff","level":"view"}`, read},
		{all, `{"scope":"below","field":"timeOff","level":"edit"}`, read},
		{`"employees.add","holidays.manage"`, everyone, read},
		{`"employees.add","timeoff.manage"`, everyone, read},
	} {
		email := fmt.Sprintf("user%d@example.com", i)
		m.addUser(email, "Somebody Else", false)
		m.role(m.ada, "Role "+email, m.number(m.ada, email), one.permissions, one.access)
		c := m.signIn(email)
		account(c, 403, "/time-off/preview", one.read, with)
		account(c, 403, "/time-off", one.read, with)
	}
	equal(t, "nothing came", m.text("SELECT (SELECT count(*) FROM time_off_requests) + (SELECT count(*) FROM time_off_entries) + (SELECT count(*) FROM imports WHERE source = 'timeOff') || ''"), "0")
	// Without the right to add, what is here can be used.
	m.addUser("mover@example.com", "Mover", false)
	m.role(m.ada, "Mover", m.number(m.ada, "mover@example.com"), `"employees.add"`, everyone)
	with.Types["79"], with.Types["80"] = "", ""
	account(m.signIn("mover@example.com"), 200, "/time-off/preview", &timeOff, with)
	account(m.anonymous(), 401, "/time-off/preview", read, with)
}

// Reading asks for the same rights as importing, although the key is the person's own.
func TestAwayReading(t *testing.T) {
	t.Parallel()
	s, ada, _ := movedIn(t, resting())
	routes := map[string]object{"time-off/layout": nil, "time-off/person": {"person": "11", "day": "2026-06-15"}, "time-off/requests": {"year": 2026, "notes": true}, "holidays": {"page": 1}}
	for i, one := range []struct {
		permissions, access string
		may                 string
	}{
		{`"employees.add"`, "", ""},
		{`"employees.add"`, `{"scope":"everyone","field":"timeOff","level":"view"}`, ""},
		{`"employees.add"`, `{"scope":"everyone","field":"timeOff","level":"edit"}`, "time-off/layout time-off/person time-off/requests"},
		{`"employees.add","holidays.manage"`, "", "time-off/layout holidays"},
	} {
		email := fmt.Sprintf("reader%d@example.com", i)
		s.addUser(email, "Somebody Else", false)
		s.role(ada, "Role "+email, s.number(ada, email), one.permissions, one.access)
		c := s.signIn(email)
		for route, with := range routes {
			want := 403
			if slices.Contains(strings.Fields(one.may), route) {
				want = 200
			}
			ask(c, want, route, with)
		}
	}
}

func TestAwayOtherCategory(t *testing.T) {
	t.Parallel()
	fake := resting()
	fake.Requests = append(fake.Requests, leave("920", "11", 78, "approved", "days", "2026-08-03", "1"))
	m := newMoving(t, fake)
	m.bring(nil)
	before := m.has(m.noor, "2026-08-31")
	// It is another category now, and the balance of the earlier one doesn't come.
	fake.Requests[len(fake.Requests)-1] = leave("920", "11", 80, "approved", "days", "2026-08-03", "1")
	vacation := fake.Balances["11"]
	fake.Balances["11"] = vacation[1:]
	gaps := func(c *imports.AwayChoices) { c.Gaps = true }
	equal(t, "without the balance", m.bring(gaps), lines("Noor Haddad", "  Vacation !noBalance", "  - Parental 2026-08-03 approved !otherCategory"))
	equal(t, "it stays", m.has(m.noor, "2026-08-31"), before)
	fake.Balances["11"] = vacation
	equal(t, "the category isn't copied", m.bring(func(c *imports.AwayChoices) { c.Types["78"] = "" }), lines("Noor Haddad", "  - Parental 2026-08-03 approved !otherCategory"))
	equal(t, "it stays again", m.has(m.noor, "2026-08-31"), before)
	equal(t, "with both", m.bring(nil), lines("Noor Haddad", "  - Parental 2026-08-03 approved changed"))
	equal(t, "it moved", m.text("SELECT t.name FROM time_off_requests q JOIN time_off_types t ON t.id = q.type_id WHERE q.starts = '2026-08-03'"), "Parental")
}

func TestAwayWithoutPolicy(t *testing.T) {
	t.Parallel()
	fake := resting()
	fake.Requests = append(fake.Requests, leave("921", "13", 78, "denied", "days", "2026-08-03", "1"))
	m := newMoving(t, fake)
	const types = "/api/serenehr/1/time-off/types"
	byHand := m.ada.want(201, "POST", types+"/"+m.vacation+"/policies", `{"name":"By hand","kind":"manual"}`).at("id").(string)
	m.ada.want(200, "PUT", "/api/v1_1/employees/"+m.pia+"/time_off/policies", `[{"timeOffPolicyId":`+byHand+`}]`)
	m.ada.want(201, "PUT", "/api/v1/employees/"+m.pia+"/time_off/balance_adjustment", `{"date":"2026-06-01","timeOffTypeId":`+m.vacation+`,"amount":10,"note":""}`)
	m.bring(nil)
	equal(t, "Pia", m.has(m.pia, "2026-06-15"), "Vacation 10.0000 0.0000")
	// No balance had taken what came as a record, so nothing comes back.
	m.ada.want(200, "PUT", statusPath(m.text("SELECT id::text FROM time_off_requests WHERE starts = '2022-03-01'")), `{"status":"canceled"}`)
	equal(t, "after canceling", m.has(m.pia, "2026-06-15"), "Vacation 10.0000 0.0000")
	fake.Requests[5]["status"] = object{"status": "canceled"}
	fake.Requests[6]["status"] = object{"status": "approved"}
	equal(t, "approved without a policy", m.bring(nil), lines("Pia Holm", "  - Vacation 2026-08-03 approved !noPolicy"))
	equal(t, "nothing is taken", m.has(m.pia, "2026-08-31"), "Vacation 10.0000 0.0000")
}

func TestAwayUnknown(t *testing.T) {
	t.Parallel()
	fake := resting()
	// A category that isn't in the list, and policies that BambooHR doesn't name.
	fake.Assigned = nil
	fake.Balances = map[string][]object{
		"11": {balance(80, "days", "0", "0", "discretionary"), balance(90, "days", "12", "0", "manual")},
		"13": {balance(80, "days", "15", "0", "manual"), balance(91, "days", "0", "0", "manual")},
	}
	fake.Requests = nil
	_, ada, _ := movedIn(t, fake)
	r := account(ada, 200, "/time-off/report", readAway(ada, "2026-06-15"), nil)
	equal(t, "the category", plainJSON(r.at("types").([]any)[3:]), `[{"deleted":true,"id":"90","name":"","units":"days"}]`)
	equal(t, "two policies", plainJSON([]any{r.at("suggested", "policies", "t80"), r.at("suggested", "policies", "t80-discretionary"), r.at("suggested", "policies", "t90")}), `[{"earning":"","to":"new"},{"earning":"","to":"new"},{"earning":"","to":"new"}]`)
}

// An import works when everything else holds the other connections, or it would wait for itself.
func TestAwayOneConnection(t *testing.T) {
	t.Parallel()
	fake := resting()
	fake.Requests = append(fake.Requests, leave("922", "11", 78, "approved", "days", "2026-08-03", "0.5"), leave("923", "11", 78, "approved", "days", "2026-08-03", "0.5"))
	m := newMoving(t, fake)
	var held []*pgxpool.Conn
	for range m.db.Config().MaxConns - 1 {
		c, err := m.db.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			for _, c := range held {
				c.Release()
			}
		})
	}
	defer release()
	stuck := time.AfterFunc(20*time.Second, func() {
		t.Error("it waits for another connection")
		release()
	})
	defer stuck.Stop()
	m.bring(nil)
}
