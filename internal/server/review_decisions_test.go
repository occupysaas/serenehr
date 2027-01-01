package server

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// seenNow is what the page sends back about somebody, found by their last name or id.
func seenNow(c *client, round, name string) string {
	c.site.t.Helper()
	return c.want(200, "GET", round+"/people?search="+url.QueryEscape(name), "").at("people", 0, "seen").(string)
}

// decides does something about one person as somebody who just read the page.
func (o *crew) decides(round, id, name, do, more string) {
	o.t.Helper()
	seen := ""
	if listed := o.ada.want(200, "GET", round+"/people?search="+url.QueryEscape(name), "").at("people").([]any); len(listed) > 0 {
		seen = listed[0].(map[string]any)["seen"].(string)
	}
	o.ada.want(200, "POST", round+"/people/"+id, fmt.Sprintf(`{"do":%q,"seen":%q%s}`, do, seen, more))
}

// about tells where one person stands.
func about(c *client, round, name string) string {
	c.site.t.Helper()
	return strings.ReplaceAll(roundPeople(c, round, "?search="+url.QueryEscape(name)), name+": ", "")
}

// runningRound has Mei and Ben, and Rosa began about Mei.
func (o *crew) runningRound() string {
	o.t.Helper()
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.began(round, o.mei, "manager", o.boss, "begun")
	o.now.set(o.t, "2026-06-20T12:00:00Z")
	return round
}

func by(id string) string { return `,"writer":"` + id + `"` }

