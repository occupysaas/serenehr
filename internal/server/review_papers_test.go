package server

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
)

// paperPath is where somebody writes: a round's address, whom it is about, and what it is.
func paperPath(round, about, kind string) string {
	return myReviews + "/" + strings.TrimPrefix(round, roundsPath+"/") + "/" + about + "/" + kind
}

// saving is a save of a paper as it is now. more is further JSON with a comma in front.
func saving(c *client, paper, more string) string {
	c.site.t.Helper()
	return savingAs(c.want(200, "GET", paper, "").at("version"), more)
}

func savingAs(version any, more string) string {
	return fmt.Sprintf(`{"version":%v,"save":%q%s}`, version, rand.Text(), more)
}

// questionID is the id of a question in a form to write.
func questionID(c *client, paper string, n int) string {
	c.site.t.Helper()
	return c.want(200, "GET", paper, "").at("questions", n, "id").(string)
}

func answered(id, text string) string { return fmt.Sprintf(`{"question":%q,"text":%q}`, id, text) }
func rated(id, level string) string   { return fmt.Sprintf(`{"question":%q,"level":%s}`, id, level) }
func answers(all ...string) string    { return `,"answers":[` + strings.Join(all, ",") + `]` }

// written tells what is in a paper.
func written(c *client, paper string) string {
	c.site.t.Helper()
	got := c.want(200, "GET", paper, "")
	return fmt.Sprint(got.at("state"), " ", got.at("canWrite"), " ", asJSON(got.at("answers")), " ", got.at("rating"), " ", got.at("note"))
}

func TestReviewWrite(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	self, manager := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager")
	o.meiC.want(404, "GET", self, "")
	goes(o.ada, round, "start")
	equal(t, "nothing yet", written(o.meiC, self), "open true [] <nil> ")
	got := o.meiC.want(200, "GET", self, "")
	equal(t, "what it is", fmt.Sprint(got.at("round", "name"), got.at("kind"), got.at("about", "name"), got.at("due"), got.at("version"), got.at("otherFinal"), got.at("overall"), len(got.at("questions").([]any))),
		"WorkshopselfMei Tanaka2027-01-150 false false 2")
	first, second := questionID(o.meiC, self, 0), questionID(o.meiC, self, 1)
	empty := o.meiC.want(200, "PATCH", self, savingAs(0, answers(answered(first, " \n"))))
	equal(t, "an empty first save", fmt.Sprint(empty.at("version"), empty.at("state"), o.text("SELECT count(*)::text FROM review_papers")), "0open0")

	body := savingAs(0, answers(answered(first, "The depot. ")))
	equal(t, "the first word", asJSON(o.meiC.want(200, "PATCH", self, body).body), `{"state":"begun","version":1}`)
	equal(t, "the same save again", asJSON(o.meiC.want(200, "PATCH", self, body).body), `{"state":"begun","version":1}`)
	equal(t, "another from the same page", conflict(o.meiC, "PATCH", self, savingAs(0, answers(answered(first, "Other")))), "changed")
	body = savingAs(1, answers(answered(second, "More time")))
	equal(t, "a part", asJSON(o.meiC.want(200, "PATCH", self, body).body), `{"state":"begun","version":2}`)
	equal(t, "again", asJSON(o.meiC.want(200, "PATCH", self, body).body), `{"state":"begun","version":2}`)
	equal(t, "an old page", conflict(o.meiC, "PATCH", self, savingAs(1, answers(answered(first, "Other")))), "changed")
	equal(t, "both parts", written(o.meiC, self), `begun true [{"level":null,"question":"`+first+`","text":"The depot. "},{"level":null,"question":"`+second+`","text":"More time"}] <nil> `)
	o.meiC.want(200, "PATCH", self, saving(o.meiC, self, answers(answered(second, ""))))
	equal(t, "one taken away", strings.Contains(written(o.meiC, self), second), false)
	equal(t, "in the list", strings.Contains(mine(o.meiC), "self about Mei Tanaka by 2027-01-15 begun"), true)

	for _, letter := range []string{"x", "ש", "🙂"} {
		o.meiC.want(200, "PATCH", self, saving(o.meiC, self, answers(answered(first, strings.Repeat(letter, 10_000)))))
		o.meiC.want(400, "PATCH", self, saving(o.meiC, self, answers(answered(first, strings.Repeat(letter, 10_001)))))
	}

	team := questionID(o.rosa, manager, 1)
	equal(t, "the manager's questions", len(o.rosa.want(200, "GET", manager, "").at("questions").([]any)), 2)
	o.rosa.want(200, "PATCH", manager, saving(o.rosa, manager, answers(rated(team, "0"), answered(first, "A good year"))+`,"rating":2`))
	equal(t, "a level and a rating", written(o.rosa, manager), `begun true [{"level":null,"question":"`+first+`","text":"A good year"},{"level":0,"question":"`+team+`","text":""}] 2 `)
	o.rosa.want(200, "PATCH", manager, saving(o.rosa, manager, answers(rated(team, "null"))))
	equal(t, "the rating stays", o.rosa.want(200, "GET", manager, "").at("rating"), 2.0)
	o.rosa.want(200, "PATCH", manager, saving(o.rosa, manager, `,"rating":null`))
	equal(t, "without both", written(o.rosa, manager), `begun true [{"level":null,"question":"`+first+`","text":"A good year"}] <nil> `)
	for what, wrong := range map[string]string{
		"a question of the person": answers(answered(second, "x")), "no such question": answers(answered("999999", "x")), "not an id": answers(answered("x", "x")),
		"a level too many": answers(rated(team, "3")), "below the lowest": answers(rated(team, "-1")), "text for a level": answers(answered(team, "x")),
		"a level for text": answers(rated(first, "1")), "a note": `,"note":"x"`, "a rating too many": `,"rating":3`, "no rating": `,"rating":"good"`,
		"a letter that can't be kept": answers(`{"question":"` + first + `","text":"a\u0000b"}`),
	} {
		t.Run(what, func(t *testing.T) { o.rosa.want(400, "PATCH", manager, saving(o.rosa, manager, wrong)) })
	}
	o.meiC.want(400, "PATCH", self, saving(o.meiC, self, `,"rating":1`))
	o.meiC.want(400, "PATCH", self, `{"version":0}`)
	equal(t, "nothing of it is in the log", strings.Contains(o.text("SELECT coalesce(string_agg(log::text, ' '), '') FROM log"), "depot"), false)
	goes(o.ada, round, "end")
	equal(t, "after the end", conflict(o.meiC, "PATCH", self, saving(o.meiC, self, answers(answered(first, "x")))), "ended")
	equal(t, "one's own is still there", strings.HasPrefix(written(o.meiC, self), "begun false [{"), true)
}

