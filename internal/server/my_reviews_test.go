package server

import (
	"fmt"
	"strings"
	"testing"
)

const myReviews = "/api/serenehr/1/reviews"

// mine tells what somebody has to write and who writes about them, by round.
func mine(c *client) string {
	c.site.t.Helper()
	got := c.want(200, "GET", myReviews, "")
	lines := []string{}
	for _, one := range got.at("write").([]any) {
		one := one.(map[string]any)
		lines = append(lines, fmt.Sprint(one["round"].(map[string]any)["name"], ": ", one["kind"], " about ", one["about"].(map[string]any)["name"], " by ", one["due"], " ", one["state"]))
	}
	for _, one := range got.at("about").([]any) {
		one := one.(map[string]any)
		writer := "nobody yet"
		if one["writer"] != nil {
			writer = one["writer"].(map[string]any)["name"].(string)
		}
		if one["managerReview"] == false {
			writer = "no manager's review"
		}
		lines = append(lines, fmt.Sprint(one["round"].(map[string]any)["name"], ": about me, ", writer, " ", asJSON(one["notes"])))
	}
	return strings.Join(lines, "\n")
}

func TestMyReviews(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Reviews", o.number(o.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	o.options(o.ada, "jobTitle", "Mechanic")
	round := o.workshop("Workshop")
	o.workshop("Still a draft")
	equal(t, "before the start", mine(o.meiC), "")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.hr+`","department":"Workshop","jobTitle":"Mechanic"`)
	o.decides(round, o.ben, "Ben", "choose", by(o.omar))
	for who, c := range map[*client]string{
		o.meiC:  "Workshop: self about Mei Tanaka by 2027-01-15 open\nWorkshop: about me, Lena Koch [\"Rosa Diaz\"]",
		o.benC:  "Workshop: self about Ben Adler by 2027-01-15 open\nWorkshop: about me, Omar Adler [\"Lena Koch\"]",
		o.lena:  "Workshop: note about Ben Adler by 2027-01-15 open\nWorkshop: manager about Mei Tanaka by 2027-01-29 open",
		o.rosa:  "Workshop: note about Mei Tanaka by 2027-01-15 open",
		o.omarC: "Workshop: manager about Ben Adler by 2027-01-29 open",
		o.noaC:  "", o.jonas: "", o.ada: "",
	} {
		equal(t, "for "+who.who(), mine(who), c)
	}
	// The whole answer, so that nothing else of Mei gets out.
	id := strings.TrimPrefix(round, roundsPath+"/")
	equal(t, "an earlier manager", asJSON(o.rosa.want(200, "GET", myReviews, "").body),
		`{"about":[],"earlier":[],"write":[{"about":{"id":"`+o.mei+`","jobTitle":"Mechanic","name":"Mei Tanaka"},"due":"2027-01-15","kind":"note","levels":[],"opened":false,"otherFinal":null,"overall":false,"questions":[],"round":{"ends":"2026-12-31","id":"`+id+`","name":"Workshop","starts":"2026-01-01"},"state":"open"}]}`)
	questions := func(c *client, n int) string {
		all := []string{}
		for _, q := range c.want(200, "GET", myReviews, "").at("write", n, "questions").([]any) {
			all = append(all, q.(map[string]any)["text"].(string))
		}
		return fmt.Sprint(strings.Join(all, ";"), " ", c.want(200, "GET", myReviews, "").at("write", n, "overall"))
	}
	equal(t, "the person's questions", questions(o.meiC, 0), "What went well?;How can we help? false")
	equal(t, "the manager's questions", questions(o.lena, 1), "What went well?;Team work true")
	o.rosa.want(403, "GET", people+"/"+o.mei+"?fields=firstName", "")
	o.rosa.want(403, "GET", round, "")
	o.rosa.want(403, "GET", round+"/people", "")

	o.began(round, o.mei, "manager", o.hr, "done")
	o.began(round, o.mei, "self", o.mei, "begun")
	equal(t, "what is done comes last", mine(o.lena), "Workshop: note about Ben Adler by 2027-01-15 open\nWorkshop: manager about Mei Tanaka by 2027-01-29 done")
	equal(t, "begun", mine(o.meiC), "Workshop: self about Mei Tanaka by 2027-01-15 begun\nWorkshop: about me, Lena Koch [\"Rosa Diaz\"]")
	o.decides(round, o.ben, "Ben", "selfOnly", "")
	equal(t, "only a self-review", mine(o.benC), "Workshop: self about Ben Adler by 2027-01-15 open\nWorkshop: about me, no manager's review []")
	o.decides(round, o.ben, "Ben", "both", "")
	o.exec("UPDATE job_rows SET manager_id = NULL WHERE employee_id = $1::text::bigint", o.ben)
	equal(t, "nobody decided yet", mine(o.benC), "Workshop: self about Ben Adler by 2027-01-15 open\nWorkshop: about me, nobody yet []")
	o.ends(o.boss, "2026-06-20", "")
	equal(t, "who left", mine(o.rosa), "")
	o.decides(round, o.ben, "Ben", "takeOut", "")
	equal(t, "taken out", mine(o.benC), "")
	goes(o.ada, round, "end")
	equal(t, "ended", mine(o.meiC), "")
}

func TestReviewsInMenu(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Reviews", o.number(o.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	o.role(o.ada, "Nearly", o.number(o.ada, "noa@example.com"), `"reviews.manage"`, "")
	// Omar managed Mei for three days.
	o.moves(o.mei, "2026-02-01", `"reportsTo":"`+o.omar+`","department":"Workshop"`)
	o.moves(o.mei, "2026-02-04", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	round := o.workshop("Workshop")
	menu := func() string {
		t.Helper()
		has := []string{}
		for _, one := range []struct {
			name string
			c    *client
		}{{"ada", o.ada}, {"jonas", o.jonas}, {"noa", o.noaC}, {"mei", o.meiC}, {"ben", o.benC}, {"rosa", o.rosa}, {"lena", o.lena}, {"omar", o.omarC}} {
			if one.c.want(200, "GET", "/api/serenehr/1/access", "").at("reviews") == true {
				has = append(has, one.name)
			}
		}
		return strings.Join(has, " ")
	}
	equal(t, "a draft", menu(), "ada jonas noa")
	goes(o.ada, round, "start")
	equal(t, "running", menu(), "ada jonas noa mei ben rosa lena")
	o.decides(round, o.ben, "Ben", "choose", by(o.omar))
	o.ends(o.other, "2026-06-15", "")
	equal(t, "a chosen writer, and somebody who left", menu(), "ada noa mei ben rosa lena omar")
	goes(o.ada, round, "end")
	equal(t, "ended", menu(), "ada noa")
}
