package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// bothPath is where both sides read what is open about somebody.
func bothPath(round, about string) string {
	return strings.TrimSuffix(paperPath(round, about, ""), "/")
}

const ofEveryone = `{"scope":"everyone","field":"reviews","level":"view"}`

// readings tells whose texts are in an answer: every text in these tests names its writer.
func readings(body any) string {
	text, all := asJSON(body), []string{}
	for _, name := range []string{"mei", "rosa", "lena", "omar"} {
		if strings.Contains(text, "Written by "+name) || strings.Contains(text, "A note by "+name) {
			all = append(all, name)
		}
	}
	return strings.Join(all, " ")
}

// reading has a round in which Lena writes about Mei and Rosa has a note. Omar had begun before.
func (o *crew) reading() string {
	o.t.Helper()
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(o.t, "2026-06-20T12:00:00Z")
	o.decides(round, o.mei, "Mei", "choose", by(o.omar))
	fills(o.omarC, paperPath(round, o.mei, "manager"))
	o.decides(round, o.mei, "Mei", "choose", by(o.hr))
	return round
}

func TestReviewReading(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Reviews", o.number(o.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	round := o.reading()
	both := bothPath(round, o.mei)
	everyone := map[string]*client{"Mei": o.meiC, "Lena": o.lena, "Rosa": o.rosa, "Omar": o.omarC, "Jonas": o.jonas, "Noa": o.noaC, "Ben": o.benC, "Ada": o.ada}
	// sees tells who gets which texts through any address.
	sees := func(when string, want map[string]string) {
		t.Helper()
		for who, c := range everyone {
			got := []string{}
			for _, path := range []string{both, paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager"), paperPath(round, o.mei, "note"), myReviews, round, round + "/people",
				"/api/serenehr/1/employees/" + o.mei + "/reviews", "/api/serenehr/1/employees/" + o.mei + "/profile", "/api/serenehr/1/log"} {
				_, text := c.try("GET", path, "")
				for _, name := range strings.Fields(readings(text)) {
					if !slices.Contains(got, name) {
						got = append(got, name)
					}
				}
			}
			slices.Sort(got)
			equal(t, when+", "+who+" sees", strings.Join(got, " "), want[who])
		}
	}
	fills(o.meiC, paperPath(round, o.mei, "self"))
	fills(o.lena, paperPath(round, o.mei, "manager"))
	fills(o.rosa, paperPath(round, o.mei, "note"))
	own := map[string]string{"Mei": "mei", "Lena": "lena", "Rosa": "rosa", "Omar": "omar"}
	sees("drafts", own)
	finishes(o.rosa, paperPath(round, o.mei, "note"))
	withNote := map[string]string{"Mei": "mei", "Lena": "lena rosa", "Rosa": "rosa", "Omar": "omar"}
	sees("the note is final", withNote)
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	sees("one side is final", withNote)
	for who, c := range everyone {
		equal(t, who+", before it is open", asJSON(c.want(404, "GET", both, "").body), `{"error":{"message":"There is nothing to read here."}}`)
	}
	finishes(o.lena, paperPath(round, o.mei, "manager"))
	sees("open", map[string]string{"Mei": "lena mei", "Lena": "lena mei rosa", "Rosa": "rosa", "Omar": "omar", "Ada": "lena mei rosa"})

	got := o.meiC.want(200, "GET", both, "")
	equal(t, "what the person gets", fmt.Sprint(got.at("round", "name"), "; ", got.at("about", "name"), "; ", len(got.at("questions").([]any)), "; ", got.at("self", "writer"), "; ", got.at("manager", "writer"), "; ", got.at("manager", "rating"), "; ", asJSON(got.at("notes"))),
		"Workshop; Mei Tanaka; 3; Mei Tanaka; Lena Koch; 2; []")
	equal(t, "what the manager gets", asJSON(o.lena.want(200, "GET", both, "").at("notes")), `[{"name":"Rosa Diaz","text":"A note by rosa@example.com"}]`)
	o.meiC.want(404, "GET", bothPath(round, o.ben), "")
	o.meiC.want(404, "GET", myReviews+"/x/"+o.mei, "")
	equal(t, "Mei's list", mine(o.meiC), "Workshop: self about Mei Tanaka by 2027-01-15 done\nWorkshop: about me, Lena Koch [\"Rosa Diaz\"]")
	list := o.meiC.want(200, "GET", myReviews, "")
	equal(t, "it says that it is open", fmt.Sprint(list.at("write", 0, "opened"), list.at("about", 0, "opened"), list.at("about", 0, "selfFinal"), list.at("about", 0, "managerFinal"), list.at("write", 0, "otherFinal")), "true true true true true")
}