func TestReviewWriteNotAllowed(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'lena@example.com'")
	o.role(o.ada, "Reviews", o.number(o.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	o.moves(o.noa, "2026-06-18", `"reportsTo":"`+o.ben+`"`)
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.noa+`","department":"Workshop"`)
	kinds := map[string]*client{"self": o.meiC, "manager": o.noaC, "note": o.rosa}
	everyone := map[string]*client{"the person": o.meiC, "the manager": o.noaC, "an earlier manager": o.rosa, "the next one up": o.benC, "a colleague": o.omarC,
		"who runs rounds": o.jonas, "HR": o.lena, "an administrator": o.ada}
	missing := asJSON(o.ada.want(404, "GET", paperPath(roundsPath+"/999999", o.mei, "self"), "").body)
	for kind, writer := range kinds {
		paper := paperPath(round, o.mei, kind)
		text := answers(answered(o.text("SELECT min(id)::text FROM review_questions"), "Secret"))
		if kind == "note" {
			text = `,"note":"Secret"`
		}
		for _, when := range []string{"before", "after"} {
			for who, c := range everyone {
				if c == writer {
					continue
				}
				equal(t, kind+", "+who+" reads "+when, asJSON(c.want(404, "GET", paper, "").body), missing)
				equal(t, kind+", "+who+" writes "+when, asJSON(c.want(404, "PATCH", paper, savingAs(0, text)).body), missing)
			}
			if when == "before" {
				writer.want(200, "PATCH", paper, saving(writer, paper, text))
			}
		}
	}
	for _, path := range []string{paperPath(round, o.mei, "peer"), paperPath(round, "x", "self"), paperPath(roundsPath+"/x", o.mei, "self"), paperPath(round, o.omar, "self")} {
		o.meiC.want(404, "GET", path, "")
	}
	// Somebody who left reads and writes nothing anymore, not even their own.
	o.exec("INSERT INTO status_rows (employee_id, starts, status_id) SELECT $1::text::bigint, '2026-06-19', id FROM list_options WHERE list = 'employmentHistoryStatus' AND ends LIMIT 1", o.boss)
	o.rosa.want(404, "GET", paperPath(round, o.mei, "note"), "")
	o.rosa.want(404, "PATCH", paperPath(round, o.mei, "note"), savingAs(1, `,"note":"x"`))
}

func TestReviewWriteManagerChanged(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	mei, ben := paperPath(round, o.mei, "manager"), paperPath(round, o.ben, "manager")
	id := questionID(o.rosa, mei, 0)
	first, begun := saving(o.rosa, mei, answers(answered(id, "Mine"))), saving(o.lena, ben, answers(answered(id, "Mine")))
	o.lena.want(200, "PATCH", ben, begun)
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	o.moves(o.ben, "2026-06-18", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	o.rosa.want(404, "PATCH", mei, first)
	equal(t, "no paper", o.text("SELECT count(*)::text FROM review_papers WHERE employee_id = $1::text::bigint", o.mei), "0")
	equal(t, "the new one has an empty page", written(o.lena, mei), "open true [] <nil> ")
	o.lena.want(200, "PATCH", ben, saving(o.lena, ben, answers(answered(id, "Still mine"))))
	o.rosa.want(404, "GET", ben, "")

	status, _ := o.whileWaiting(o.lena, "PATCH", ben, saving(o.lena, ben, answers(answered(id, "Too late"))), "SELECT FROM review_rounds FOR UPDATE",
		"UPDATE review_people SET chosen = true, writer_id = $1::text::bigint WHERE employee_id = $2::text::bigint", o.omar, o.ben)
	equal(t, "chosen at the same moment, what was begun stays", status, 200)
	status, _ = o.whileWaiting(o.lena, "PATCH", mei, savingAs(0, answers(answered(id, "Too late"))), "SELECT FROM review_rounds FOR UPDATE",
		"UPDATE review_people SET chosen = true, writer_id = $1::text::bigint WHERE employee_id = $2::text::bigint", o.omar, o.mei)
	equal(t, "chosen at the same moment, before the first word", status, 404)
}

func TestReviewWriteAside(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	paper, note := paperPath(round, o.mei, "manager"), paperPath(round, o.mei, "note")
	id := questionID(o.rosa, paper, 0)
	o.rosa.want(404, "GET", note, "")
	o.rosa.want(200, "PATCH", paper, saving(o.rosa, paper, answers(answered(id, "A good year"))+`,"rating":1`))
	o.decides(round, o.mei, "Mei", "choose", by(o.hr))
	equal(t, "what was written stays theirs", strings.HasPrefix(written(o.rosa, paper), "begun false [{"), true)
	o.rosa.want(404, "PATCH", paper, saving(o.rosa, paper, answers(answered(id, "More"))))
	o.lena.want(404, "GET", note, "")
	equal(t, "the new writer starts anew", written(o.lena, paper), "open true [] <nil> ")
	equal(t, "beside the note", asJSON(o.rosa.want(200, "GET", note, "").at("earlierText")), `{"answers":[{"level":null,"question":"`+id+`","text":"A good year"}],"levels":`+asJSON(o.lena.want(200, "GET", paper, "").at("levels"))+`,"questions":[`+
		strings.TrimSuffix(strings.TrimPrefix(asJSON(o.lena.want(200, "GET", paper, "").at("questions")), "["), "]")+`],"rating":1}`)
	o.rosa.want(200, "PATCH", note, saving(o.rosa, note, `,"note":"She led the move."`))
	equal(t, "a note", written(o.rosa, note), "begun true [] <nil> She led the move.")
	equal(t, "not for the writer before it is final", asJSON(o.lena.want(200, "GET", paper, "").at("notes")), "[]")
	o.exec("UPDATE review_papers SET done_at = now() WHERE kind = 'note'")
	equal(t, "then it is", asJSON(o.lena.want(200, "GET", paper, "").at("notes")), `[{"name":"Rosa Diaz","text":"She led the move."}]`)
	equal(t, "the person isn't told of notes", asJSON(o.meiC.want(200, "GET", paperPath(round, o.mei, "self"), "").at("notes")), "[]")
	o.exec("UPDATE review_papers SET done_at = NULL")
	o.exec("UPDATE review_people SET chosen = false, writer_id = NULL")
	o.rosa.want(200, "PATCH", paper, saving(o.rosa, paper, answers(answered(id, "A very good year"))))
	equal(t, "back through the history", o.text("SELECT count(*)::text FROM review_papers WHERE kind = 'manager' AND set_aside_at IS NULL"), "1")
	equal(t, "and only once", o.text("SELECT count(*)::text FROM review_papers WHERE kind = 'manager'"), "1")
}

func TestReviewWriteGoals(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	goal := func(title, due, more string) {
		o.exec("INSERT INTO goals (employee_id, title, due, percent, completed_on, closed_at) SELECT $1::text::bigint, $2, $3::text::date, p, c::date, x::timestamptz FROM (VALUES ("+more+")) v(p, c, x)", o.mei, title, due)
	}
	goal("Open from before", "2025-06-01", "10, NULL, NULL")
	goal("Open for later", "2027-06-01", "10, NULL, NULL")
	goal("Done in the period", "2025-12-01", "100, '2026-02-01', NULL")
	goal("Done before", "2025-12-01", "100, '2025-12-31', NULL")
	goal("Closed in the period", "2026-12-31", "20, NULL, '2026-05-01'")
	goal("Closed long ago", "2025-03-01", "20, NULL, '2025-03-01'")
	titles := func(c *client, kind string) string {
		t.Helper()
		all := []string{}
		for _, g := range c.want(200, "GET", paperPath(round, o.mei, kind), "").at("goals").([]any) {
			all = append(all, g.(map[string]any)["title"].(string))
		}
		return strings.Join(all, ", ")
	}
	const of2026 = "Open from before, Done in the period, Closed in the period, Open for later"
	equal(t, "for the person", titles(o.meiC, "self"), of2026)
	equal(t, "for the manager", titles(o.rosa, "manager"), of2026)
	o.decides(round, o.mei, "Mei", "choose", by(o.omar))
	equal(t, "for somebody who can't see them", titles(o.omarC, "manager"), "")
}
