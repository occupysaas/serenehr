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
	o.ada.want(204, "DELETE", next, "")
	o.ada.want(404, "GET", next, "")
	o.ada.want(404, "DELETE", next, "")
	o.ada.want(404, "GET", roundsPath+"/x", "")
	o.exec("UPDATE review_rounds SET started_at = now()")
	equal(t, "questions after the start", conflict(o.ada, "PATCH", round, changing(o.ada, round, `,"questions":[]`)), "started")
	equal(t, "period after the start", conflict(o.ada, "PATCH", round, changing(o.ada, round, `,"ends":"2026-12-30"`)), "started")
	equal(t, "deleted after the start", conflict(o.ada, "DELETE", round, ""), "started")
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
	o.lena.want(204, "DELETE", addRound(o.lena, "Hers", ""), "")
	got := o.omarC.want(200, "GET", roundsPath, "")
	equal(t, "what is missing", asJSON(got.body), `{"hasMore":false,"manage":false,"missing":["supervisor"],"rounds":[]}`)
	o.rosa.want(403, "GET", roundsPath, "")
	for who, c := range map[string]*client{"without the manager field": o.omarC, "a manager": o.rosa, "a person": o.meiC, "who sees all jobs": o.jonas} {
		for _, call := range [][3]string{{"POST", roundsPath, roundBody("X", form)}, {"GET", round, ""}, {"PATCH", round, `{"version":1,"name":"X"}`}, {"DELETE", round, ""}} {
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
	o.ada.want(204, "DELETE", round, "")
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