func TestReviewReadingByRole(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'lena@example.com'")
	o.role(o.ada, "Readers", o.number(o.ada, "jonas@example.com"), "", ofEveryone)
	o.role(o.ada, "Heads", o.number(o.ada, "rosa@example.com"), "", `{"scope":"below","field":"reviews","level":"view"}`)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	ofMei, profile := "/api/serenehr/1/employees/"+o.mei+"/reviews", "/api/serenehr/1/employees/"+o.mei+"/profile"
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	for who, c := range map[string]*client{"HR": o.lena, "a reader": o.jonas, "a head": o.rosa, "an administrator": o.ada} {
		c.want(404, "GET", bothPath(round, o.mei), "")
		equal(t, who+" isn't told yet", asJSON(c.want(200, "GET", ofMei, "").body), `{"hasMore":false,"reviews":[]}`)
		equal(t, who+" has the tab", c.want(200, "GET", profile, "").at("canSeeReviews"), true)
	}
	for who, c := range map[string]*client{"the person": o.meiC, "a colleague": o.omarC, "who reports to her": o.noaC} {
		c.want(404, "GET", ofMei, "")
		if who == "the person" {
			equal(t, who+" has no tab", c.want(200, "GET", profile, "").at("canSeeReviews"), false)
		}
	}
	// Whoever reads by role and gets the review can't read the other side on the way.
	o.decides(round, o.mei, "Mei", "choose", by(o.other))
	o.jonas.want(404, "GET", bothPath(round, o.mei), "")
	fills(o.jonas, paperPath(round, o.mei, "manager"))
	o.decides(round, o.mei, "Mei", "follow", "")
	o.jonas.want(404, "GET", bothPath(round, o.mei), "")
	o.decides(round, o.mei, "Mei", "choose", by(o.other))
	o.jonas.want(404, "GET", bothPath(round, o.mei), "")
	equal(t, "nothing of Mei's in his page", readings(o.jonas.want(200, "GET", paperPath(round, o.mei, "manager"), "").body), "")
	before := o.text("SELECT max(id)::text FROM log")
	finishes(o.jonas, paperPath(round, o.mei, "manager"))
	o.jonas.want(200, "GET", bothPath(round, o.mei), "")
	equal(t, "one of the sides isn't in the log", o.text("SELECT count(*)::text FROM log WHERE action = 'view' AND id > $1::text::bigint", before), "0")
	for who, c := range map[string]*client{"HR": o.lena, "a head": o.rosa, "an administrator": o.ada} {
		equal(t, who+" reads both", fmt.Sprint(c.want(200, "GET", bothPath(round, o.mei), "").at("self") != nil, c.want(200, "GET", bothPath(round, o.mei), "").at("manager") != nil), "true true")
		equal(t, who+" finds it", fmt.Sprint(c.want(200, "GET", ofMei, "").at("reviews", 0, "round", "name")), "Workshop")
	}
	equal(t, "others are in the log", o.text("SELECT string_agg(DISTINCT u.name || ' ' || array_to_string(l.fields, ',') || ' ' || array_length(l.employees, 1), '; ' ORDER BY u.name || ' ' || array_to_string(l.fields, ',') || ' ' || array_length(l.employees, 1)) FROM log l JOIN users u ON u.id = l.user_id WHERE l.action = 'view' AND l.id > $1::text::bigint", before),
		"Ada Bello reviews 1; Lena Koch reviews 1; Rosa Diaz reviews 1")
	o.jonas.want(404, "GET", "/api/serenehr/1/employees/"+o.other+"/reviews", "")

	// An administrator about themselves: never a note.
	o.exec("UPDATE users SET administrator = true WHERE email = 'ben@example.com'")
	o.moves(o.ben, "2026-06-18", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	finishes(o.lena, paperPath(round, o.ben, "note"))
	finishes(o.rosa, paperPath(round, o.ben, "manager"))
	o.benC.want(404, "GET", bothPath(round, o.ben), "")
	finishes(o.benC, paperPath(round, o.ben, "self"))
	equal(t, "without the note", asJSON(o.benC.want(200, "GET", bothPath(round, o.ben), "").at("notes")), "[]")
	o.benC.want(404, "GET", "/api/serenehr/1/employees/"+o.ben+"/reviews", "")
}

// earlier tells what is in the list of earlier reviews.
func earlier(c *client) string {
	c.site.t.Helper()
	all := []string{}
	for _, one := range c.want(200, "GET", myReviews, "").at("earlier").([]any) {
		one := one.(map[string]any)
		all = append(all, fmt.Sprint(one["round"].(map[string]any)["name"], " ", one["kind"], " ", strings.Fields(one["about"].(map[string]any)["name"].(string))[0], " ", one["state"], " ", one["readable"]))
	}
	return strings.Join(all, "; ")
}

func TestReviewReadingLater(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.reading()
	self, manager, both := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager"), bothPath(round, o.mei)
	finishes(o.rosa, paperPath(round, o.mei, "note"))
	finishes(o.meiC, self)
	finishes(o.lena, manager)
	fills(o.benC, paperPath(round, o.ben, "self"))
	equal(t, "Omar's was set aside", earlier(o.omarC), "Workshop manager Mei begun false")
	equal(t, "nothing earlier while it runs", earlier(o.meiC)+earlier(o.lena), "")
	goes(o.ada, round, "end")
	equal(t, "the person", earlier(o.meiC), "Workshop self Mei done true")
	equal(t, "who wrote it", earlier(o.lena), "Workshop manager Mei done true")
	equal(t, "an earlier manager", earlier(o.rosa), "Workshop note Mei done false")
	equal(t, "a draft that wasn't finished", earlier(o.benC), "Workshop self Ben begun false")
	equal(t, "nobody else", earlier(o.noaC)+earlier(o.ada), "")
	equal(t, "the page is in the menu", fmt.Sprint(o.benC.want(200, "GET", "/api/serenehr/1/access", "").at("reviews"), o.noaC.want(200, "GET", "/api/serenehr/1/access", "").at("reviews")), "true false")

	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.other+`","department":"Workshop"`)
	o.jonas.want(404, "GET", both, "")
	equal(t, "who wrote it reads on", readings(o.lena.want(200, "GET", both, "").body), "mei rosa lena")
	left := func(id, day string) {
		o.exec("INSERT INTO status_rows (employee_id, starts, status_id) SELECT $1::text::bigint, $2::text::date, id FROM list_options WHERE list = 'employmentHistoryStatus' AND ends LIMIT 1", id, day)
	}
	left(o.hr, "2026-06-19")
	o.lena.want(404, "GET", both, "")
	o.lena.want(404, "GET", manager, "")
	equal(t, "the person still can", readings(o.meiC.want(200, "GET", both, "").body), "mei lena")
	left(o.mei, "2026-06-20")
	o.meiC.want(404, "GET", both, "")
	o.ada.want(200, "GET", both, "")
	equal(t, "nothing is left for her", o.meiC.want(200, "GET", myReviews, "").at("earlier") != nil && earlier(o.meiC) == "", true)
}

