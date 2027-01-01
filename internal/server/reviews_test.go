package server

import (
	"fmt"
	"strings"
	"testing"
)

const roundsPath = "/api/serenehr/1/review-rounds"

const threeLevels = `[{"name":"Below"},{"name":"Meets","explanation":"As agreed"},{"name":"Above"}]`

// question is one for a form.
func question(text, asks, kind string) string {
	return fmt.Sprintf(`{"text":%q,"asks":%q,"kind":%q,"required":true}`, text, asks, kind)
}

// roundBody is a round of 2026. more is further JSON with a comma in front.
func roundBody(name, more string) string {
	return fmt.Sprintf(`{"name":%q,"starts":"2026-01-01","ends":"2026-12-31","selfDue":"2027-01-15","managerDue":"2027-01-29"%s}`, name, more)
}

// form is one with a question for both, for the person and for the manager.
var form = `,"levels":` + threeLevels + `,"questions":[` + question("What went well?", "both", "text") + `,` + question("How can we help?", "self", "text") + `,` + question("Team work", "manager", "scale") + `]`

// addRound makes a draft and returns its address.
func addRound(c *client, name, more string) string {
	c.site.t.Helper()
	return roundsPath + "/" + c.want(201, "POST", roundsPath, roundBody(name, more)).at("id").(string)
}

// conflict says why something wasn't done.
func conflict(c *client, method, path, body string) string {
	c.site.t.Helper()
	return fmt.Sprint(c.want(409, method, path, body).at("error", "fields", "reason"))
}

// changing adds the round's version to a body.
func changing(c *client, round, fields string) string {
	c.site.t.Helper()
	return fmt.Sprintf(`{"version":%v%s}`, c.want(200, "GET", round, "").at("version"), fields)
}

// asSeen is the address for deleting a round as it is now.
func asSeen(c *client, round string) string {
	c.site.t.Helper()
	return fmt.Sprintf("%s?version=%v", round, c.want(200, "GET", round, "").at("version"))
}

