package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// try sends a request from any goroutine.
func (c *client) try(method, path, body string) (int, string) {
	req, err := http.NewRequestWithContext(c.site.t.Context(), method, c.site.url+path, strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = res.Body.Close() }()
	text, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(text)
}

// atVersion is the body for finalizing or taking back a paper as it is now.
func atVersion(c *client, paper string) string {
	c.site.t.Helper()
	return fmt.Sprintf(`{"version":%v}`, c.want(200, "GET", paper, "").at("version"))
}

// fills answers everything in a paper.
func fills(c *client, paper string) {
	c.site.t.Helper()
	got := c.want(200, "GET", paper, "")
	more := ""
	if got.at("kind") == "note" {
		more = `,"note":"A note by ` + c.who() + `"`
	} else {
		all := []string{}
		for _, q := range got.at("questions").([]any) {
			q := q.(map[string]any)
			if q["kind"] == "scale" {
				all = append(all, rated(q["id"].(string), "1"))
			} else {
				all = append(all, answered(q["id"].(string), "Written by "+c.who()))
			}
		}
		more = answers(all...)
		if got.at("overall") == true {
			more += `,"rating":2`
		}
	}
	c.want(200, "PATCH", paper, savingAs(got.at("version"), more))
}

// finishes answers everything and makes it final. It says whether both sides can read it now.
func finishes(c *client, paper string) bool {
	c.site.t.Helper()
	fills(c, paper)
	return c.want(200, "POST", paper+"/final", atVersion(c, paper)).at("opened").(bool)
}

// open tells for whom the texts of a person are open: "no", "nobody", or a first name.
func (o *crew) open(round, id string) string {
	o.t.Helper()
	return o.text(`SELECT coalesce((SELECT CASE WHEN p.opened_at IS NULL THEN 'no' ELSE coalesce(e.first_name, 'nobody') END FROM review_people p LEFT JOIN employees e ON e.id = p.opened_to
		WHERE p.round_id = $1::text::bigint AND p.employee_id = $2::text::bigint), 'not in it')`, strings.TrimPrefix(round, roundsPath+"/"), id)
}

func TestReviewFinal(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	self, manager := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager")
	first, second, team := questionID(o.meiC, self, 0), questionID(o.meiC, self, 1), questionID(o.rosa, manager, 1)
	missing := func(c *client, paper string) string {
		t.Helper()
		return asJSON(c.want(409, "POST", paper+"/final", atVersion(c, paper)).at("error", "fields"))
	}
	const is = `"It is missing."`
	equal(t, "nothing written", missing(o.meiC, self), `{"question.`+first+`":`+is+`,"question.`+second+`":`+is+`,"reason":"missing"}`)
	o.meiC.want(200, "PATCH", self, saving(o.meiC, self, answers(answered(first, "The depot"))))
	equal(t, "one missing", missing(o.meiC, self), `{"question.`+second+`":`+is+`,"reason":"missing"}`)
	o.rosa.want(200, "PATCH", manager, saving(o.rosa, manager, answers(answered(first, "Good"))))
	equal(t, "a level and the rating", missing(o.rosa, manager), `{"question.`+team+`":`+is+`,"rating":`+is+`,"reason":"missing"}`)

	o.meiC.want(200, "PATCH", self, saving(o.meiC, self, answers(answered(second, "Time"))))
	stale := savingAs(2, answers(answered(second, "From an old window")))
	equal(t, "an old page", conflict(o.meiC, "POST", self+"/final", `{"version":1}`), "changed")
	o.meiC.want(400, "POST", self+"/final", `{}`)
	equal(t, "final", asJSON(o.meiC.want(200, "POST", self+"/final", `{"version":2}`).body), `{"opened":false,"state":"done","version":3}`)
	equal(t, "twice", conflict(o.meiC, "POST", self+"/final", `{"version":3}`), "final")
	equal(t, "a change", conflict(o.meiC, "PATCH", self, savingAs(3, answers(answered(second, "x")))), "final")
	equal(t, "the page", strings.HasPrefix(written(o.meiC, self), "done false"), true)
	equal(t, "what the other side knows", o.rosa.want(200, "GET", manager, "").at("otherFinal"), true)
	o.rosa.want(404, "POST", self+"/take-back", `{"version":3}`)
	o.ada.want(404, "POST", self+"/take-back", `{"version":3}`)
	o.ada.want(404, "POST", manager+"/final", `{"version":1}`)
	equal(t, "taken back", asJSON(o.meiC.want(200, "POST", self+"/take-back", `{"version":3}`).body), `{"state":"begun","version":4}`)
	equal(t, "a window from before that", conflict(o.meiC, "PATCH", self, stale), "changed")
	equal(t, "what isn't final can't be taken back", conflict(o.meiC, "POST", self+"/take-back", `{"version":4}`), "changed")
	equal(t, "the log", o.text("SELECT string_agg(array_to_string(l.fields, ',') || ' ' || l.label || ' ' || (SELECT string_agg(e.first_name, '+' ORDER BY e.id) FROM employees e WHERE e.id = ANY (l.employees)), '; ' ORDER BY l.id) FROM log l WHERE l.subject = 'review_papers'"),
		"final Workshop Mei; takenBack Workshop Mei")
	equal(t, "no text in the log", strings.Contains(o.text("SELECT string_agg(log::text, ' ') FROM log"), "depot"), false)

	free := addRound(o.ada, "Free", "")
	o.ada.want(204, "PATCH", free, changing(o.ada, free, `,"overall":false,"questions":[{"text":"Anything?","asks":"both","kind":"text","required":false}],"places":{"departments":["`+o.optionID("department", "Workshop")+`"]}`))
	goes(o.ada, free, "start")
	self = paperPath(free, o.mei, "self")
	equal(t, "an empty form", missing(o.meiC, self), `{"answers":`+is+`,"reason":"missing"}`)
	equal(t, "one answer is enough", finishes(o.meiC, self), false)
}

