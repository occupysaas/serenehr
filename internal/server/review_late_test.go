package server

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// decided sends a decision about somebody as they are now, and returns the status and the answer.
func decided(c *client, round, id, name, do, more string) (int, string) {
	c.site.t.Helper()
	return c.try("POST", round+"/people/"+id, fmt.Sprintf(`{"do":%q,"seen":%q%s}`, do, seenNow(c, round, name), more))
}

// dates tells what is missing about somebody, what of it is late, both dates and who is away.
func dates(c *client, round, name string) string {
	c.site.t.Helper()
	m := c.want(200, "GET", round+"/people?search="+url.QueryEscape(name), "").at("people", 0).(map[string]any)
	away := m["awayUntil"].(map[string]any)
	return strings.ReplaceAll(fmt.Sprint(asJSON(m["unfinished"]), " late ", asJSON(m["late"]), " ", m["selfDue"], " ", m["managerDue"], " away ", away["self"], " ", away["manager"]), "<nil>", "-")
}

func TestReviewMoreTime(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	more := func(fields string) int {
		t.Helper()
		status, _ := decided(o.ada, round, o.mei, "Mei", "moreTime", fields)
		return status
	}
	equal(t, "in a draft", more(`,"selfDue":"2027-01-16"`), 400)
	goes(o.ada, round, "start")
	equal(t, "at first", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-01-15 2027-01-29 away - -`)
	for what, fields := range map[string]string{"nothing": "", "no day": `,"selfDue":"soon"`, "the same day": `,"selfDue":"2027-01-15"`, "earlier": `,"managerDue":"2027-01-28"`, "one of them wrong": `,"selfDue":"2027-01-16","managerDue":"2027-01-29"`} {
		equal(t, what, more(fields), 400)
	}
	equal(t, "nothing changed", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-01-15 2027-01-29 away - -`)
	old := seenNow(o.ada, round, "Mei")
	equal(t, "one day", more(`,"selfDue":"2027-01-16"`), 200)
	equal(t, "only the self-review", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-01-16 2027-01-29 away - -`)
	equal(t, "an old page", conflict(o.ada, "POST", round+"/people/"+o.mei, `{"do":"moreTime","seen":"`+old+`","selfDue":"2027-02-01"}`), "changed")
	equal(t, "past the manager's", more(`,"selfDue":"2027-02-05"`), 200)
	equal(t, "both moved", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-02-05 2027-02-05 away - -`)
	equal(t, "hers", fmt.Sprint(o.meiC.want(200, "GET", myReviews, "").at("write", 0, "due"), " ", o.meiC.want(200, "GET", myReviews, "").at("about", 0, "selfDue"), " ", o.meiC.want(200, "GET", myReviews, "").at("about", 0, "managerDue"), " ", o.meiC.want(200, "GET", paperPath(round, o.mei, "self"), "").at("due")), "2027-02-05 2027-02-05 2027-02-05 2027-02-05")
	equal(t, "her manager's", o.rosa.want(200, "GET", paperPath(round, o.mei, "manager"), "").at("due"), "2027-02-05")
	equal(t, "nobody else's", dates(o.ada, round, "Ben"), `["self","manager"] late [] 2027-01-15 2027-01-29 away - -`)
	equal(t, "the manager's alone", more(`,"managerDue":"2027-02-10"`), 200)
	equal(t, "only that", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-02-05 2027-02-10 away - -`)

	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"selfDue":"2027-02-08","managerDue":"2027-02-09"`))
	equal(t, "the round's is later", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-02-08 2027-02-10 away - -`)
	o.ada.want(204, "PATCH", round, changing(o.ada, round, `,"selfDue":"2027-01-10","managerDue":"2027-01-11"`))
	equal(t, "the round's is earlier", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-02-05 2027-02-10 away - -`)

	o.now.set(t, "2027-02-20T12:00:00Z")
	equal(t, "yesterday", more(`,"selfDue":"2027-02-19"`), 400)
	equal(t, "today", more(`,"selfDue":"2027-02-20"`), 200)
	equal(t, "the log", o.text("SELECT string_agg(e.first_name || ' ' || array_to_string(l.fields, ','), '; ' ORDER BY l.id) FROM log l JOIN employees e ON e.id = ANY (l.employees) WHERE l.subject = 'review_people' AND l.label = 'Workshop'"),
		"Mei moreTime; Mei moreTime; Mei moreTime; Mei moreTime")

	o.role(o.ada, "Reviews", o.number(o.ada, "mei@example.com")+","+o.number(o.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	status, _ := decided(o.meiC, round, o.mei, "Mei", "moreTime", `,"selfDue":"2027-03-01"`)
	equal(t, "for herself", status, 403)
	status, _ = decided(o.jonas, round, o.mei, "Mei", "moreTime", `,"selfDue":"2027-03-01"`)
	equal(t, "somebody else", status, 200)

	finishes(o.meiC, paperPath(round, o.mei, "self"))
	equal(t, "what is final", more(`,"selfDue":"2027-04-01"`), 400)
	equal(t, "the other side", more(`,"managerDue":"2027-04-01"`), 200)
	finishes(o.rosa, paperPath(round, o.mei, "manager"))
	equal(t, "open", more(`,"managerDue":"2027-05-01"`), 409)
	o.decides(round, o.ben, "Ben", "managerOnly", "")
	status, _ = decided(o.ada, round, o.ben, "Ben", "moreTime", `,"selfDue":"2027-05-01"`)
	equal(t, "what nobody asks for", status, 400)
}

func TestReviewLate(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	// counts tells who is in the list of those who haven't finished, and the numbers.
	counts := func() string {
		t.Helper()
		got := o.ada.want(200, "GET", round+"/people?show=unfinished", "")
		names := ""
		for _, one := range got.at("people").([]any) {
			names += strings.Fields(one.(map[string]any)["name"].(string))[0] + " "
		}
		return fmt.Sprint(names, got.at("unfinished"), " ", got.at("late"))
	}
	equal(t, "before the date", counts(), "Ben Mei 2 0")
	// Mei doesn't work on Fridays. It makes no difference.
	o.off(o.boss, o.vacation, "approved", "2027-01-25", "2027-02-02", "1")
	o.off(o.mei, o.vacation, "approved", "2027-01-11", "2027-01-14", "1")
	equal(t, "away on the day it is due", dates(o.ada, round, "Mei"), `["self","manager"] late [] 2027-01-15 2027-01-29 away - 2027-02-02`)

	o.now.set(t, "2027-01-15T12:00:00Z")
	equal(t, "on the day", dates(o.ada, round, "Mei")+" "+counts(), `["self","manager"] late [] 2027-01-15 2027-01-29 away - 2027-02-02 Ben Mei 2 0`)
	o.now.set(t, "2027-01-16T12:00:00Z")
	equal(t, "the next day", dates(o.ada, round, "Mei")+" "+counts(), `["self","manager"] late ["self"] 2027-01-15 2027-01-29 away - 2027-02-02 Ben Mei 2 2`)
	o.off(o.mei, o.sick, "approved", "2027-01-18", "2027-01-21", "8")
	o.now.set(t, "2027-01-19T12:00:00Z")
	equal(t, "away since yesterday", dates(o.ada, round, "Mei"), `["self","manager"] late ["self"] 2027-01-15 2027-01-29 away 2027-01-21 2027-02-02`)
	text := asJSON(o.ada.want(200, "GET", round+"/people", "").body)
	for _, secret := range []string{"Vacation", "Sick", "By the sea"} {
		if strings.Contains(text, secret) {
			t.Errorf("the list says %q", secret)
		}
	}
	o.now.set(t, "2027-01-22T12:00:00Z")
	equal(t, "back", dates(o.ada, round, "Mei"), `["self","manager"] late ["self"] 2027-01-15 2027-01-29 away - 2027-02-02`)
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	equal(t, "final", dates(o.ada, round, "Mei")+" "+counts(), `["manager"] late [] 2027-01-15 2027-01-29 away - 2027-02-02 Ben Mei 2 1`)

	// Nobody can write these now, and they are still missing.
	o.exec("UPDATE employees SET user_id = NULL WHERE id = $1::text::bigint", o.ben)
	o.moves(o.mei, "2027-01-20", `"reportsTo":"","department":"Workshop"`)
	o.now.set(t, "2027-01-30T12:00:00Z")
	equal(t, "without a manager", dates(o.ada, round, "Mei"), `["manager"] late ["manager"] 2027-01-15 2027-01-29 away - -`)
	equal(t, "without an account", dates(o.ada, round, "Ben")+" "+counts(), `["self","manager"] late ["self","manager"] 2027-01-15 2027-01-29 away - - Ben Mei 2 2`)
	o.decides(round, o.mei, "Mei", "selfOnly", "")
	equal(t, "open, with a note that nobody waits for", dates(o.ada, round, "Mei")+" "+counts(), `[] late [] 2027-01-15 2027-01-29 away - - Ben 1 1`)
	equal(t, "it says that it is open", o.ada.want(200, "GET", round+"/people?search=Mei", "").at("people", 0, "opened"), true)
	goes(o.ada, round, "end")
	equal(t, "after the end", dates(o.ada, round, "Ben")+" "+counts(), `[] late [] 2027-01-15 2027-01-29 away - - 0 0`)
}

func TestReviewMoreTimeWithdrawn(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.decides(round, o.mei, "Mei", "choose", by(o.hr))
	o.decides(round, o.mei, "Mei", "moreTime", `,"selfDue":"2027-02-05"`)
	goes(o.ada, round, "withdraw")
	equal(t, "a draft has the round's dates", dates(o.ada, round, "Mei"), `[] late [] 2027-01-15 2027-01-29 away - -`)
}