func TestReviewRoundDraft(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.ada.want(400, "POST", roundsPath, roundBody("No levels", ""))
	round := addRound(o.ada, "  2026 year-end ", form)
	got := o.ada.want(200, "GET", round, "")
	for name, want := range map[string]any{"name": "2026 year-end", "state": "draft", "starts": "2026-01-01", "ends": "2026-12-31", "selfDue": "2027-01-15", "managerDue": "2027-01-29", "overall": true, "hiredBy": nil} {
		equal(t, name, got.at(name), want)
	}
	equal(t, "questions", asJSON(got.at("questions")), `[{"asks":"both","explanation":"","kind":"text","required":true,"text":"What went well?"},{"asks":"self","explanation":"","kind":"text","required":true,"text":"How can we help?"},{"asks":"manager","explanation":"","kind":"scale","required":true,"text":"Team work"}]`)
	equal(t, "levels", asJSON(got.at("levels")), `[{"explanation":"","name":"Below"},{"explanation":"As agreed","name":"Meets"},{"explanation":"","name":"Above"}]`)
	equal(t, "places", asJSON(got.at("places")), `{"departments":[],"divisions":[],"locations":[]}`)

	workshop := o.optionID("department", "Workshop")
	old := changing(o.ada, round, `,"name":"Late"`)
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"name":"Year-end","overall":false,"hiredBy":"2026-10-01","places":{"departments":["`+workshop+`"],"divisions":[],"locations":[]},"questions":[`+question("Just one", "self", "scale")+`]`))
	got = o.ada.want(200, "GET", round, "")
	equal(t, "changed", fmt.Sprint(got.at("name"), got.at("overall"), got.at("hiredBy"), len(got.at("questions").([]any)), asJSON(got.at("places", "departments")), got.at("selfDue")), `Year-endfalse2026-10-011["`+workshop+`"]2027-01-15`)
	equal(t, "an old version", conflict(o.ada, "PATCH", round, old), "changed")
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"hiredBy":""`))

	next := addRound(o.ada, "Mid-year", `,"levels":[],"questions":[]`)
	got = o.ada.want(200, "GET", next, "")
	equal(t, "copied", fmt.Sprint(got.at("questions", 0, "text"), len(got.at("levels").([]any)), got.at("overall"), asJSON(got.at("places", "departments"))), "Just one3 false[]")
	rounds := o.ada.want(200, "GET", roundsPath, "")
	equal(t, "newest first", fmt.Sprint(rounds.at("rounds", 0, "name"), " ", rounds.at("rounds", 1, "name"), " ", rounds.at("manage"), " ", rounds.at("hasMore"), asJSON(rounds.at("missing"))), "Mid-year Year-end true false[]")

	many := func(n int) string {
		return strings.TrimSuffix(strings.Repeat(question("Q", "both", "text")+",", n), ",")
	}
	levels := func(n int) string {
		return `,"levels":[` + strings.TrimSuffix(strings.Repeat(`{"name":"L"},`, n), ",") + `]`
	}
	for what, more := range map[string]string{
		"30 questions": `,"questions":[` + many(30) + `]`, "no question yet": `,"questions":[]`, "5 levels": levels(5), "3 levels": levels(3),
		"long name": `,"name":"` + strings.Repeat("é", 200) + `"`, "long question": `,"questions":[` + question(strings.Repeat("é", 1000), "self", "text") + `]`,
		"same due day": `,"managerDue":"2027-01-15"`, "one day": `,"starts":"2026-12-31"`,
	} {
		if status := o.ada.status("PATCH", next, changing(o.ada, next, more)); status != 204 {
			t.Errorf("%s: %d", what, status)
		}
	}
	for what, more := range map[string]string{
		"31 questions": `,"questions":[` + many(31) + `]`, "6 levels": levels(6), "2 levels": levels(2), "level without name": `,"levels":[{"name":"A"},{"name":" "},{"name":"C"}]`,
		"long name": `,"name":"` + strings.Repeat("é", 201) + `"`, "no name": `,"name":" "`, "long question": `,"questions":[` + question(strings.Repeat("é", 1001), "self", "text") + `]`,
		"blank question": `,"questions":[` + question(" ", "self", "text") + `]`, "for nobody": `,"questions":[` + question("Q", "team", "text") + `]`, "other kind": `,"questions":[` + question("Q", "self", "file") + `]`,
		"due before": `,"managerDue":"2027-01-14"`, "ends before": `,"starts":"2027-01-01"`, "no day": `,"selfDue":"2026-02-30"`, "hired on no day": `,"hiredBy":"soon"`,
		"unknown place": `,"places":{"departments":["999999"]}`, "place of another list": `,"places":{"locations":["` + workshop + `"]}`,
	} {
		if status := o.ada.status("PATCH", next, changing(o.ada, next, more)); status != 400 {
			t.Errorf("%s: %d, want 400", what, status)
		}
	}
	o.ada.want(400, "PATCH", next, `{"name":"Without a version"}`)
	o.ada.want(400, "DELETE", next, "")
	stale := asSeen(o.ada, next)
	o.ada.want(204, "PATCH", next, changing(o.ada, next, `,"name":"Changed"`))
	equal(t, "deleted after a change", conflict(o.ada, "DELETE", stale, ""), "changed")
	o.ada.want(204, "DELETE", asSeen(o.ada, next), "")
	o.ada.want(404, "GET", next, "")
	o.ada.want(404, "DELETE", next+"?version=1", "")
	o.ada.want(404, "GET", roundsPath+"/x", "")
	o.exec("UPDATE review_rounds SET started_at = now()")
	equal(t, "questions after the start", conflict(o.ada, "PATCH", round, changing(o.ada, round, `,"questions":[]`)), "started")
	equal(t, "period after the start", conflict(o.ada, "PATCH", round, changing(o.ada, round, `,"ends":"2026-12-30"`)), "started")
	equal(t, "deleted after the start", conflict(o.ada, "DELETE", asSeen(o.ada, round), ""), "started")
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"name":"Renamed","selfDue":"2027-01-20"`))
	o.exec("UPDATE review_rounds SET ended_at = now()")
	equal(t, "name after the end", conflict(o.ada, "PATCH", round, changing(o.ada, round, `,"name":"X"`)), "ended")
	equal(t, "state", o.ada.want(200, "GET", round, "").at("state"), "ended")
}

const everyonesJob = `{"scope":"everyone","field":"jobTitle","level":"view"},{"scope":"everyone","field":"department","level":"view"},{"scope":"everyone","field":"division","level":"view"},{"scope":"everyone","field":"location","level":"view"},{"scope":"everyone","field":"hireDate","level":"view"},{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}`

const everyonesManager = `,{"scope":"everyone","field":"supervisor","level":"view"}`

func TestReviewRoundsManagedBy(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	for _, one := range o.ada.want(200, "GET", "/api/serenehr/1/roles", "").at("roles").([]any) {
		one := one.(map[string]any)
		equal(t, one["name"].(string)+" after the upgrade", strings.Contains(asJSON(one["permissions"]), "reviews.manage"), one["name"] == "HR")
	}
	round := addRound(o.ada, "2026", form)
	o.role(o.ada, "Reviews", o.number(o.ada, "lena@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	o.role(o.ada, "Nearly", o.number(o.ada, "omar@example.com"), `"reviews.manage"`, everyonesJob)
	o.role(o.ada, "Only the job", o.number(o.ada, "jonas@example.com"), "", everyonesJob+everyonesManager)
	o.lena.want(200, "GET", roundsPath, "")
	o.lena.want(204, "PATCH", round, changing(o.lena, round, `,"name":"By Lena"`))
	o.lena.want(204, "DELETE", asSeen(o.lena, addRound(o.lena, "Hers", "")), "")
	got := o.omarC.want(200, "GET", roundsPath, "")
	equal(t, "what is missing", asJSON(got.body), `{"hasMore":false,"manage":false,"missing":["supervisor"],"rounds":[]}`)
	o.rosa.want(403, "GET", roundsPath, "")
	for who, c := range map[string]*client{"without the manager field": o.omarC, "a manager": o.rosa, "a person": o.meiC, "who sees all jobs": o.jonas} {
		for _, call := range [][3]string{{"POST", roundsPath, roundBody("X", form)}, {"GET", round, ""}, {"PATCH", round, `{"version":1,"name":"X"}`}, {"DELETE", round + "?version=1", ""}} {
			if status := c.status(call[0], call[1], call[2]); status != 403 {
				t.Errorf("%s: %s %s = %d", who, call[0], call[1], status)
			}
		}
	}
	o.ends(o.hr, "2026-06-01", "")
	o.lena.want(403, "GET", roundsPath, "")
	o.lena.want(403, "GET", round, "")
}

func TestReviewRoundLog(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	secret := `,"levels":[{"name":"Hush one"},{"name":"B"},{"name":"C","explanation":"Hush"}],"questions":[` + question("Hush question", "both", "text") + `]`
	round := addRound(o.ada, "Year-end", secret)
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"selfDue":"2027-01-10"`))
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"questions":[`+question("Hush again", "self", "text")+`]`))
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"name":"Year-end"`))
	o.ada.want(204, "DELETE", asSeen(o.ada, round), "")
	all := []string{}
	for _, one := range o.ada.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
		one := one.(map[string]any)
		if one["subject"] == "reviewRound" {
			all = append(all, fmt.Sprint(one["by"], " ", one["action"], " ", one["label"], " ", asJSON(one["fields"])))
		}
	}
	equal(t, "entries", strings.Join(all, "\n"), `Ada Bello remove Year-end []
Ada Bello change Year-end ["questions"]
Ada Bello change Year-end ["selfReviewsDue"]
Ada Bello add Year-end []`)
	var told int
	if err := o.db.QueryRow(t.Context(), "SELECT count(*) FROM log l WHERE l::text ILIKE '%hush%'").Scan(&told); err != nil {
		t.Fatal(err)
	}
	equal(t, "texts in the log", told, 0)
}

