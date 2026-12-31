package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

const jobsPath = "/api/serenehr/1/jobs"

// jobBody is an opening on-site in Bergen. more has other fields, with a comma in front.
func jobBody(title, lead, more string) string {
	return fmt.Sprintf(`{"title":%q,"lead":%q,"employmentType":"Full-Time","place":"onSite","location":"Bergen","description":"Repair bikes."%s}`, title, lead, more)
}

// addJob writes down an opening and returns its address.
func addJob(c *client, title, lead, more string) string {
	c.site.t.Helper()
	return jobsPath + "/" + c.want(201, "POST", jobsPath, jobBody(title, lead, more)).at("id").(string)
}

// jobTitles are those of the list, sorted by when they were made.
func jobTitles(c *client, query string) string {
	c.site.t.Helper()
	all := []string{}
	for _, one := range c.want(200, "GET", jobsPath+query, "").at("jobs").([]any) {
		all = append(all, one.(map[string]any)["title"].(string))
	}
	return strings.Join(all, ";")
}

func TestJobsManaged(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Recruiting", o.number(o.ada, "lena@example.com"), `"jobs.manage"`, "")
	job := addJob(o.lena, "  Mechanic ", o.mei, `,"department":"workshop","compensation":"$25 an hour","internalCode":"M-1","experience":"Mid-level","team":["`+o.omar+`"]`)
	got := o.lena.want(200, "GET", job, "")
	for name, want := range map[string]any{"title": "Mechanic", "status": "Draft", "department": "Workshop", "location": "Bergen", "place": "onSite", "employmentType": "Full-Time", "experience": "Mid-level",
		"compensation": "$25 an hour", "internalCode": "M-1", "description": "Repair bikes.", "activeOn": "2026-06-15", "onHoldOn": nil, "expired": false, "leadMissing": false} {
		equal(t, name, got.at(name), want)
	}
	equal(t, "lead", asJSON(got.at("lead")), `{"id":"`+o.mei+`","name":"Mei Tanaka"}`)
	equal(t, "team", asJSON(got.at("team")), `[{"id":"`+o.omar+`","name":"Omar Adler"}]`)
	equal(t, "rights", asJSON(got.at("rights")), `{"confirm":true,"edit":true,"manage":true,"pause":true}`)

	o.lena.want(204, "PATCH", job, `{"title":"Bike mechanic","place":"remote","location":"","team":[]}`)
	got = o.lena.want(200, "GET", job, "")
	equal(t, "changed", fmt.Sprintln(got.at("title"), got.at("place"), got.at("location"), got.at("team"), got.at("compensation")), "Bike mechanic remote <nil> [] $25 an hour\n")
	o.lena.want(204, "PATCH", job, `{"status":"Open"}`)
	equal(t, "opened", o.lena.want(200, "GET", job, "").at("status"), "Open")
	addJob(o.ada, "Clerk", o.mei, `,"status":"Open"`)
	equal(t, "newest first", jobTitles(o.lena, ""), "Clerk;Bike mechanic")

	o.lena.want(204, "DELETE", job, "")
	equal(t, "deleted", jobTitles(o.lena, ""), "Clerk")
	equal(t, "kept", jobTitles(o.lena, "?status=Deleted"), "Bike mechanic")
	equal(t, "counts", asJSON(o.lena.want(200, "GET", jobsPath, "").at("counts")), `{"Canceled":0,"Deleted":1,"Draft":0,"Filled":0,"On Hold":0,"Open":1}`)
	o.lena.want(409, "PATCH", job, `{"title":"X"}`)
	o.lena.want(409, "POST", job+"/still-hiring", "")
	o.lena.want(204, "POST", job+"/restore", "")
	equal(t, "back as it was", o.lena.want(200, "GET", job, "").at("status"), "Open")
	equal(t, "one status", jobTitles(o.lena, "?status=Open"), "Clerk;Bike mechanic")
	o.lena.want(400, "GET", jobsPath+"?status=New", "")

	o.exec("INSERT INTO job_openings (title, employment_type, place, active_on, lead_id) SELECT 'More', 'x', 1, '2026-06-15', $1::text::bigint FROM generate_series(1, 60)", o.mei)
	first := o.lena.want(200, "GET", jobsPath, "")
	equal(t, "a page", len(first.at("jobs").([]any)), 50)
	equal(t, "more", first.at("hasMore"), true)
	equal(t, "the rest", len(o.lena.want(200, "GET", jobsPath+"?page=2", "").at("jobs").([]any)), 12)

	o.ada.want(200, "POST", people+"/"+o.ben+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	for what, body := range map[string]string{
		"nothing": `{}`, "blank": jobBody(" ", o.mei, ""), "long": jobBody(strings.Repeat("é", 201), o.mei, ""),
		"no place":       `{"title":"X","lead":"` + o.mei + `","employmentType":"x","place":"onSite"}`,
		"hybrid nowhere": `{"title":"X","lead":"` + o.mei + `","employmentType":"x","place":"hybrid","location":""}`,
		"remote in town": `{"title":"X","lead":"` + o.mei + `","employmentType":"x","place":"remote","location":"Bergen"}`,
		"unknown town":   `{"title":"X","lead":"` + o.mei + `","employmentType":"x","place":"onSite","location":"Oslo"}`,
		"open, no text":  `{"title":"X","lead":"` + o.mei + `","employmentType":"x","place":"remote","status":"Open"}`,
		"no such unit":   jobBody("X", o.mei, `,"department":"Sales"`), "no lead": jobBody("X", "", ""), "a lead who left": jobBody("X", o.ben, ""), "nobody": jobBody("X", "99999", ""),
		"status": jobBody("X", o.mei, `,"status":"Filled"`), "experience": jobBody("X", o.mei, `,"experience":"Wizard"`),
		"51 people": jobBody("X", o.mei, `,"team":[`+strings.TrimSuffix(strings.Repeat(`"`+o.omar+`",`, 51), ",")+`]`), "a colleague who left": jobBody("X", o.mei, `,"team":["`+o.ben+`"]`),
	} {
		t.Log(what)
		o.lena.want(400, "POST", jobsPath, body)
	}
	o.lena.want(400, "PATCH", job, `{"place":"hybrid"}`)
	o.lena.want(404, "GET", jobsPath+"/99999", "")
	o.lena.want(404, "GET", jobsPath+"/x", "")
}

func TestJobsTeam(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","team":["`+o.omar+`"]`)
	other := addJob(o.ada, "Clerk", o.other, `,"status":"Open"`)

	equal(t, "lead", jobTitles(o.meiC, ""), "Mechanic")
	equal(t, "team", jobTitles(o.omarC, ""), "Mechanic")
	equal(t, "lead of another", jobTitles(o.jonas, ""), "Clerk")
	equal(t, "lead may", asJSON(o.meiC.want(200, "GET", job, "").at("rights")), `{"confirm":true,"edit":true,"manage":false,"pause":true}`)
	equal(t, "team may", asJSON(o.omarC.want(200, "GET", job, "").at("rights")), `{"confirm":true,"edit":false,"manage":false,"pause":false}`)
	equal(t, "lead can't create", o.meiC.want(200, "GET", jobsPath, "").at("canCreate"), false)

	// Rosa leads Mei, but isn't on the team. Noa is only an employee.
	for _, c := range []*client{o.rosa, o.noaC, o.jonas} {
		c.want(404, "GET", job, "")
		c.want(404, "PATCH", job, `{"title":"X"}`)
		c.want(404, "DELETE", job, "")
		c.want(404, "POST", job+"/still-hiring", "")
		c.want(404, "POST", job+"/restore", "")
	}
	hidden := o.noaC.want(200, "GET", jobsPath, "")
	equal(t, "nothing", asJSON(hidden.at("jobs"))+asJSON(hidden.at("counts")), `[]{"Canceled":0,"Deleted":0,"Draft":0,"Filled":0,"On Hold":0,"Open":0}`)
	for _, c := range []*client{o.meiC, o.omarC, o.noaC} {
		c.want(403, "POST", jobsPath, jobBody("X", o.mei, ""))
		c.want(403, "GET", "/api/serenehr/1/careers-settings", "")
		c.want(403, "PUT", "/api/serenehr/1/careers-settings", `{"on":true,"name":"X","email":""}`)
	}

	o.omarC.want(204, "POST", job+"/still-hiring", "")
	o.omarC.want(403, "PATCH", job, `{"title":"X"}`)
	o.omarC.want(403, "PATCH", job, `{"status":"On Hold"}`)
	o.meiC.want(204, "PATCH", job, `{"title":"Bike mechanic","compensation":"$26"}`)
	for _, body := range []string{`{"team":[]}`, `{"lead":"` + o.omar + `"}`, `{"status":"Canceled"}`, `{"status":"Draft"}`} {
		o.meiC.want(403, "PATCH", job, body)
	}
	o.meiC.want(403, "DELETE", job, "")
	o.meiC.want(204, "PATCH", job, `{"status":"On Hold"}`)
	o.meiC.want(403, "PATCH", job, `{"status":"Open"}`)
	o.meiC.want(409, "POST", job+"/still-hiring", "")
	o.meiC.want(204, "PATCH", job, `{"status":"Filled"}`)

	o.ada.want(204, "PATCH", job, `{"status":"Open"}`)
	o.ada.want(204, "DELETE", job, "")
	o.meiC.want(404, "GET", job, "")
	equal(t, "no deleted ones", jobTitles(o.meiC, "?status=Deleted"), "")
	o.ada.want(204, "POST", job+"/restore", "")

	// The lead leaves: the opening stays, and those who manage it are told.
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	equal(t, "left", jobTitles(o.meiC, ""), "")
	o.meiC.want(404, "GET", job, "")
	got := o.ada.want(200, "GET", job, "")
	equal(t, "still open without a lead", fmt.Sprintln(got.at("status"), got.at("leadMissing")), "Open true\n")
	o.ada.want(204, "PATCH", job, `{"title":"Mechanic"}`)
	equal(t, "the other has one", o.ada.want(200, "GET", other, "").at("leadMissing"), false)
}

func TestJobsGetOld(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open"`)
	paused := addJob(o.ada, "Clerk", o.mei, `,"status":"Open"`)
	o.ada.want(204, "PATCH", paused, `{"status":"On Hold"}`)
	after := func(days int) string {
		t.Helper()
		o.now.set(t, time.Date(2026, 6, 15+days, 12, 0, 0, 0, time.UTC).Format(time.RFC3339))
		got := o.meiC.want(200, "GET", job, "")
		return fmt.Sprint(got.at("status"), " ", got.at("onHoldOn"), " ", got.at("expired"))
	}
	equal(t, "day 46", after(46), "Open <nil> false")
	equal(t, "day 47", after(47), "Open 2026-08-15 false")
	equal(t, "day 60", after(60), "Open 2026-08-15 false")
	equal(t, "day 61", after(61), "On Hold <nil> true")
	equal(t, "in the list", jobTitles(o.meiC, "?status=On+Hold"), "Clerk;Mechanic")
	equal(t, "no longer open", jobTitles(o.meiC, "?status=Open"), "")
	equal(t, "counted", o.meiC.want(200, "GET", jobsPath, "").at("counts", "On Hold"), 2.0)

	o.meiC.want(204, "PATCH", job, `{"title":"Bike mechanic"}`)
	equal(t, "a change doesn't publish it", after(61), "On Hold <nil> true")
	o.meiC.want(409, "POST", paused+"/still-hiring", "")
	o.meiC.want(204, "POST", job+"/still-hiring", "")
	equal(t, "still hiring", after(61), "Open <nil> false")
	after(61 + 50)
	o.meiC.want(204, "PATCH", job, `{"title":"Mechanic"}`)
	equal(t, "a change while open counts", after(61+50+60), "Open 2026-12-04 false")
	equal(t, "until then", after(61+50+61), "On Hold <nil> true")
	o.ada.want(204, "PATCH", job, `{"status":"Open"}`)
	equal(t, "opened again", after(61+50+61), "Open <nil> false")
}

// The day ends at midnight where the company is.
func TestJobsGetOldAtMidnight(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	s := newSiteOf(t, &company.Company{Zone: zone, Now: func() time.Time { return *now.at.Load() }})
	ada := s.signIn("ada@example.com")
	job := jobsPath + "/" + ada.want(201, "POST", jobsPath, `{"title":"X","lead":"`+s.hire(ada, "Mei", "Tanaka", "")+`","employmentType":"x","place":"remote","status":"Open","description":"x"}`).at("id").(string)
	now.set(t, "2026-08-15T06:59:00Z")
	equal(t, "still the 14th there", ada.want(200, "GET", job, "").at("status"), "Open")
	now.set(t, "2026-08-15T07:01:00Z")
	equal(t, "the 15th", ada.want(200, "GET", job, "").at("status"), "On Hold")
}

func TestCareersSettings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	const path = "/api/serenehr/1/careers-settings"
	equal(t, "at first", asJSON(ada.want(200, "GET", path, "").body), `{"email":"","name":"","on":false}`)
	ada.want(400, "PUT", path, `{"on":true,"name":" ","email":""}`)
	ada.want(400, "PUT", path, `{"on":false,"name":"","email":"jobs"}`)
	ada.want(204, "PUT", path, `{"on":true,"name":" Fjord Bikes ","email":"jobs@example.com"}`)
	equal(t, "set", asJSON(ada.want(200, "GET", path, "").body), `{"email":"jobs@example.com","name":"Fjord Bikes","on":true}`)
}