func TestReviewDecisions(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	all := addRound(o.ada, "All", form)
	o.decides(all, o.boss, "Rosa", "choose", by(o.hr))
	equal(t, "a writer for who has no manager", about(o.ada, all, "Rosa"), "self Rosa, manager Lena")
	o.decides(all, o.boss, "Rosa", "follow", "")
	equal(t, "no manager again", about(o.ada, all, "Rosa"), "self Rosa | noWriter")
	o.decides(all, o.boss, "Rosa", "selfOnly", "")
	equal(t, "only a self-review", about(o.ada, all, "Rosa"), "self Rosa")
	o.decides(all, o.boss, "Rosa", "both", "")
	equal(t, "both", about(o.ada, all, "Rosa"), "self Rosa | noWriter")
	o.decides(all, o.boss, "Rosa", "takeOut", "")
	equal(t, "taken out", about(o.ada, all, "Rosa"), "out")
	o.decides(all, o.boss, "Rosa", "add", "")
	equal(t, "added again", about(o.ada, all, "Rosa"), "self Rosa | noWriter")
	o.exec("UPDATE employees SET user_id = NULL WHERE id = $1::text::bigint", o.ben)
	equal(t, "no account", about(o.ada, all, "Ben"), "manager Lena | noAccount")
	o.decides(all, o.ben, "Ben", "managerOnly", "")
	equal(t, "only the manager", about(o.ada, all, "Ben"), "manager Lena")
	o.decides(all, o.ben, "Ben", "both", "")
	o.ada.want(400, "POST", all+"/people/"+o.ben, `{"do":"goOn","seen":"`+seenNow(o.ada, all, "Ben")+`"}`)
	o.ada.want(400, "POST", all+"/people/"+o.ben, `{"do":"fly","seen":"`+seenNow(o.ada, all, "Ben")+`"}`)
	o.ada.want(404, "POST", all+"/people/999999", `{"do":"add","seen":"x"}`)
	for what, writer := range map[string]string{"themself": o.ben, "nobody": "999999", "not an id": "x"} {
		if status := o.ada.status("POST", all+"/people/"+o.ben, `{"do":"choose","seen":"`+seenNow(o.ada, all, "Ben")+`","writer":"`+writer+`"}`); status != 400 {
			t.Errorf("%s writes: %d", what, status)
		}
	}
	o.exec("UPDATE employees SET user_id = NULL WHERE id = $1::text::bigint", o.noa)
	o.ada.want(400, "POST", all+"/people/"+o.mei, `{"do":"choose","seen":"`+seenNow(o.ada, all, "Mei")+`","writer":"`+o.noa+`"}`)
	o.ada.want(204, "DELETE", asSeen(o.ada, all), "")
	o.link(o.ada, o.ben, "ben@example.com")

	round := o.runningRound()
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	equal(t, "a new manager", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Jonas | newManager")
	o.decides(round, o.mei, "Mei", "keep", "")
	equal(t, "kept", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Jonas")
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	equal(t, "a third manager", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Lena | newManager")
	o.decides(round, o.mei, "Mei", "give", "")
	equal(t, "given", about(o.ada, round, "Mei"), "self Mei, manager Lena, note Rosa")
	o.decides(round, o.mei, "Mei", "choose", by(o.omar))
	equal(t, "somebody else", about(o.ada, round, "Mei"), "self Mei, manager Omar, note Rosa, note Lena")
	o.ends(o.omar, "2026-06-20", "")
	equal(t, "the chosen one left", about(o.ada, round, "Mei"), "self Mei, note Rosa, note Lena | writerGone")
	equal(t, "who", o.ada.want(200, "GET", round+"/people?search=mei", "").at("people", 0, "gone", "name"), "Omar Adler")
	o.decides(round, o.mei, "Mei", "follow", "")
	equal(t, "today's manager again", about(o.ada, round, "Mei"), "self Mei, manager Lena, note Rosa")
	o.decides(round, o.mei, "Mei", "selfOnly", "")
	equal(t, "self only after a begun one", about(o.ada, round, "Mei"), "self Mei, note Rosa")

	o.moves(o.noa, "2026-06-19", `"reportsTo":"`+o.mei+`","department":"Workshop"`)
	o.link(o.ada, o.noa, "noa@example.com")
	equal(t, "joined", about(o.ada, round, "Noa"), "out | joined")
	o.decides(round, o.noa, "Noa", "leaveOut", "")
	equal(t, "left out", about(o.ada, round, "Noa"), "out")
	o.decides(round, o.noa, "Noa", "add", "")
	equal(t, "added", about(o.ada, round, "Noa"), "self Noa, manager Mei")
	o.ends(o.noa, "2026-06-20", "")
	equal(t, "left", about(o.ada, round, "Noa"), "stopped")
	o.now.set(t, "2026-06-25T12:00:00Z")
	o.returns(o.noa, "2026-06-24")
	equal(t, "hired again", about(o.ada, round, "Noa"), "stopped | returned")
	o.decides(round, o.noa, "Noa", "goOn", "")
	equal(t, "goes on", about(o.ada, round, "Noa"), "self Noa, manager Mei")
	o.decides(round, o.noa, "Noa", "takeOut", "")
	equal(t, "taken out", about(o.ada, round, "Noa"), "out")
	o.ends(o.noa, "2026-06-25", "")
	equal(t, "add who left", conflict(o.ada, "POST", round+"/people/"+o.noa, `{"do":"add","seen":"`+seenNow(o.ada, round, "Noa")+`"}`), "notHere")
	goes(o.ada, round, "end")
	equal(t, "after the end", conflict(o.ada, "POST", round+"/people/"+o.mei, `{"do":"takeOut","seen":"`+seenNow(o.ada, round, "Mei")+`"}`), "ended")
}

func TestReviewGiveBack(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.runningRound()
	id := o.text("SELECT id::text FROM review_papers")
	o.decides(round, o.mei, "Mei", "choose", by(o.hr))
	equal(t, "given away", about(o.ada, round, "Mei"), "self Mei, manager Lena, note Rosa")
	o.began(round, o.mei, "manager", o.hr, "begun")
	o.decides(round, o.mei, "Mei", "choose", by(o.boss))
	equal(t, "and back", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Lena")
	equal(t, "the same one", o.text("SELECT string_agg(id::text, ',') FROM review_papers WHERE set_aside_at IS NULL"), id)
	o.decides(round, o.mei, "Mei", "selfOnly", "")
	o.decides(round, o.mei, "Mei", "both", "")
	equal(t, "through only a self-review", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Lena")
	o.began(round, o.ben, "self", o.ben, "begun")
	o.decides(round, o.ben, "Ben", "managerOnly", "")
	equal(t, "without the self-review", about(o.ada, round, "Ben"), "manager Lena")
	o.decides(round, o.ben, "Ben", "both", "")
	equal(t, "it is there again", about(o.ada, round, "Ben"), "self Ben begun, manager Lena")
	o.decides(round, o.ben, "Ben", "takeOut", "")
	o.decides(round, o.ben, "Ben", "add", "")
	equal(t, "after being out", about(o.ada, round, "Ben"), "self Ben begun, manager Lena")
}

func TestReviewDecisionOld(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.runningRound()
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	old, ben := seenNow(o.ada, round, "Mei"), seenNow(o.ada, round, "Ben")
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	got := o.ada.want(409, "POST", round+"/people/"+o.mei, `{"do":"give","seen":"`+old+`"}`)
	equal(t, "reason", got.at("error", "fields", "reason"), "changed")
	equal(t, "as it is now", fmt.Sprint(got.at("person", "manager", "name"), got.at("person", "seen") == seenNow(o.ada, round, "Mei")), "Lena Kochtrue")
	equal(t, "nothing moved", about(o.ada, round, "Mei"), "self Mei, manager Rosa begun, note Lena | newManager")
	page := seenNow(o.ada, round, "Mei")
	o.ada.want(200, "POST", round+"/people/"+o.mei, `{"do":"choose","seen":"`+page+`"`+by(o.hr)+`}`)
	equal(t, "another choice from the same page", conflict(o.ada, "POST", round+"/people/"+o.mei, `{"do":"choose","seen":"`+page+`"`+by(o.other)+`}`), "changed")
	o.ada.want(200, "POST", round+"/people/"+o.ben, `{"do":"takeOut","seen":"`+ben+`"}`)
	status, text := o.whileWaiting(o.ada, "POST", round+"/people/"+o.mei, `{"do":"follow","seen":"`+seenNow(o.ada, round, "Mei")+`"}`, "SELECT FROM review_rounds FOR UPDATE", "UPDATE review_people SET writer_id = $1::text::bigint WHERE chosen", o.other)
	equal(t, "at the same moment", fmt.Sprint(status, strings.Contains(text, `"changed"`)), "409 true")
}

func TestReviewKeepsDone(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.runningRound()
	o.exec("UPDATE review_papers SET done_at = now()")
	o.began(round, o.mei, "self", o.mei, "done")
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	const done = "self Mei done, manager Rosa done, note Jonas"
	equal(t, "done", about(o.ada, round, "Mei"), done)
	for _, do := range []string{"give", "follow", "choose", "selfOnly", "managerOnly"} {
		equal(t, do, conflict(o.ada, "POST", round+"/people/"+o.mei, `{"do":"`+do+`","seen":"`+seenNow(o.ada, round, "Mei")+`"`+by(o.hr)+`}`), "done")
	}
	o.decides(round, o.mei, "Mei", "choose", by(o.boss))
	o.decides(round, o.mei, "Mei", "takeOut", "")
	o.decides(round, o.mei, "Mei", "add", "")
	// Both are final, so the first decision opened them. Nobody is asked for a note then.
	equal(t, "still done", about(o.ada, round, "Mei"), "self Mei done, manager Rosa done")
}

func TestReviewFull(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.exec("WITH made AS (INSERT INTO employees (first_name, last_name) SELECT 'Many', n::text FROM generate_series(1, 1997) n RETURNING id) INSERT INTO review_people (round_id, employee_id, single, taken, added_on) SELECT (SELECT max(id) FROM review_rounds), id, true, true, '2026-06-15' FROM made")
	add := func(id string) int {
		return o.ada.status("POST", round+"/people/"+id, `{"do":"add","seen":""}`)
	}
	statuses := make(chan int, 2)
	for _, id := range []string{o.noa, o.omar} {
		go func() { statuses <- add(id) }()
	}
	equal(t, "two for the last place", (<-statuses)+(<-statuses), 200+409)
	equal(t, "people", o.text("SELECT count(*)::text FROM review_people WHERE taken"), "2000")
	equal(t, "full", conflict(o.ada, "POST", round+"/people/"+o.boss, `{"do":"add","seen":""}`), "tooMany")
}

func TestReviewOwnWriter(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Reviews", o.number(o.ada, "ben@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	round := o.runningRound()
	o.began(round, o.ben, "manager", o.hr, "begun")
	o.moves(o.ben, "2026-06-18", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	for _, do := range []string{"choose", "follow", "keep", "give", "selfOnly", "managerOnly", "both"} {
		if status := o.benC.status("POST", round+"/people/"+o.ben, `{"do":"`+do+`","seen":"`+seenNow(o.benC, round, "Ben")+`"`+by(o.boss)+`}`); status != 403 {
			t.Errorf("%s about oneself: %d", do, status)
		}
	}
	o.benC.want(200, "POST", round+"/people/"+o.mei, `{"do":"choose","seen":"`+seenNow(o.benC, round, "Mei")+`"`+by(o.ben)+`}`)
	equal(t, "oneself as the writer", about(o.ada, round, "Mei"), "self Mei, manager Ben, note Rosa")
	for _, c := range []*client{o.rosa, o.meiC, o.lena} {
		c.want(403, "POST", round+"/people/"+o.mei, `{"do":"takeOut","seen":"x"}`)
	}
	o.exec("UPDATE users SET administrator = true WHERE email = 'ben@example.com'")
	o.benC.want(200, "POST", round+"/people/"+o.ben, `{"do":"keep","seen":"`+seenNow(o.benC, round, "Ben")+`"}`)
}

func TestReviewDeleted(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	o.decides(round, o.ben, "Ben", "choose", by(o.other))
	goes(o.ada, round, "start")
	o.began(round, o.mei, "manager", o.boss, "done")
	o.began(round, o.mei, "note", o.omar, "begun")
	// The job history and goals name people without letting them go.
	remove := func(id string) {
		t.Helper()
		o.exec("UPDATE job_rows SET manager_id = NULL WHERE manager_id = $1::text::bigint", id)
		o.exec("DELETE FROM employees WHERE id = $1::text::bigint", id)
	}
	remove(o.other)
	equal(t, "a chosen writer", about(o.ada, round, "Ben"), "self Ben, note Lena | writerGone")
	equal(t, "only chosen", o.ada.want(200, "GET", round+"/people?search=ben", "").at("people", 0, "goneBegun"), false)
	equal(t, "without a name", o.ada.want(200, "GET", round+"/people?search=ben", "").at("people", 0, "gone"), nil)
	remove(o.boss)
	remove(o.omar)
	equal(t, "the writer of a done one, and of a begun note", about(o.ada, round, "Mei"), "self Mei, manager - done")
	remove(o.hr)
	equal(t, "an earlier manager", about(o.ada, round, "Ben"), "self Ben | writerGone")
	goes(o.ada, round, "end")
	equal(t, "ended", roundPeople(o.ada, round, ""), "Ben: self Ben\nMei: self Mei, manager - done")
	remove(o.mei)
	equal(t, "the person", roundPeople(o.ada, round, ""), "Ben: self Ben")
	equal(t, "counts", fmt.Sprint(o.ada.want(200, "GET", roundsPath, "").at("rounds", 0, "people")), "1")
}

func TestReviewDecisionSame(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.runningRound()
	// A choice of the one who writes anyway looks the same, and isn't.
	same := seenNow(o.ada, round, "Ben")
	o.decides(round, o.ben, "Ben", "choose", by(o.hr))
	equal(t, "after the same writer was chosen", conflict(o.ada, "POST", round+"/people/"+o.ben, `{"do":"selfOnly","seen":"`+same+`"}`), "changed")
	o.exec("UPDATE employees SET user_id = NULL WHERE id = $1::text::bigint", o.boss)
	equal(t, "begun by who can't go on", fmt.Sprint(o.ada.want(200, "GET", round+"/people?search=mei", "").at("people", 0, "goneBegun")), "true")
}

// Who wrote what stays apart after the writers are deleted.
func TestReviewEndedDeleted(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.began(round, o.mei, "note", o.omar, "begun")
	o.began(round, o.mei, "note", o.other, "done")
	goes(o.ada, round, "end")
	before := o.ada.want(200, "GET", roundsPath, "").at("rounds", 0, "done")
	o.exec("DELETE FROM employees WHERE id = ANY ($1::text[]::bigint[])", []string{o.omar, o.other})
	equal(t, "done", o.ada.want(200, "GET", roundsPath, "").at("rounds", 0, "done"), before)
	equal(t, "each", about(o.ada, round, "Mei"), "self Mei, manager Rosa, note - begun, note - done")
}

func TestReviewDecisionLog(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.runningRound()
	o.decides(round, o.mei, "Mei", "choose", by(o.hr))
	o.decides(round, o.mei, "Mei", "choose", by(o.boss))
	o.decides(round, o.ben, "Ben", "takeOut", "")
	o.decides(round, o.noa, "Noa", "add", "")
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	o.decides(round, o.mei, "Mei", "follow", "")
	o.moves(o.mei, "2026-06-20", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	o.decides(round, o.mei, "Mei", "choose", by(o.boss))
	o.decides(round, o.mei, "Mei", "follow", "")
	o.moves(o.mei, "2026-06-20", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	o.decides(round, o.mei, "Mei", "keep", "")
	o.decides(round, o.mei, "Mei", "give", "")
	goes(o.ada, round, "end")
	goes(o.ada, round, "open")
	all := []string{}
	for _, one := range o.ada.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
		one := one.(map[string]any)
		if !strings.HasPrefix(one["subject"].(string), "review") {
			continue
		}
		line := fmt.Sprint(one["action"], " ", one["subject"], " ", one["label"], " ", asJSON(one["fields"]))
		for _, p := range one["people"].([]any) {
			line += " " + p.(map[string]any)["name"].(string)
		}
		all = append(all, line)
	}
	equal(t, "entries", strings.Join(all, "\n"), `change reviewRound Workshop ["opened"]
change reviewRound Workshop ["ended"]
change reviewPaper Workshop ["setAside"] Mei Tanaka Rosa Diaz Lena Koch
change reviewPerson Workshop ["keptWriter"] Mei Tanaka Rosa Diaz
change reviewPerson Workshop ["writer"] Mei Tanaka Rosa Diaz
change reviewPerson Workshop ["writer"] Mei Tanaka Rosa Diaz
change reviewPaper Workshop ["broughtBack"] Mei Tanaka Rosa Diaz
change reviewPerson Workshop ["writer"] Mei Tanaka Jonas Weber
change reviewPaper Workshop ["setAside"] Mei Tanaka Rosa Diaz Jonas Weber
change reviewPerson Workshop ["added"] Noa Adler
change reviewPerson Workshop ["takenOut"] Ben Adler
change reviewPerson Workshop ["writer"] Mei Tanaka Rosa Diaz
change reviewPaper Workshop ["broughtBack"] Mei Tanaka Rosa Diaz
change reviewPerson Workshop ["writer"] Mei Tanaka Lena Koch
change reviewPaper Workshop ["setAside"] Mei Tanaka Rosa Diaz
change reviewRound Workshop ["started"]
add reviewRound Workshop []`)
}
