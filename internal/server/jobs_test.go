package server

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"slices"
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

const hiringAPI = "/api/v1/applicant_tracking"

// form sends fields as a form. Without its kind it is what BambooHR's PHP library sends.
func (c *client) form(status int, path string, named bool, fields ...string) reply {
	t := c.site.t
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		if err := w.WriteField(fields[i], fields[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	was := c.header
	defer func() { c.header = was }()
	c.header = was.Clone()
	if named {
		c.header.Set("Content-Type", w.FormDataContentType())
	}
	return c.want(status, "POST", path, body.String())
}

func TestJobsCompatible(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.role(o.ada, "Recruiting", o.number(o.ada, "lena@example.com"), `"jobs.manage"`, "")
	o.ada.want(200, "POST", people+"/"+o.ben+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	o.ada.want(200, "PUT", "/api/v1/meta/lists/location", `{"options":[{"value":"Oslo","archived":"yes"}]}`)

	leads := asJSON(o.lena.want(200, "GET", hiringAPI+"/hiring_leads", "").body)
	equal(t, "a lead", strings.Contains(leads, `{"employeeId":`+o.mei+`,"preferredFullName":"Mei Tanaka"}`), true)
	equal(t, "who left", strings.Contains(leads, "Ben"), false)
	towns := o.lena.want(200, "GET", hiringAPI+"/locations", "")
	equal(t, "locations", len(towns.body.([]any)), 2)
	equal(t, "by name", fmt.Sprintln(towns.at(0, "name"), towns.at(1, "name"), towns.at(0, "city"), towns.at(0, "state", "id")), "Bergen Porto <nil> <nil>\n")
	bergen := towns.at(0, "id").(string)

	create := hiringAPI + "/job_opening"
	base := []string{"postingTitle", "Mechanic", "jobStatus", "Open", "hiringLead", o.mei, "employmentType", "Full-Time", "jobDescription", "<p>Repair <b>bikes</b></p><script>alert(1)</script>"}
	with := func(more ...string) []string { return append(slices.Clone(base), more...) }
	made := o.lena.form(200, create, true, with("department", "Workshop", "jobLocation", bergen, "compensation", "$25", "minimumExperience", "Senior Manager/Supervisor'", "internalJobCode", "M-1",
		"applicationQuestionResume", "Required", "applicationQuestionCollege", "false")...)
	equal(t, "result", made.at("result"), "success")
	id := made.at("jobOpeningId").(string)
	got := o.lena.want(200, "GET", jobsPath+"/"+id, "")
	equal(t, "kept", fmt.Sprintln(got.at("place"), got.at("location"), got.at("experience"), got.at("internalCode"), got.at("description")), "onSite Bergen Senior Manager/Supervisor M-1 Repair bikes\n")
	var questions string
	if err := o.db.QueryRow(t.Context(), "SELECT questions::text FROM job_openings WHERE id::text = $1", id).Scan(&questions); err != nil {
		t.Fatal(err)
	}
	equal(t, "questions", questions, `{"resume": "Required"}`)
	o.lena.form(422, create, true, with("postingTitle", "Twice")...)
	var upload bytes.Buffer
	parts := multipart.NewWriter(&upload)
	for i := 0; i < len(base); i += 2 {
		_ = parts.WriteField(base[i], base[i+1])
	}
	_, _ = parts.CreateFormFile("logo", "logo.png")
	_ = parts.Close()
	was := o.lena.header
	o.lena.header = was.Clone()
	o.lena.header.Set("Content-Type", parts.FormDataContentType())
	o.lena.want(422, "POST", create, upload.String())
	o.lena.header = was
	remote := o.lena.form(200, create, false, base...).at("jobOpeningId").(string)
	equal(t, "remote without a place", o.lena.want(200, "GET", jobsPath+"/"+remote, "").at("place"), "remote")
	hybrid := o.lena.form(200, create, true, with("jobLocation", bergen, "locationType", "2")...).at("jobOpeningId").(string)
	equal(t, "hybrid", o.lena.want(200, "GET", jobsPath+"/"+hybrid, "").at("place"), "hybrid")

	for what, fields := range map[string][]string{
		"nothing": {}, "no lead": {"postingTitle", "X", "jobStatus", "Open", "employmentType", "x", "jobDescription", "x"}, "no description": {"postingTitle", "X", "jobStatus", "Draft", "hiringLead", o.mei, "employmentType", "x"},
		"a lead who left": append(slices.Clone(base[:4]), "hiringLead", o.ben, "employmentType", "x", "jobDescription", "x"), "status": append([]string{"jobStatus", "New"}, append(slices.Clone(base[:2]), base[4:]...)...),
		"town": with("jobLocation", "99999"), "remote in town": with("jobLocation", bergen, "locationType", "1"), "on-site nowhere": with("locationType", "0"), "kind of place": with("locationType", "3"),
		"department": with("department", "Sales"), "experience": with("minimumExperience", "Wizard"), "question": with("applicationQuestionResume", "maybe"), "unknown": with("salary", "1"),
	} {
		t.Log(what)
		o.lena.form(422, create, true, fields...)
	}
	o.lena.want(400, "POST", create, `{"postingTitle":"X"}`)

	list := hiringAPI + "/jobs"
	labels := func(query string) string {
		t.Helper()
		all := []string{}
		for _, one := range o.lena.want(200, "GET", list+query, "").body.([]any) {
			all = append(all, fmt.Sprint(one.(map[string]any)["id"]))
		}
		return strings.Join(all, " ")
	}
	one := reply{t, o.lena.want(200, "GET", list+"?statusGroups=Open", "").at(2)}
	equal(t, "summary", asJSON(map[string]any{"id": one.at("id"), "title": one.at("title"), "location": one.at("location"), "status": one.at("status"), "counts": []any{one.at("newApplicantsCount"), one.at("activeApplicantsCount"), one.at("totalApplicantsCount")}, "url": one.at("postingUrl")}),
		`{"counts":[0,0,0],"id":`+id+`,"location":{"address":{},"id":`+bergen+`,"label":"Bergen"},"status":{"id":2,"label":"Open"},"title":{"id":null,"label":"Mechanic"},"url":null}`)
	equal(t, "department", one.at("department", "label"), "Workshop")
	equal(t, "lead", fmt.Sprintln(one.at("hiringLead", "employeeId"), one.at("hiringLead", "firstName"), one.at("hiringLead", "lastName"), one.at("hiringLead", "avatar"), one.at("hiringLead", "jobTitle")), o.mei+" Mei Tanaka <nil> <nil>\n")
	equal(t, "posted", strings.HasSuffix(one.at("postedDate").(string), "Z"), true)
	equal(t, "remote has no location", o.lena.want(200, "GET", list, "").at(1, "location"), nil)
	o.ada.want(204, "PUT", "/api/serenehr/1/careers-settings", `{"on":true,"name":"Fjord Bikes","email":""}`)
	equal(t, "public", o.lena.want(200, "GET", list, "").at(2, "postingUrl"), "http://"+strings.TrimPrefix(o.url, "http://")+"/careers/"+id)

	drafted := strings.TrimPrefix(addJob(o.lena, "Assistant", o.other, ""), jobsPath+"/")
	o.lena.want(204, "PATCH", jobsPath+"/"+hybrid, `{"status":"Filled"}`)
	o.lena.want(204, "DELETE", jobsPath+"/"+remote, "")
	equal(t, "a draft wasn't posted", o.lena.want(200, "GET", list, "").at(0).(map[string]any)["postedDate"], nil)
	for query, want := range map[string]string{
		"": drafted + " " + hybrid + " " + id, "?statusGroups=ALL": drafted + " " + hybrid + " " + id, "?statusGroups=DRAFT_AND_OPEN": drafted + " " + id, "?statusGroups=Filled,Deleted": hybrid + " " + remote,
		"?status_ids=4,2": hybrid + " " + id, "?status_ids=4,2&statusGroups=Open": id, "?status_ids=1&statusGroups=Open": "",
		"?sortBy=title": drafted + " " + hybrid + " " + id, "?sortBy=title&sortOrder=DESC": hybrid + " " + id + " " + drafted, "?sortBy=created&sortOrder=ASC": id + " " + hybrid + " " + drafted,
		"?sortBy=lead": drafted + " " + hybrid + " " + id, "?sortBy=status": drafted + " " + id + " " + hybrid, "?sortBy=count&sortOrder=DESC": drafted + " " + hybrid + " " + id,
	} {
		equal(t, query, labels(query), want)
	}
	for _, query := range []string{"?statusGroups=New", "?status_ids=x", "?sortBy=pay", "?sortOrder=up"} {
		o.lena.want(400, "GET", list+query, "")
	}
	o.now.set(t, "2026-09-01T12:00:00Z")
	old := reply{t, o.lena.want(200, "GET", list+"?statusGroups=On+Hold", "").at(0)}
	equal(t, "an old one", fmt.Sprintln(old.at("id"), old.at("postingUrl")), id+" <nil>\n")

	for _, c := range []*client{o.meiC, o.noaC} {
		for _, path := range []string{"/hiring_leads", "/locations", "/jobs"} {
			c.want(403, "GET", hiringAPI+path, "")
		}
		c.form(403, create, true, base...)
	}
}

func TestJobsLog(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	var last int64
	if err := o.db.QueryRow(t.Context(), "SELECT max(id) FROM log").Scan(&last); err != nil {
		t.Fatal(err)
	}
	// since are the entries that something made.
	since := func(do func()) string {
		t.Helper()
		do()
		all := []string{}
		for _, one := range o.ada.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
			one := one.(map[string]any)
			id := int64(one["id"].(float64))
			if id <= last {
				break
			}
			line := fmt.Sprint(one["by"], " ", one["action"], " ", one["subject"], " ", asJSON(one["label"]), " ", asJSON(one["fields"]))
			if people := one["people"].([]any); len(people) > 0 {
				line += " " + people[0].(map[string]any)["name"].(string)
			}
			all = append(all, line)
		}
		if err := o.db.QueryRow(t.Context(), "SELECT max(id) FROM log").Scan(&last); err != nil {
			t.Fatal(err)
		}
		slices.Reverse(all)
		return strings.Join(all, "\n")
	}
	var job string
	equal(t, "made", since(func() {
		job = addJob(o.ada, "Mechanic", o.mei, `,"compensation":"Hush pay","team":["`+o.omar+`"]`)
		o.ada.want(204, "PATCH", job, `{"description":"Hush words"}`)
	}), `Ada Bello add job "Mechanic" ["lastActive","pay","goalText","employmentType","lead","location","place","state","goalTitle"]
Ada Bello add jobTeam "" ["jobTeam"] Omar Adler
Ada Bello change job "Mechanic" ["goalText"]`)
	equal(t, "published", since(func() { o.ada.want(204, "PATCH", job, `{"status":"Open"}`) }), `Ada Bello change job "Mechanic" ["state"]`)
	o.now.set(t, "2026-06-20T12:00:00Z")
	equal(t, "still hiring", since(func() { o.omarC.want(204, "POST", job+"/still-hiring", "") }), `Omar change job "Mechanic" ["lastActive"]`)
	equal(t, "team", since(func() { o.ada.want(204, "PATCH", job, `{"team":["`+o.ben+`","`+o.omar+`"]}`) }), `Ada Bello add jobTeam "" ["jobTeam"] Ben Adler`)
	equal(t, "deleted", since(func() { o.ada.want(204, "DELETE", job, "") }), `Ada Bello change job "Mechanic" ["deleted"]`)
	equal(t, "settings", since(func() { o.ada.want(204, "PUT", careersSettings, careersOn) }), `Ada Bello change settings "" ["careers","careersEmail","companyName"]`)
	o.now.set(t, "2026-12-20T12:00:00Z")
	equal(t, "nobody did anything", since(func() {
		o.ada.want(204, "POST", job+"/restore", "")
		o.meiC.want(200, "GET", job, "")
		o.visit("/careers", "")
	}), `Ada Bello change job "Mechanic" ["deleted"]`)
	var told int
	if err := o.db.QueryRow(t.Context(), "SELECT count(*) FROM log l WHERE l::text ILIKE '%hush%'").Scan(&told); err != nil {
		t.Fatal(err)
	}
	equal(t, "texts in the log", told, 0)
}

// What the page about hiring needs besides the openings.
func TestJobsForThePage(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.ada.want(200, "PUT", "/api/v1/meta/lists/location", `{"options":[{"value":"Oslo","archived":"yes"}]}`)
	menu := func(c *client) any {
		t.Helper()
		return c.want(200, "GET", "/api/serenehr/1/access", "").at("jobs")
	}
	equal(t, "administrator", menu(o.ada), true)
	equal(t, "before", menu(o.meiC), false)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","team":["`+o.omar+`"]`)
	equal(t, "lead", menu(o.meiC), true)
	equal(t, "team", menu(o.omarC), true)
	equal(t, "nobody", menu(o.noaC), false)

	const options = jobsPath + "/options"
	for _, c := range []*client{o.ada, o.meiC} {
		equal(t, "options", asJSON(c.want(200, "GET", options, "").body), `{"departments":["Shop","Workshop"],"locations":["Bergen","Porto"]}`)
	}
	o.noaC.want(403, "GET", options, "")

	found := func(query string) string {
		return asJSON(o.ada.want(200, "GET", jobsPath+"/people"+query, "").at("people"))
	}
	equal(t, "found", found("?search=+mei+t"), `[{"id":"`+o.mei+`","name":"Mei Tanaka"}]`)
	equal(t, "nobody", found("?search=zzz"), `[]`)
	o.meiC.want(403, "GET", jobsPath+"/people", "")
	o.exec("INSERT INTO employees (first_name, last_name) SELECT 'Kim', 'Berg' FROM generate_series(1, 30)")
	many := o.ada.want(200, "GET", jobsPath+"/people?search=kim", "")
	equal(t, "at most", fmt.Sprintln(len(many.at("people").([]any)), many.at("more")), "20 true\n")

	o.meiC.want(204, "PATCH", job, `{"description":"You\n\n- ride\n- repair"}`)
	got := o.omarC.want(200, "GET", job, "")
	equal(t, "as the public reads it", asJSON(got.at("blocks")), `[{"text":"You"},{"list":["ride","repair"]}]`)
	equal(t, "not public yet", got.at("publicPath"), nil)
	const preview = `{"description":"You\n\n- ride"}`
	equal(t, "preview", asJSON(o.meiC.want(200, "POST", jobsPath+"/preview", preview).body), `{"blocks":[{"text":"You"},{"list":["ride"]}]}`)
	o.noaC.want(403, "POST", jobsPath+"/preview", preview)
	o.ada.want(204, "PUT", careersSettings, careersOn)
	equal(t, "public", o.omarC.want(200, "GET", job, "").at("publicPath"), careersPath(job))
	o.now.set(t, "2026-12-01T12:00:00Z")
	equal(t, "too old", o.omarC.want(200, "GET", job, "").at("publicPath"), nil)

	o.ada.want(204, "DELETE", job, "")
	equal(t, "deleted", menu(o.meiC), false)
	o.ada.want(204, "POST", job+"/restore", "")
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	equal(t, "who left", menu(o.meiC), false)
	o.meiC.want(403, "GET", options, "")
}

// An opening that went on hold by itself can be put on hold on purpose. Then nobody on the
// team opens it again.
func TestJobsHoldExpired(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","team":["`+o.omar+`"]`)
	o.now.set(t, "2026-12-01T12:00:00Z")
	equal(t, "by itself", o.meiC.want(200, "GET", job, "").at("expired"), true)
	o.meiC.want(204, "PATCH", job, `{"status":"On Hold"}`)
	equal(t, "on purpose", o.meiC.want(200, "GET", job, "").at("expired"), false)
	o.omarC.want(409, "POST", job+"/still-hiring", "")
}

func TestJobsChangedMeanwhile(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","description":"x"`)
	read := func() string { return asJSON(o.ada.want(200, "GET", job, "").at("changedAt")) }
	first := read()
	o.meiC.want(204, "POST", job+"/still-hiring", "")
	o.ada.want(204, "PATCH", job, `{"team":["`+o.omar+`"],"changedAt":`+first+`}`)
	o.ada.want(409, "PATCH", job, `{"team":["`+o.ben+`"],"changedAt":`+first+`}`)
	equal(t, "team", o.ada.want(200, "GET", job, "").at("team", 0, "id"), o.omar)
	o.meiC.want(204, "PATCH", job, `{"title":"Bike mechanic","changedAt":`+read()+`}`)
	o.ada.want(204, "PATCH", job, `{"title":"Mechanic"}`)
	o.ada.want(400, "PATCH", job, `{"title":"Mechanic","changedAt":"yesterday"}`)
}

func TestJobsLeadWhoLeft(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"team":["`+o.omar+`"]`)
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	o.ada.want(400, "PATCH", job, `{"lead":"`+o.omar+`"}`)
	o.ada.want(204, "PATCH", job, `{"team":["`+o.omar+`","`+o.ben+`"]}`)
}

func TestJobsNotStarted(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","team":["`+o.omar+`"]`)
	o.omarC.want(200, "GET", job, "")
	o.ada.want(200, "POST", people+"/"+o.omar, `{"hireDate":"2027-01-01"}`)
	o.omarC.want(404, "GET", job, "")
	o.omarC.want(404, "POST", job+"/still-hiring", "")
	o.omarC.want(403, "GET", jobsPath+"/options", "")
	equal(t, "list", jobTitles(o.omarC, ""), "")
	equal(t, "menu", o.omarC.want(200, "GET", "/api/serenehr/1/access", "").at("jobs"), false)
}