// roundPeople tells each person of a round: "Mei: self Mei, manager Rosa begun | newManager".
func roundPeople(c *client, round, query string) string {
	c.site.t.Helper()
	first := func(v any) string { return strings.Fields(v.(map[string]any)["name"].(string))[0] }
	lines := []string{}
	for _, one := range c.want(200, "GET", round+"/people"+query, "").at("people").([]any) {
		one := one.(map[string]any)
		parts := []string{}
		for _, d := range one["duties"].([]any) {
			d := d.(map[string]any)
			who := "-"
			if d["writer"] != nil {
				who = first(d["writer"])
			}
			parts = append(parts, strings.TrimSuffix(fmt.Sprint(d["kind"], " ", who, " ", d["state"]), " open"))
		}
		if one["stopped"] == true {
			parts = append(parts, "stopped")
		}
		if one["in"] == false {
			parts = append(parts, "out")
		}
		line := first(one) + ": " + strings.Join(parts, ", ")
		for _, a := range one["asks"].([]any) {
			line += " | " + a.(string)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// workshop is a draft for Mei and Ben, who both have a manager.
func (o *crew) workshop(name string) string {
	o.t.Helper()
	return addRound(o.ada, name, form+`,"places":{"departments":["`+o.optionID("department", "Workshop")+`"]}`)
}

// goes starts, withdraws, ends or opens a round.
func goes(c *client, round, what string) {
	c.site.t.Helper()
	c.want(204, "POST", round+"/"+what, changing(c, round, ""))
}

// began writes down that somebody began, as R3 will.
func (o *crew) began(round, about, kind, writer, state string) {
	o.t.Helper()
	o.exec(`INSERT INTO review_papers (round_id, employee_id, kind, writer_id, done_at) VALUES ($1::text::bigint, $2::text::bigint, $3, $4::text::bigint, CASE WHEN $5 = 'done' THEN now() END)`,
		strings.TrimPrefix(round, roundsPath+"/"), about, kind, writer, state)
}

func (o *crew) moves(id, day, more string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id+"/tables/jobInfo", `{"date":"`+day+`",`+more+`}`)
}

func TestReviewPeople(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.addUser("zoe@example.com", "Zoe", false)
	zoe := o.hire(o.ada, "Zoe", "Zander", `,"hireDate":"2026-06-16"`)
	o.link(o.ada, zoe, "zoe@example.com")
	department := func(name string) string { return `"` + o.optionID("department", name) + `"` }
	round := addRound(o.ada, "All", form)
	set := func(more string) {
		t.Helper()
		o.ada.want(204, "PATCH", round, changing(o.ada, round, more))
	}
	equal(t, "everyone, those to decide first", roundPeople(o.ada, round, ""), `Jonas: self Jonas | noWriter
Lena: self Lena | noWriter
Rosa: self Rosa | noWriter
Ben: self Ben, manager Lena
Mei: self Mei, manager Rosa
Noa: self Noa, manager Mei
Omar: self Omar, manager Rosa`)
	got := o.ada.want(200, "GET", round+"/people", "")
	equal(t, "counts", fmt.Sprint(got.at("count"), got.at("decisions"), got.at("hasMore")), "7 3 false")
	equal(t, "a person", asJSON(got.at("people", 4)), `{"asks":[],"awayUntil":{"manager":null,"self":null},"chosen":false,"duties":[{"kind":"self","state":"open","writer":{"id":"`+o.mei+`","name":"Mei Tanaka"}},{"kind":"manager","state":"open","writer":{"id":"`+o.boss+`","name":"Rosa Diaz"}}],"gone":null,"goneBegun":false,"id":"`+o.mei+`","in":true,"jobTitle":"","late":[],"manager":{"id":"`+o.boss+`","name":"Rosa Diaz"},"managerCanWrite":true,"managerDue":"2027-01-29","managerReview":true,"name":"Mei Tanaka","omitted":[],"opened":false,"otherRounds":[],"seen":"`+got.at("people", 4, "seen").(string)+`","selfDue":"2027-01-15","selfReview":true,"stopped":false,"unfinished":[]}`)
	equal(t, "a manager who can't write", fmt.Sprint(got.at("people", 0, "managerCanWrite")), "false")
	equal(t, "only decisions", strings.Count(roundPeople(o.ada, round, "?show=decisions"), "\n"), 2)
	equal(t, "search", roundPeople(o.ada, round, "?search=ADLER&show=all"), "Ben: self Ben, manager Lena\nNoa: self Noa, manager Mei\nOmar: self Omar, manager Rosa")
	o.ada.want(400, "GET", round+"/people?show=x", "")
	o.now.set(t, "2026-06-16T12:00:00Z")
	equal(t, "hired today", roundPeople(o.ada, round, "?search=zoe"), "Zoe: self Zoe | noWriter")
	set(`,"hiredBy":"2026-06-15"`)
	equal(t, "hired after the day", roundPeople(o.ada, round, "?search=zoe"), "")

	o.moves(o.omar, "2026-06-01", `"reportsTo":"`+o.boss+`","department":"Shop","location":"Porto"`)
	set(`,"places":{"departments":[` + department("Workshop") + `,` + department("Shop") + `]}`)
	equal(t, "either department", roundPeople(o.ada, round, ""), "Ben: self Ben, manager Lena\nMei: self Mei, manager Rosa\nOmar: self Omar, manager Rosa")
	set(`,"places":{"departments":[` + department("Workshop") + `,` + department("Shop") + `],"locations":["` + o.optionID("location", "Porto") + `"]}`)
	equal(t, "and a location", roundPeople(o.ada, round, ""), "Omar: self Omar, manager Rosa")
	o.exec("INSERT INTO review_people (round_id, employee_id, single) SELECT max(id), $1::text::bigint, true FROM review_rounds", o.noa)
	o.exec("INSERT INTO review_people (round_id, employee_id, single) SELECT max(id), $1::text::bigint, false FROM review_rounds", o.omar)
	equal(t, "one added, one taken out", roundPeople(o.ada, round, ""), "Noa: self Noa, manager Mei\nOmar: out")
	equal(t, "count", o.ada.want(200, "GET", round+"/people", "").at("count"), 1.0)

	other := o.workshop("Other")
	goes(o.ada, other, "start")
	set(`,"places":{"departments":[` + department("Workshop") + `]}`)
	equal(t, "in another round", asJSON(o.ada.want(200, "GET", round+"/people?search=mei", "").at("people", 0, "otherRounds")), `["Other"]`)
	equal(t, "not in this one", asJSON(o.ada.want(200, "GET", other+"/people?search=mei", "").at("people", 0, "otherRounds")), `[]`)

	options := o.ada.want(200, "GET", roundsPath+"/options", "")
	equal(t, "options", asJSON(options.at("departments", 0)), `{"archived":false,"id":`+department("Shop")+`,"name":"Shop"}`)
	found := o.ada.want(200, "GET", roundsPath+"/people?search=tanaka", "")
	equal(t, "found", asJSON(found.body), `{"more":false,"people":[{"account":true,"id":"`+o.mei+`","name":"Mei Tanaka"}]}`)
	for _, path := range []string{round + "/people", roundsPath + "/options", roundsPath + "/people"} {
		o.rosa.want(403, "GET", path, "")
	}
	o.exec("WITH made AS (INSERT INTO employees (first_name, last_name, user_id) SELECT 'Many', n::text, NULL FROM generate_series(1, 130) n RETURNING id) INSERT INTO review_people (round_id, employee_id, single) SELECT (SELECT max(id) - 1 FROM review_rounds), id, true FROM made")
	equal(t, "a page", len(o.ada.want(200, "GET", round+"/people", "").at("people").([]any)), 100)
	got = o.ada.want(200, "GET", round+"/people?page=2", "")
	equal(t, "the rest", fmt.Sprint(len(got.at("people").([]any)), got.at("hasMore"), got.at("count")), "34 false 133")
}

func TestReviewStart(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	all := addRound(o.ada, "All", form)
	refusal := o.ada.want(409, "POST", all+"/start", changing(o.ada, all, ""))
	equal(t, "decisions", asJSON(refusal.at("error", "fields")), `{"count":"3","reason":"decisions"}`)
	round := o.workshop("Workshop")
	equal(t, "old version", conflict(o.ada, "POST", round+"/start", `{"version":0}`), "changed")
	o.ada.want(400, "POST", round+"/start", `{}`)
	for what, more := range map[string]string{"no question": `,"questions":[]`, "nobody hired": `,"hiredBy":"2001-01-01"`} {
		o.ada.want(204, "PATCH", round, changing(o.ada, round, more))
		equal(t, what, conflict(o.ada, "POST", round+"/start", changing(o.ada, round, "")), map[string]string{"no question": "form", "nobody hired": "empty"}[what])
		o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"hiredBy":"","questions":[`+question("Q", "both", "text")+`]`))
	}
	o.rosa.want(403, "POST", round+"/start", `{"version":1}`)

	// Omar was hired later than the round wants, and is in the department.
	o.exec("UPDATE employees SET hire_date = '2026-03-01' WHERE id = $1::text::bigint", o.omar)
	o.moves(o.omar, "2026-03-01", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"hiredBy":"2026-01-31"`))
	goes(o.ada, round, "start")
	const both = "Ben: self Ben, manager Lena\nMei: self Mei, manager Rosa"
	equal(t, "started", roundPeople(o.ada, round, ""), both)
	equal(t, "state", o.ada.want(200, "GET", round, "").at("state"), "running")
	equal(t, "again", conflict(o.ada, "POST", round+"/start", changing(o.ada, round, "")), "started")
	for _, one := range o.ada.want(200, "GET", roundsPath, "").at("rounds").([]any) {
		one := one.(map[string]any)
		equal(t, one["name"].(string), fmt.Sprint(one["people"], one["duties"], one["done"], one["decisions"]), map[string]string{"All": "7 11 0 3", "Workshop": "2 4 0 0"}[one["name"].(string)])
	}
	o.now.set(t, "2026-06-20T12:00:00Z")
	o.moves(o.omar, "2026-06-16", `"reportsTo":"`+o.boss+`","department":"Shop"`)
	o.moves(o.omar, "2026-06-18", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	o.moves(o.noa, "2026-06-19", `"reportsTo":"`+o.mei+`","department":"Workshop"`)
	o.moves(o.ben, "2026-06-19", `"reportsTo":"`+o.boss+`","department":"Shop"`)
	o.ends(o.mei, "2026-06-20", "")
	equal(t, "after changes", roundPeople(o.ada, round, ""), "Noa: out | joined\nOmar: out | joined\nBen: self Ben, manager Rosa, note Lena\nMei: stopped")

	many := addRound(o.ada, "Many", "")
	o.exec("UPDATE review_rounds SET places = (SELECT places FROM review_rounds WHERE name = 'Workshop') WHERE name = 'Many'")
	o.exec("WITH made AS (INSERT INTO employees (first_name, last_name, user_id) SELECT 'Many', n::text, NULL FROM generate_series(1, 2001) n RETURNING id) INSERT INTO review_people (round_id, employee_id, single) SELECT (SELECT max(id) FROM review_rounds), id, true FROM made")
	equal(t, "too many", conflict(o.ada, "POST", many+"/start", changing(o.ada, many, "")), "tooMany")
}

func TestReviewStartTwice(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	body := changing(o.ada, round, "")
	const lock = "SELECT FROM review_rounds FOR UPDATE"
	status, text := o.whileWaiting(o.ada, "POST", round+"/start", body, lock, "UPDATE review_rounds SET started_at = now(), version = version + 1")
	equal(t, "the second start", fmt.Sprint(status, strings.Contains(text, `"changed"`)), "409 true")
	o.exec("UPDATE review_rounds SET started_at = NULL")
	status, text = o.whileWaiting(o.ada, "PATCH", round, changing(o.ada, round, `,"questions":[]`), lock, "UPDATE review_rounds SET started_at = now(), version = version + 1")
	equal(t, "questions against a start", fmt.Sprint(status, strings.Contains(text, `"changed"`)), "409 true")
	equal(t, "questions", len(o.ada.want(200, "GET", round, "").at("questions").([]any)), 3)
	statuses := make(chan int, 2)
	o.exec("UPDATE review_rounds SET started_at = NULL")
	body = changing(o.ada, round, "")
	for range 2 {
		go func() { statuses <- o.ada.status("POST", round+"/start", body) }()
	}
	equal(t, "both at once", (<-statuses)+(<-statuses), 204+409)
}

func TestReviewWithdrawEndOpen(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	for _, what := range []string{"withdraw", "end", "open"} {
		equal(t, what+" a draft", conflict(o.ada, "POST", round+"/"+what, changing(o.ada, round, "")), "draft")
		o.rosa.want(403, "POST", round+"/"+what, `{"version":1}`)
	}
	goes(o.ada, round, "start")
	equal(t, "open a running one", conflict(o.ada, "POST", round+"/open", changing(o.ada, round, "")), "started")
	o.exec("UPDATE review_people SET chosen = true, writer_id = $1::text::bigint WHERE employee_id = $2::text::bigint", o.other, o.ben)
	goes(o.ada, round, "withdraw")
	equal(t, "a draft again", roundPeople(o.ada, round, ""), "Ben: self Ben, manager Jonas, note Lena\nMei: self Mei, manager Rosa")
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"places":{"locations":["`+o.optionID("location", "Bergen")+`"]}`))
	equal(t, "the rule counts again", roundPeople(o.ada, round, ""), "Mei: self Mei, manager Rosa")
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"places":{"departments":["`+o.optionID("department", "Workshop")+`"]}`))
	goes(o.ada, round, "start")
	o.began(round, o.mei, "manager", o.boss, "begun")
	equal(t, "after someone began", conflict(o.ada, "POST", round+"/withdraw", changing(o.ada, round, "")), "begun")

	o.now.set(t, "2026-06-20T12:00:00Z")
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	o.ends(o.other, "2026-06-19", "")
	o.ends(o.ben, "2026-06-19", "")
	before := roundPeople(o.ada, round, "")
	equal(t, "before the end", before, "Ben: stopped\nMei: self Mei, manager Rosa begun")
	goes(o.ada, round, "end")
	equal(t, "ended", roundPeople(o.ada, round, ""), before)
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	equal(t, "nothing moves", roundPeople(o.ada, round, ""), before)
	for _, what := range []string{"withdraw", "end", "start"} {
		equal(t, what+" an ended one", conflict(o.ada, "POST", round+"/"+what, changing(o.ada, round, "")), "ended")
	}
	goes(o.ada, round, "open")
	equal(t, "open again", roundPeople(o.ada, round, ""), "Mei: self Mei, manager Rosa begun, note Lena | newManager\nBen: stopped")
	o.exec("UPDATE review_papers SET set_aside_at = now()")
	equal(t, "after one was set aside", conflict(o.ada, "POST", round+"/withdraw", changing(o.ada, round, "")), "begun")
	o.exec("DELETE FROM review_papers")
	o.exec("DELETE FROM job_rows WHERE employee_id = $1::text::bigint", o.mei)
	goes(o.ada, round, "end")
	equal(t, "ended without a writer", roundPeople(o.ada, round, ""), "Ben: stopped\nMei: self Mei")
}