func TestReviewOpens(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	self, manager, note := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager"), paperPath(round, o.mei, "note")
	equal(t, "the note", finishes(o.rosa, note), false)
	o.rosa.want(200, "POST", note+"/take-back", atVersion(o.rosa, note))
	equal(t, "the person first", finishes(o.meiC, self), false)
	equal(t, "not yet", o.open(round, o.mei), "no")
	equal(t, "then the manager, without the note", finishes(o.lena, manager), true)
	equal(t, "open", o.open(round, o.mei), "Lena")
	equal(t, "in the list", about(o.ada, round, "Mei"), "self Mei done, manager Lena done")
	for what, one := range map[string]struct {
		c    *client
		path string
	}{"self": {o.meiC, self}, "manager": {o.lena, manager}, "note": {o.rosa, note}} {
		at := fmt.Sprintf(`{"version":%v}`, one.c.want(200, "GET", one.path, "").at("version"))
		equal(t, what+" taken back", conflict(one.c, "POST", one.path+"/take-back", at), "opened")
		equal(t, what+" final", conflict(one.c, "POST", one.path+"/final", at), "opened")
		equal(t, what+" written", conflict(one.c, "PATCH", one.path, saving(one.c, one.path, "")), "opened")
	}
	for _, do := range []string{"give", "follow", "choose", "keep", "selfOnly", "managerOnly", "both"} {
		equal(t, do, conflict(o.ada, "POST", round+"/people/"+o.mei, `{"do":"`+do+`","seen":"`+seenNow(o.ada, round, "Mei")+`"`+by(o.boss)+`}`), "opened")
	}
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	o.decides(round, o.mei, "Mei", "takeOut", "")
	o.decides(round, o.mei, "Mei", "add", "")
	equal(t, "a new manager changes nothing", about(o.ada, round, "Mei"), "self Mei done, manager Lena done")
	equal(t, "still open for the same one", o.open(round, o.mei), "Lena")

	self, manager = paperPath(round, o.ben, "self"), paperPath(round, o.ben, "manager")
	equal(t, "the manager first", finishes(o.lena, manager), false)
	equal(t, "then the person", finishes(o.benC, self), true)

	// Only one side.
	second := o.workshop("Second")
	goes(o.ada, second, "start")
	self, manager = paperPath(second, o.mei, "self"), paperPath(second, o.mei, "manager")
	finishes(o.meiC, self)
	o.moves(o.mei, "2026-06-20", `"department":"Workshop"`)
	equal(t, "nobody to write the other one", about(o.ada, second, "Mei"), "self Mei done, note Rosa | noWriter")
	equal(t, "a decision is waited for", o.open(second, o.mei), "no")
	o.decides(second, o.mei, "Mei", "choose", by(o.omar))
	fills(o.omarC, paperPath(second, o.mei, "manager"))
	o.decides(second, o.mei, "Mei", "selfOnly", "")
	equal(t, "going on without it, and without a manager", o.open(second, o.mei), "nobody")
	equal(t, "what was begun can't go on", conflict(o.omarC, "PATCH", manager, saving(o.omarC, manager, "")), "opened")
	o.decides(second, o.ben, "Ben", "managerOnly", "")
	equal(t, "only the manager's", finishes(o.lena, paperPath(second, o.ben, "manager")), true)

	o.moves(o.mei, "2026-06-20", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	third := o.workshop("Third")
	goes(o.ada, third, "start")
	finishes(o.benC, paperPath(third, o.ben, "self"))
	o.decides(third, o.ben, "Ben", "selfOnly", "")
	equal(t, "only a self-review is for today's manager", o.open(third, o.ben), "Lena")
}

func TestReviewFinalTogether(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	rounds := []string{}
	for i := range 20 {
		round := o.workshop(fmt.Sprint("Round ", i))
		goes(o.ada, round, "start")
		fills(o.meiC, paperPath(round, o.mei, "self"))
		fills(o.rosa, paperPath(round, o.mei, "manager"))
		if finishes(o.benC, paperPath(round, o.ben, "self")) {
			t.Fatal("too early")
		}
		fills(o.lena, paperPath(round, o.ben, "manager"))
		rounds = append(rounds, round)
	}
	var all sync.WaitGroup
	for _, round := range rounds {
		for _, one := range []struct {
			c     *client
			about string
			what  string
		}{{o.meiC, o.mei, "self/final"}, {o.rosa, o.mei, "manager/final"}, {o.benC, o.ben, "self/take-back"}, {o.lena, o.ben, "manager/final"}} {
			version := `{"version":1}`
			if one.what == "self/take-back" {
				version = `{"version":2}`
			}
			all.Go(func() {
				status, text := one.c.try("POST", myReviews+"/"+strings.TrimPrefix(round, roundsPath+"/")+"/"+one.about+"/"+one.what, version)
				if status != 200 && !(one.about == o.ben && status == 409 && strings.Contains(text, `"opened"`)) {
					t.Errorf("%s %s = %d %s", round, one.what, status, text)
				}
			})
		}
	}
	all.Wait()
	for _, round := range rounds {
		equal(t, round+", both at once", o.open(round, o.mei), "Rosa")
		both := o.text("SELECT (count(*) FILTER (WHERE done_at IS NOT NULL) = 2)::text FROM review_papers WHERE round_id = $1::text::bigint AND employee_id = $2::text::bigint", strings.TrimPrefix(round, roundsPath+"/"), o.ben)
		equal(t, round+", open only if both are final", o.open(round, o.ben) != "no", both == "true")
	}
}

func TestReviewEndOpens(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := addRound(o.ada, "All", form)
	for _, one := range []string{o.other, o.hr} {
		o.ada.want(200, "POST", round+"/people/"+one, `{"do":"takeOut","seen":"`+seenNow(o.ada, round, map[string]string{o.other: "Jonas", o.hr: "Lena"}[one])+`"}`)
	}
	o.decides(round, o.boss, "Rosa", "choose", by(o.hr))
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	fills(o.rosa, paperPath(round, o.mei, "manager"))
	finishes(o.lena, paperPath(round, o.ben, "manager"))
	fills(o.benC, paperPath(round, o.ben, "self"))
	fills(o.noaC, paperPath(round, o.noa, "self"))
	finishes(o.omarC, paperPath(round, o.omar, "self"))
	finishes(o.rosa, paperPath(round, o.boss, "self"))
	equal(t, "how many haven't finished", o.ada.want(200, "GET", round, "").at("unfinished"), 5.0)
	o.decides(round, o.boss, "Rosa", "takeOut", "")
	o.exec("INSERT INTO status_rows (employee_id, starts, status_id) SELECT $1::text::bigint, '2026-06-19', id FROM list_options WHERE list = 'employmentHistoryStatus' AND ends LIMIT 1", o.omar)
	equal(t, "without who left or was taken out", o.ada.want(200, "GET", round, "").at("unfinished"), 3.0)
	goes(o.ada, round, "end")
	opens := func() string {
		t.Helper()
		return fmt.Sprint("Mei ", o.open(round, o.mei), ", Ben ", o.open(round, o.ben), ", Noa ", o.open(round, o.noa), ", Omar ", o.open(round, o.omar), ", Rosa ", o.open(round, o.boss))
	}
	const open = "Mei Rosa, Ben Lena, Noa no, Omar Rosa, Rosa no"
	equal(t, "self only, manager only, none, left, taken out", opens(), open)
	goes(o.ada, round, "open")
	equal(t, "opened again", opens(), open)
	manager := paperPath(round, o.mei, "manager")
	equal(t, "the missing one can't be written anymore", conflict(o.rosa, "PATCH", manager, saving(o.rosa, manager, "")), "opened")
	o.moves(o.noa, "2026-06-18", `"reportsTo":"`+o.hr+`"`)
	finishes(o.noaC, paperPath(round, o.noa, "self"))
	equal(t, "the others go on with today's manager", finishes(o.lena, paperPath(round, o.noa, "manager")), true)
	o.decides(round, o.boss, "Rosa", "add", "")
	equal(t, "and who comes back", finishes(o.lena, paperPath(round, o.boss, "manager")), true)
}
