package server

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

const awayPath = "/api/serenehr/1/away"

// crew is an office on 2026-06-15 with more people. Rosa leads Mei and Omar, and Mei leads
// Noa. Ben and Mei are in the workshop, and Lena leads Ben. Jonas is on his own.
type crew struct {
	*office
	omar, noa, ben    string
	omarC, noaC, benC *client
}

func (o *office) member(first, more string) (string, *client) {
	o.t.Helper()
	email := strings.ToLower(first) + "@example.com"
	o.addUser(email, first, false)
	id := o.hire(o.ada, first, "Adler", `,"hireDate":"2020-01-01"`)
	o.link(o.ada, id, email)
	if more != "" {
		o.ada.want(200, "POST", people+"/"+id+"/tables/jobInfo", `{"date":"2020-01-01",`+more+`}`)
	}
	return id, o.signIn(email)
}

func newCrew(t *testing.T) *crew {
	t.Helper()
	o := &crew{office: newOffice(t)}
	o.options(o.ada, "department", "Workshop", "Shop")
	o.options(o.ada, "location", "Bergen", "Porto")
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/jobInfo", `{"date":"2021-01-01","reportsTo":"`+o.boss+`","department":"Workshop","location":"Bergen"}`)
	o.omar, o.omarC = o.member("Omar", `"reportsTo":"`+o.boss+`","location":"Porto"`)
	o.noa, o.noaC = o.member("Noa", `"reportsTo":"`+o.mei+`"`)
	o.ben, o.benC = o.member("Ben", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	return o
}

// off writes a request with an amount on each day, and returns its id.
func (o *office) off(id, kind, state, from, to, amount string) (request int64) {
	o.t.Helper()
	if err := o.db.QueryRow(o.t.Context(), `WITH q AS (INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends, note) VALUES ($1::text::bigint, $2::text::bigint, $3, $4::text::date, $5::text::date, 'By the sea') RETURNING id),
			d AS (INSERT INTO time_off_request_days SELECT q.id, x, $6::text::numeric FROM q, generate_series($4::text::date, $5::text::date, interval '1 day') x)
		SELECT id FROM q`, id, kind, state, from, to, amount).Scan(&request); err != nil {
		o.t.Fatal(err)
	}
	return request
}

// absent tells who is away in a month: each name with the absences.
func absent(c *client, query string) string {
	c.site.t.Helper()
	var all []string
	for _, p := range c.want(200, "GET", awayPath+"?"+query, "").at("people").([]any) {
		p := p.(map[string]any)
		text := strings.Fields(p["name"].(string))[0]
		for _, a := range p["absences"].([]any) {
			a := a.(map[string]any)
			text += fmt.Sprintf(" %s..%s", a["start"].(string)[5:], a["end"].(string)[5:])
			if parts := a["parts"].([]any); len(parts) > 0 {
				text += fmt.Sprint(parts)
			}
		}
		all = append(all, text)
	}
	return strings.Join(all, ", ")
}

func names(c *client) string {
	c.site.t.Helper()
	return strings.ReplaceAll(absent(c, "month=2026-07"), " 07-06..07-06", "")
}

func TestWhoSeesWhom(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	for _, id := range []string{o.mei, o.boss, o.other, o.hr, o.omar, o.noa, o.ben} {
		o.off(id, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	}
	const all = "Ben, Jonas, Lena, Mei, Noa, Omar, Rosa"
	clients := map[string]*client{"Ada": o.ada, "Rosa": o.rosa, "Mei": o.meiC, "Jonas": o.jonas, "Lena": o.lena, "Omar": o.omarC, "Noa": o.noaC, "Ben": o.benC}
	check := func(when string, want map[string]string) {
		t.Helper()
		for _, name := range slices.Sorted(maps.Keys(want)) {
			equal(t, when+", "+name+" sees", names(clients[name]), want[name])
		}
	}
	check("at first", map[string]string{"Ada": all, "Lena": all, "Rosa": "Mei, Noa, Omar, Rosa", "Mei": "Ben, Mei, Noa, Omar, Rosa",
		"Omar": "Mei, Omar, Rosa", "Noa": "Mei, Noa", "Ben": "Ben, Lena, Mei", "Jonas": "Jonas"})

	// What is planned doesn't count yet.
	job := func(id, date, more string) {
		t.Helper()
		o.ada.want(200, "POST", people+"/"+id+"/tables/jobInfo", `{"date":"`+date+`","reportsTo":"`+o.hr+`"`+more+`}`)
	}
	job(o.ben, "2026-06-16", `,"department":"Shop"`)
	check("before the change", map[string]string{"Mei": "Ben, Mei, Noa, Omar, Rosa"})
	job(o.ben, "2026-06-15", `,"department":"Shop"`)
	check("after the change", map[string]string{"Mei": "Mei, Noa, Omar, Rosa", "Ben": "Ben, Lena"})

	// An account without a record sees whom a role shows it.
	o.addUser("kim@example.com", "Kim Berg", false)
	kim := o.signIn("kim@example.com")
	equal(t, "Kim sees", names(kim), "")
	o.role(o.ada, "Helpers", o.number(o.ada, "kim@example.com"), "", `{"scope":"everyone","field":"timeOff","level":"view"}`)
	equal(t, "Kim sees with a role", names(kim), all)

	settings := awayPath + "/settings"
	o.meiC.want(403, "PUT", settings, `{"everyone":true,"feeds":true}`)
	o.anonymous().want(401, "PUT", settings, `{"everyone":true,"feeds":true}`)
	o.anonymous().want(401, "GET", awayPath, "")
	o.ada.want(204, "PUT", settings, `{"everyone":true,"feeds":true}`)
	check("open to everyone", map[string]string{"Jonas": all, "Noa": all})
	entry := o.ada.want(200, "GET", "/api/serenehr/1/log?kind=changes", "")
	equal(t, "log", fmt.Sprint(entry.at("results", 0, "subject"), entry.at("results", 0, "fields")), "settings[awayEveryone]")
	equal(t, "settings", fmt.Sprint(o.ada.want(200, "GET", awayPath, "").at("settings")), "map[everyone:true feeds:true]")
	equal(t, "settings of others", o.meiC.want(200, "GET", awayPath, "").at("settings"), nil)

	// Who left sees nobody and is seen by nobody. Who hasn't started isn't seen either.
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/employmentStatus", `{"date":"2026-06-10","employmentStatus":"Terminated"}`)
	o.omarC.want(403, "GET", awayPath, "")
	later := o.hire(o.ada, "Zoe", "Adler", `,"hireDate":"2026-07-01"`)
	o.off(later, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	check("without Omar", map[string]string{"Ada": "Ben, Jonas, Lena, Mei, Noa, Rosa", "Jonas": "Ben, Jonas, Lena, Mei, Noa, Rosa"})
}

func TestAwaySaysNoReason(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	// Mei works 8 hours, from Monday to Thursday.
	o.off(o.mei, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	o.off(o.mei, o.sick, "approved", "2026-07-07", "2026-07-07", "4")
	o.off(o.mei, o.sick, "requested", "2026-07-08", "2026-07-08", "8")
	o.off(o.mei, o.sick, "denied", "2026-07-09", "2026-07-09", "8")
	o.off(o.mei, o.sick, "canceled", "2026-07-14", "2026-07-14", "8")
	o.off(o.mei, o.sick, "superceded", "2026-07-15", "2026-07-15", "8")
	equal(t, "Omar sees", absent(o.omarC, "month=2026-07"), "Mei 07-06..07-07[2026-07-07]")
	text := asJSON(o.omarC.want(200, "GET", awayPath+"?month=2026-07", "").body)
	for _, word := range []string{"Sick", "Vacation", "sea", "typeId", "amount", "units"} {
		if strings.Contains(text, word) {
			t.Errorf("the answer has %q: %s", word, text)
		}
	}
	// Half a day of each is a whole day, and Friday is free.
	o.off(o.mei, o.vacation, "approved", "2026-07-07", "2026-07-07", "0.5")
	o.off(o.mei, o.vacation, "approved", "2026-07-20", "2026-07-20", "1")
	o.off(o.mei, o.sick, "approved", "2026-07-23", "2026-07-23", "8")
	o.off(o.mei, o.vacation, "approved", "2026-07-27", "2026-07-27", "1")
	equal(t, "together", absent(o.omarC, "month=2026-07"), "Mei 07-06..07-07 07-20..07-20 07-23..07-27")
}

func TestAwayWindow(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	for _, day := range []string{"2026-05-14", "2026-05-19", "2027-06-14", "2027-06-16"} { // Tuesday is between the first two
		o.off(o.mei, o.vacation, "approved", day, day, "1")
	}
	o.off(o.omar, o.vacation, "approved", "2026-05-11", "2026-05-18", "1")
	equal(t, "before, for a colleague", absent(o.omarC, "month=2026-05"), "Mei 05-19..05-19, Omar 05-11..05-18")
	equal(t, "after, for a colleague", absent(o.omarC, "month=2027-06"), "Mei 06-14..06-14")
	equal(t, "an absence that began earlier", absent(o.meiC, "month=2026-05"), "Mei 05-14..05-14 05-19..05-19, Omar 05-15..05-18")
	equal(t, "for whoever may see it", absent(o.lena, "month=2027-06"), "Mei 06-14..06-14 06-16..06-16")
	answer := o.omarC.want(200, "GET", awayPath, "")
	equal(t, "window", fmt.Sprint(answer.at("today"), answer.at("first"), answer.at("last")), "2026-06-152026-05-152027-06-15")
	for _, query := range []string{"month=2026-13", "month=2026", "month=9999-12", "who=boss", "department=x", "page=0"} {
		o.omarC.want(400, "GET", awayPath+"?"+query, "")
	}
}

func TestAwayFilter(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	for _, id := range []string{o.mei, o.boss, o.omar, o.noa, o.ben, o.hr} {
		o.off(id, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	}
	only := func(c *client, query string) string {
		t.Helper()
		return strings.ReplaceAll(absent(c, "month=2026-07&"+query), " 07-06..07-06", "")
	}
	option := func(list, name string) (id string) {
		t.Helper()
		if err := o.db.QueryRow(t.Context(), "SELECT id::text FROM list_options WHERE list = $1 AND name = $2", list, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	equal(t, "reports", only(o.rosa, "who=reports"), "Mei, Omar")
	equal(t, "reports of someone without", only(o.omarC, "who=reports"), "")
	equal(t, "has reports", fmt.Sprint(o.rosa.want(200, "GET", awayPath, "").at("reports"), o.omarC.want(200, "GET", awayPath, "").at("reports")), "true false")
	o.addUser("eve@example.com", "Eve Lind", true)
	eve := o.hire(o.ada, "Eve", "Lind", "")
	o.link(o.ada, eve, "eve@example.com")
	o.ada.want(200, "POST", people+"/"+o.noa+"/tables/jobInfo", `{"date":"2026-06-01","reportsTo":"`+eve+`"}`)
	equal(t, "reports of an administrator", only(o.signIn("eve@example.com"), "who=reports"), "Noa")

	o.ada.want(204, "PUT", "/api/serenehr/1/directory/fields", `{"fields":["department"]}`)
	workshop, bergen := option("department", "Workshop"), option("location", "Bergen")
	equal(t, "department", only(o.meiC, "department="+workshop), "Ben, Mei")
	for name, c := range map[string]*client{"Omar": o.omarC, "Lena": o.lena} {
		equal(t, name+" learns no location", only(c, "location="+bergen), "")
		equal(t, name+" is offered none", len(c.want(200, "GET", awayPath, "").at("locations").([]any)), map[string]int{"Omar": 1, "Lena": 0}[name])
	}
	o.ada.want(204, "PUT", "/api/serenehr/1/directory/fields", `{"fields":["location"]}`)
	equal(t, "location", only(o.omarC, "location="+bergen), "Mei")
	equal(t, "locations", asJSON(o.omarC.want(200, "GET", awayPath, "").at("locations")), `[{"id":"`+bergen+`","name":"Bergen"},{"id":"`+option("location", "Porto")+`","name":"Porto"}]`)
	equal(t, "departments", asJSON(o.omarC.want(200, "GET", awayPath, "").at("departments")), "[]")

	// Holidays are those that the person has.
	o.holiday("2026-07-04", "Founders' Day")
	equal(t, "holidays", asJSON(o.omarC.want(200, "GET", awayPath+"?month=2026-07", "").at("holidays")), `[{"end":"2026-07-04","name":"Founders' Day","start":"2026-07-04"}]`)
}

func TestManyAway(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.exec(`INSERT INTO employees (first_name, last_name, hire_date) SELECT 'Kai', lpad(n::text, 3, '0'), '2020-01-01' FROM generate_series(1, 101) n`)
	o.exec(`INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends) SELECT id, $1::text::bigint, 'approved', '2026-07-06', '2026-07-06' FROM employees WHERE first_name = 'Kai'`, o.vacation)
	o.exec(`INSERT INTO time_off_request_days SELECT id, starts, 1 FROM time_off_requests`)
	for page, want := range map[string]string{"1": "100 true", "2": "1 false"} {
		answer := o.ada.want(200, "GET", awayPath+"?month=2026-07&page="+page, "")
		equal(t, "page "+page, fmt.Sprint(len(answer.at("people").([]any)), " ", answer.at("hasMore")), want)
	}
}