func TestReviewReadingMissing(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	o.decides(round, o.mei, "Mei", "selfOnly", "")
	got := o.rosa.want(200, "GET", bothPath(round, o.mei), "")
	equal(t, "only a self-review, for today's manager", fmt.Sprint(readings(got.body), got.at("manager"), got.at("managerMissing"), got.at("selfMissing")), "mei<nil>notAsked<nil>")
	equal(t, "she finds it", earlier(o.rosa), "Workshop manager Mei open true")
	finishes(o.lena, paperPath(round, o.ben, "manager"))
	goes(o.ada, round, "end")
	got = o.benC.want(200, "GET", bothPath(round, o.ben), "")
	equal(t, "without a self-review", fmt.Sprint(readings(got.body), got.at("self"), got.at("selfMissing")), "lena<nil>notFinished")
}

func TestReviewReadingMoment(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.reading()
	fills(o.rosa, paperPath(round, o.mei, "note"))
	manager := paperPath(round, o.mei, "manager")
	status, text := o.whileWaiting(o.lena, "GET", manager, "", "LOCK TABLE review_answers IN ACCESS EXCLUSIVE MODE",
		"WITH a AS (UPDATE review_people SET writer_id = $1::text::bigint WHERE chosen) UPDATE review_papers SET done_at = now() WHERE kind = 'note'", o.other)
	equal(t, "what became final after the review was given away", fmt.Sprint(status, strings.Contains(text, "A note by")), "200 false")
	o.lena.want(404, "GET", manager, "")
}
