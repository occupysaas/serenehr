package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"runtime"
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

const (
	whosOut   = "/api/v1/time_off/whos_out"
	whosOutV1 = "/api/v1/whos-out"
)

// items tells the time off in an answer: who, from when to when, the id and the type.
func items(all any) string {
	var out []string
	for _, i := range all.([]any) {
		i := i.(map[string]any)
		if i["type"] == "holiday" {
			out = append(out, fmt.Sprint(i["name"], " ", i["start"].(string)[5:], "..", i["end"].(string)[5:]))
			continue
		}
		text := fmt.Sprint(i["employeeId"], " ", i["start"].(string)[5:], "..", i["end"].(string)[5:], " #", i["id"])
		if i["timeOffTypeId"] != nil {
			text += fmt.Sprint(" type ", i["timeOffTypeId"])
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func TestWhosOut(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	first := o.off(o.mei, o.vacation, "approved", "2026-06-29", "2026-06-29", "1")
	second := o.off(o.mei, o.sick, "approved", "2026-06-30", "2026-06-30", "8")
	o.off(o.mei, o.sick, "requested", "2026-06-24", "2026-06-24", "8")
	today := o.off(o.omar, o.vacation, "approved", "2026-06-10", "2026-06-15", "1")
	past := o.off(o.mei, o.vacation, "approved", "2026-05-11", "2026-05-20", "1")
	o.holiday("2026-06-19", "Founders' Day")
	o.holiday("2026-06-30", "Too late")
	get := func(c *client, path string) string {
		t.Helper()
		return items(c.want(200, "GET", path, "").body)
	}
	// Today and the 14 days after it, which is June 29.
	want := fmt.Sprintf("%s 06-10..06-15 #%d, Founders' Day 06-19..06-19, %s 06-29..06-30 #%d", o.omar, today, o.mei, first)
	equal(t, "without dates", get(o.omarC, whosOut), want)
	equal(t, "without a filter", get(o.omarC, whosOut+"?filter=off"), want)
	equal(t, "from a day", get(o.omarC, whosOut+"?start=2026-06-28"), fmt.Sprintf("%s 06-29..06-30 #%d, Too late 06-30..06-30", o.mei, first))
	june := "?start=2026-06-29&end=2026-06-30"
	equal(t, "each request", get(o.lena, whosOut+june), fmt.Sprintf("%s 06-29..06-29 #%d, %s 06-30..06-30 #%d, Too late 06-30..06-30", o.mei, first, o.mei, second))
	equal(t, "long ago", get(o.omarC, whosOut+"?start=2020-01-01&end=2026-05-31"), fmt.Sprintf("%s 05-15..05-20 #%d", o.mei, past))
	equal(t, "long ago, for whoever may", get(o.lena, whosOut+"?start=2020-01-01&end=2026-05-31"), fmt.Sprintf("%s 05-11..05-20 #%d", o.mei, past))
	equal(t, "name", o.omarC.want(200, "GET", whosOut+june, "").at(0, "name"), "Mei Tanaka")
	equal(t, "Jonas", get(o.jonas, whosOut), "Founders' Day 06-19..06-19")
	for _, query := range []string{"?start=x", "?end=2026-06-31", "?start=2026-06-15&end=2026-06-14", "?filter=on"} {
		o.omarC.want(400, "GET", whosOut+query, "")
	}
	o.anonymous().want(401, "GET", whosOut, "")
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/employmentStatus", `{"date":"2026-06-10","employmentStatus":"Terminated"}`)
	o.omarC.want(403, "GET", whosOut, "")
	o.omarC.want(403, "GET", whosOutV1+june, "")
}

func TestWhosOutV1(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	first := o.off(o.mei, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	second := o.off(o.mei, o.sick, "approved", "2026-07-07", "2026-07-07", "8")
	omar := o.off(o.omar, o.vacation, "approved", "2026-07-06", "2026-07-08", "1")
	const july = whosOutV1 + "?start=2026-07-01&end=2026-07-31"
	get := func(c *client, more string) string {
		t.Helper()
		return items(c.want(200, "GET", july+more, "").at("data"))
	}
	filter := func(text string) string { return "&filter=" + strings.ReplaceAll(text, " ", "%20") }
	mine := fmt.Sprintf("%s 07-06..07-08 #%d type %s", o.omar, omar, o.vacation)
	equal(t, "Omar", get(o.omarC, ""), fmt.Sprintf("%s 07-06..07-07 #%d, %s", o.mei, first, mine))
	each := fmt.Sprintf("%s 07-06..07-06 #%d type %s", o.mei, first, o.vacation)
	equal(t, "Lena", get(o.lena, ""), fmt.Sprintf("%s, %s, %s 07-07..07-07 #%d type %s", each, mine, o.mei, second, o.sick))
	answer := o.omarC.want(200, "GET", july, "")
	equal(t, "types", fmt.Sprintf("%T %T", answer.at("data", 0, "id"), answer.at("data", 0, "employeeId")), "string float64")
	if _, there := answer.at("data", 0).(map[string]any)["timeOffTypeId"]; there {
		t.Error("Omar gets the key of the reason")
	}
	equal(t, "without persons", answer.at("persons"), nil)

	equal(t, "one person", get(o.omarC, filter("employeeId eq "+o.omar)), mine)
	equal(t, "reports", get(o.omarC, "&directReportsOnly=true"), "")
	equal(t, "reports of Rosa", len(o.rosa.want(200, "GET", july+"&directReportsOnly=true", "").at("data").([]any)), 3)
	o.ada.want(204, "PUT", "/api/serenehr/1/directory/fields", `{"fields":["department","jobTitle"]}`)
	var workshop, bergen string
	if err := o.db.QueryRow(t.Context(), "SELECT min(id) FILTER (WHERE name = 'Workshop')::text, min(id) FILTER (WHERE name = 'Bergen')::text FROM list_options").Scan(&workshop, &bergen); err != nil {
		t.Fatal(err)
	}
	equal(t, "department", get(o.omarC, filter("department in ("+workshop+", 999999)")), fmt.Sprintf("%s 07-06..07-07 #%d", o.mei, first))
	equal(t, "a location that he can't know", get(o.omarC, filter("location eq "+bergen)), "")
	equal(t, "nobody has 0", get(o.ada, filter("division eq 0")), "")
	equal(t, "both", get(o.ada, filter("department eq "+workshop+" and location eq "+bergen+" and employeeId eq "+o.omar)), "")

	persons := o.omarC.want(200, "GET", july+"&includePersons=true", "").at("persons")
	equal(t, "persons", asJSON(persons.(map[string]any)[o.mei]), `{"displayName":"Mei Tanaka","firstName":"Mei","id":`+o.mei+`,"jobTitle":null,"lastName":"Tanaka","photoUrl":null}`)
	equal(t, "how many", len(persons.(map[string]any)), 2)

	for _, query := range []string{"", "?start=2026-07-01", "?start=2026-07-02&end=2026-07-01", "?start=2026-07-01&end=2027-07-02", "?start=2026-07-01&end=2026-07-32"} {
		o.omarC.want(422, "GET", whosOutV1+query, "")
	}
	o.omarC.want(200, "GET", whosOutV1+"?start=2026-07-01&end=2027-07-01", "")
	for _, more := range []string{"&pageSize=9", "&pageSize=101", "&page=0", filter("status eq 1"), filter("department gt 1"), filter("department in ()"), filter("employeeId eq 42 and"), filter("employeeId eq x"), filter("employeeId in (1 2)")} {
		o.omarC.want(422, "GET", july+more, "")
	}
	o.anonymous().want(401, "GET", july, "")

	o.exec(`INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends) SELECT $1::text::bigint, $2::text::bigint, 'approved', '2026-08-03', '2026-08-03' FROM generate_series(1, 21)`, o.omar, o.vacation)
	o.exec(`INSERT INTO time_off_request_days SELECT id, starts, 0.01 FROM time_off_requests WHERE starts = '2026-08-03'`)
	for page, want := range map[int]string{1: "10 false true", 2: "10 true true", 3: "1 true false"} {
		answer := o.lena.want(200, "GET", fmt.Sprintf("%s?start=2026-08-01&end=2026-08-31&pageSize=10&page=%d", whosOutV1, page), "")
		links := answer.at("_links").(map[string]any)
		equal(t, fmt.Sprint("page ", page), fmt.Sprint(len(answer.at("data").([]any)), links["prev"] != nil, links["next"] != nil), want)
		equal(t, "meta", asJSON(answer.at("meta")), fmt.Sprintf(`{"page":%d,"pageSize":10,"totalItems":21,"totalPages":3}`, page))
		if next, ok := links["next"].(map[string]any); ok && !strings.Contains(next["href"].(string), fmt.Sprintf("page=%d", page+1)) {
			t.Error(next)
		}
	}
}

const feedPath = awayPath + "/feed"

// read fetches something without signing in, and returns the status, the headers and the text.
func (s *site) read(path string) (int, http.Header, string) {
	s.t.Helper()
	res, err := http.Get(s.url + path)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, res.Header, strings.ReplaceAll(string(text), "\r\n ", "")
}

// subscribe makes a feed and returns its path.
func subscribe(c *client, team bool, language string) string {
	c.site.t.Helper()
	address := c.want(201, "POST", feedPath, fmt.Sprintf(`{"team":%t,"language":%q}`, team, language)).at("address").(string)
	path, ok := strings.CutPrefix(address, c.site.url)
	if !ok || !strings.HasSuffix(path, ".ics") {
		c.site.t.Fatal(address)
	}
	return path
}

func TestFeed(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.off(o.mei, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	o.off(o.mei, o.sick, "approved", "2026-07-07", "2026-07-07", "8")
	o.off(o.mei, o.sick, "approved", "2026-07-20", "2026-07-20", "4")
	o.off(o.mei, o.sick, "requested", "2026-08-03", "2026-08-03", "4")
	o.off(o.omar, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	o.off(o.omar, o.vacation, "approved", "2026-05-11", "2026-05-12", "1")
	titles := func(path string) string {
		t.Helper()
		status, _, text := o.read(path)
		if status != 200 {
			return fmt.Sprint(status)
		}
		var all []string
		for line := range strings.SplitSeq(text, "\r\n") {
			if title, ok := strings.CutPrefix(line, "SUMMARY:"); ok {
				all = append(all, title)
			}
		}
		return strings.Join(all, ", ")
	}
	equal(t, "none yet", asJSON(o.omarC.want(200, "GET", feedPath, "").body), `{"allowed":true,"feed":null}`)
	path := subscribe(o.omarC, true, "en")
	equal(t, "not used yet", o.omarC.want(200, "GET", feedPath, "").at("feed", "lastUsedAt"), nil)
	// Even their own from before the window isn't in it.
	const both = "Mei Tanaka is away, Omar Adler is away, Mei Tanaka is away for part of the day"
	equal(t, "with the team", titles(path), both)
	status, header, text := o.read(path)
	equal(t, "answer", fmt.Sprintf("%d %s %s %s", status, header.Get("Content-Type"), header.Get("Cache-Control"), header.Get("X-Robots-Tag")), "200 text/calendar; charset=utf-8 private, no-store noindex")
	for _, word := range []string{"Sick", "Vacation", "sea", "amount"} {
		if strings.Contains(text, word) {
			t.Errorf("the feed has %q:\n%s", word, text)
		}
	}
	feed := o.omarC.want(200, "GET", feedPath, "").at("feed").(map[string]any)
	if feed["team"] != true || feed["lastUsedAt"] == nil || len(feed) != 3 {
		t.Error(feed)
	}

	secret := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
	var kept string
	if err := o.db.QueryRow(t.Context(), "SELECT (SELECT string_agg(f::text, '') FROM away_feeds f) || (SELECT string_agg(l::text, '') FROM log l)").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(kept, secret) {
		t.Error("the database has the secret")
	}
	entry := o.ada.want(200, "GET", "/api/serenehr/1/log?kind=changes", "")
	equal(t, "log", fmt.Sprint(entry.at("results", 0, "action"), entry.at("results", 0, "subject"), entry.at("results", 0, "fields")), "addawayFeed[]")

	const none = `{"error":{"message":"There is no calendar at this address."}}`
	gone := func(what, path string) {
		t.Helper()
		status, _, text := o.read(path)
		equal(t, what, fmt.Sprint(status, " ", strings.TrimSpace(text)), "404 "+none)
	}
	base := path[:strings.LastIndex(path, "/")+1]
	gone("wrong", base+"wrong.ics")
	gone("without .ics", strings.TrimSuffix(path, ".ics"))
	own := subscribe(o.omarC, false, "de")
	gone("the old one", path)
	equal(t, "only their own", titles(own), "Omar Adler ist abwesend")
	o.omarC.want(204, "DELETE", feedPath, "")
	gone("ended", own)
	o.omarC.want(204, "DELETE", feedPath, "")

	o.omarC.want(400, "POST", feedPath, `{"team":true,"language":"xx"}`)
	o.omarC.want(400, "POST", feedPath, `{"language":"en"}`)
	o.anonymous().want(401, "POST", feedPath, `{"team":true,"language":"en"}`)
	token := o.omarC.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)
	for method, body := range map[string]string{"GET": "", "POST": `{"team":true,"language":"en"}`, "DELETE": ""} {
		o.withToken("omar@example.com", token).want(403, method, feedPath, body)
	}

	// What it has follows what the person may see at that moment.
	path = subscribe(o.omarC, true, "en")
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/jobInfo", `{"date":"2026-06-01","reportsTo":"`+o.hr+`"}`)
	equal(t, "another manager", titles(path), "Omar Adler is away")
	lena := subscribe(o.lena, true, "en")
	equal(t, "Lena", titles(lena), both)
	o.exec("UPDATE users SET active = false WHERE email = 'lena@example.com'")
	gone("account switched off", lena)
	o.exec("UPDATE users SET active = true WHERE email = 'lena@example.com'")
	o.ada.want(204, "PUT", awayPath+"/settings", `{"everyone":false,"feeds":false}`)
	gone("feeds switched off", lena)
	equal(t, "page", o.omarC.want(200, "GET", awayPath, "").at("feeds"), false)
	equal(t, "not allowed", asJSON(o.lena.want(200, "GET", feedPath, "").body), `{"allowed":false,"feed":null}`)
	o.lena.want(409, "POST", feedPath, `{"team":true,"language":"en"}`)
	o.ada.want(204, "PUT", awayPath+"/settings", `{"everyone":false,"feeds":true}`)
	gone("feeds switched on again", lena)
	equal(t, "page", o.omarC.want(200, "GET", awayPath, "").at("feeds"), true)
	path = subscribe(o.omarC, false, "en")
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/employmentStatus", `{"date":"2026-06-10","employmentStatus":"Terminated"}`)
	gone("left", path)
	o.omarC.want(403, "GET", feedPath, "")
}

// Not at the same time as other tests, because the log is everyone's.
func TestFeedSecretIsNotLogged(t *testing.T) {
	o := newOffice(t)
	path := subscribe(o.meiC, true, "en")
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	o.db.Close()
	status, _, _ := o.read(path)
	equal(t, "status", status, 500)
	secret := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
	if text := logs.String(); !strings.Contains(text, "request failed") || strings.Contains(text, secret) {
		t.Errorf("the log has: %s", text)
	}
}

func TestApproverSeesWhoElseIsAway(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	others := func(c *client, path string) string {
		t.Helper()
		var all []string
		for _, one := range c.want(200, "GET", path, "").at("requests").([]any) {
			all = append(all, asJSON(one.(map[string]any)["away"]))
		}
		return strings.Join(all, " ")
	}
	const waiting = "/api/serenehr/1/time-off/waiting"
	// Mei works from Monday to Thursday.
	first := o.ask("2026-07-06", "2026-07-13", "")
	equal(t, "nobody", others(o.rosa, waiting), `{"more":0,"names":[]}`)
	o.off(o.omar, o.vacation, "approved", "2026-07-08", "2026-07-08", "1")
	o.off(o.noa, o.vacation, "approved", "2026-07-10", "2026-07-10", "1") // Mei is free on that Friday
	o.off(o.noa, o.vacation, "approved", "2026-07-14", "2026-07-14", "1")
	o.off(o.other, o.vacation, "approved", "2026-07-08", "2026-07-08", "1") // Rosa doesn't see Jonas
	o.off(o.mei, o.sick, "approved", "2026-07-09", "2026-07-09", "1")
	equal(t, "Omar", others(o.rosa, waiting), `{"more":0,"names":["Omar Adler"]}`)
	equal(t, "Mei's own list", others(o.meiC, ownRequests(o.mei)), "null null")
	equal(t, "Rosa's view of it", others(o.rosa, ownRequests(o.mei)), "null null")

	// Two requests at once, each with its own.
	o.meiC.want(200, "PUT", statusPath(first), `{"status":"canceled"}`)
	o.ask("2026-07-06", "2026-07-06", "")
	o.ask("2026-07-08", "2026-07-08", "")
	equal(t, "two", others(o.rosa, waiting), `{"more":0,"names":[]} {"more":0,"names":["Omar Adler"]}`)

	for i := range 11 {
		id := o.hire(o.ada, fmt.Sprintf("Kai%02d", i), "Berg", `,"hireDate":"2020-01-01"`)
		o.ada.want(200, "POST", people+"/"+id+"/tables/jobInfo", `{"date":"2020-01-01","reportsTo":"`+o.boss+`"}`)
		o.off(id, o.vacation, "approved", "2026-07-08", "2026-07-08", "1")
	}
	var many struct {
		Names []string
		More  int
	}
	if err := json.Unmarshal([]byte(strings.SplitN(others(o.rosa, waiting), " ", 2)[1]), &many); err != nil || len(many.Names) != 10 || many.More != 2 || many.Names[0] != "Kai00 Berg" {
		t.Error(many, err)
	}
	// What the approver can't know isn't told as nobody.
	o.exec("UPDATE time_off_requests SET starts = '2027-06-21', ends = '2027-06-21' WHERE state = 'requested' AND starts = '2026-07-06'")
	o.exec("UPDATE time_off_request_days SET day = '2027-06-21' WHERE request_id = (SELECT id FROM time_off_requests WHERE starts = '2027-06-21')")
	equal(t, "too far ahead", strings.SplitN(others(o.rosa, waiting), " ", 2)[0], "null")
}

// A request can leave out a day in the middle. Calendar apps show only one of two events with
// the same UID.
func TestFeedOfRequestWithGap(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.ada.want(201, "PUT", askPath(o.mei), asked("approved", o.vacation, "2026-07-06", "2026-07-08", `,"dates":[{"ymd":"2026-07-06","amount":1},{"ymd":"2026-07-07","amount":0},{"ymd":"2026-07-08","amount":1}]`))
	uids := func() []string {
		t.Helper()
		_, _, text := o.read(subscribe(o.omarC, true, "en"))
		var all []string
		for line := range strings.SplitSeq(text, "\r\n") {
			if uid, ok := strings.CutPrefix(line, "UID:"); ok {
				all = append(all, uid)
			}
		}
		return all
	}
	all := uids()
	if len(all) != 2 || all[0] == all[1] {
		t.Error(all)
	}
	equal(t, "again", fmt.Sprint(uids()), fmt.Sprint(all))
}

func TestAwayBeforeTheFirstDay(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.off(o.mei, o.vacation, "approved", "2026-07-06", "2026-07-06", "1")
	id, zoe := o.member("Zoe", `"reportsTo":"`+o.boss+`"`)
	path := subscribe(zoe, true, "en")
	request := o.ask("2026-07-08", "2026-07-08", "")
	o.ada.want(204, "PUT", awayPath+"/settings", `{"everyone":true,"feeds":true}`)
	equal(t, "works here", absent(zoe, "month=2026-07"), "Mei 07-06..07-06")
	// Zoe stands in for Rosa before the first day, and may decide without seeing who is away.
	o.exec("UPDATE employees SET hire_date = '2026-06-16' WHERE id = $1::text::bigint", id)
	o.exec("INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1::text::bigint, $2::text::bigint, '2026-06-01', '2026-06-30')", o.boss, id)
	zoe.want(403, "GET", awayPath, "")
	zoe.want(403, "GET", whosOut, "")
	zoe.want(403, "GET", feedPath, "")
	zoe.want(403, "POST", feedPath, `{"team":true,"language":"en"}`)
	status, _, _ := o.read(path)
	equal(t, "feed", status, 404)
	waiting := zoe.want(200, "GET", "/api/serenehr/1/time-off/waiting", "")
	equal(t, "waiting", fmt.Sprint(waiting.at("requests", 0, "id"), waiting.at("requests", 0, "away")), fmt.Sprint(request, "<nil>"))
	o.exec("UPDATE employees SET hire_date = '2026-06-15' WHERE id = $1::text::bigint", id)
	equal(t, "first day", absent(zoe, "month=2026-07"), "Mei 07-06..07-06")
}

// A month long ago must not make the server work out all days since then for everyone. Not at
// the same time as other tests, because the memory is everyone's.
func TestAwayLongAgoTakesLittleMemory(t *testing.T) {
	o := newCrew(t)
	o.exec(`INSERT INTO employees (first_name, last_name, hire_date) SELECT 'Kai', n::text, '2020-01-01' FROM generate_series(1, 300) n`)
	o.exec(`INSERT INTO time_off_requests (employee_id, type_id, state, starts, ends) SELECT id, $1::text::bigint, 'approved', '2026-07-06', '2026-07-06' FROM employees WHERE first_name = 'Kai'`, o.vacation)
	o.exec(`INSERT INTO time_off_request_days SELECT id, starts, 1 FROM time_off_requests`)
	o.off(o.omar, o.vacation, "approved", "2015-07-06", "2015-07-06", "1")
	o.ada.want(204, "PUT", awayPath+"/settings", `{"everyone":true,"feeds":true}`)
	used := func(month, want string) {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := absent(o.omarC, "month="+month)
		runtime.ReadMemStats(&after)
		equal(t, month, got[:min(len(got), len(want))], want)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 20 {
			t.Errorf("%s took %d MB", month, mb)
		}
	}
	used("1900-01", "")
	used("2015-07", "Omar 07-06..07-06")
	used("2026-07", "Kai 07-06..07-06")
}
