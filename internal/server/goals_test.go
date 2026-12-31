package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func goalsPath(employee string) string {
	return "/api/v1/performance/employees/" + employee + "/goals"
}

// goalBody is a goal for BambooHR's operations. more has other fields, with a comma in front.
func goalBody(title, owner, more string) string {
	return fmt.Sprintf(`{"title":%q,"dueDate":"2026-12-31","sharedWithEmployeeIds":[%s]%s}`, title, owner, more)
}

// setGoal sets a goal and returns its id.
func setGoal(c *client, employee, title, more string) string {
	c.site.t.Helper()
	return c.want(201, "POST", goalsPath(employee), goalBody(title, employee, more)).at("goal", "id").(string)
}

// titles are those of a list, in its order.
func titles(r reply) string {
	r.t.Helper()
	all := []string{}
	for _, one := range r.at("goals").([]any) {
		all = append(all, one.(map[string]any)["title"].(string))
	}
	return strings.Join(all, ";")
}

const threeSteps = `,"milestones":[{"title":"Choose a course"},{"title":"Take it"},{"title":"Pass"}]`

func TestGoalsSetAndListed(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	mei := goalsPath(o.mei)

	got := o.meiC.want(201, "POST", mei, goalBody("  Repair e-bikes ", o.mei, `,"description":"All makes","percentComplete":20`))

	for name, want := range map[string]any{"title": "Repair e-bikes", "description": "All makes", "percentComplete": 20.0, "alignsWithOptionId": nil, "dueDate": "2026-12-31", "completionDate": nil, "status": "in_progress", "milestones": nil} {
		equal(t, name, got.at("goal", name), want)
	}
	equal(t, "shared with", asJSON(got.at("goal", "sharedWithEmployeeIds")), "["+o.mei+"]")
	equal(t, "progress by hand", asJSON(got.at("goal", "actions")), `{"canEditGoalMilestoneProgressBar":false,"canEditGoalProgressBar":true}`)

	// Their manager, with milestones.
	got = o.rosa.want(201, "POST", mei, goalBody("First aid", o.mei, threeSteps+`,"percentComplete":80`))
	equal(t, "derived", got.at("goal", "percentComplete"), 0.0)
	equal(t, "steps", len(got.at("goal", "milestones").([]any)), 3)
	equal(t, "step", got.at("goal", "milestones", 0, "title"), "Choose a course")
	equal(t, "its goal", fmt.Sprint(got.at("goal", "milestones", 0, "employeeGoalId")), got.at("goal", "id"))
	equal(t, "not done", got.at("goal", "milestones", 0, "completedDateTime"), nil)
	equal(t, "progress by step", asJSON(got.at("goal", "actions")), `{"canEditGoalMilestoneProgressBar":true,"canEditGoalProgressBar":false}`)

	got = o.ada.want(201, "POST", mei, goalBody("Welcome Noa", o.mei, `,"percentComplete":100,"completionDate":"2026-06-01","milestones":null`))
	equal(t, "completed", got.at("goal", "status"), "completed")
	equal(t, "completed on", got.at("goal", "completionDate"), "2026-06-01T00:00:00Z")
	equal(t, "without a day", o.ada.want(201, "POST", goalsPath(o.other), goalBody("Now", o.other, `,"percentComplete":100`)).at("goal", "completionDate"), "2026-06-15T00:00:00Z")

	o.exec("UPDATE goals SET closed_at = now() WHERE title = 'First aid'")
	equal(t, "without closed ones", titles(o.meiC.want(200, "GET", mei, "")), "Repair e-bikes;Welcome Noa")
	equal(t, "0 is oneself", titles(o.meiC.want(200, "GET", goalsPath("0"), "")), "Repair e-bikes;Welcome Noa")
	for filter, want := range map[string]string{"status-inProgress": "Repair e-bikes", "status-completed": "Welcome Noa", "status-closed": "First aid", "status-all": "Repair e-bikes;First aid;Welcome Noa"} {
		equal(t, filter, titles(o.rosa.want(200, "GET", mei+"?filter="+filter, "")), want)
	}
	o.meiC.want(400, "GET", mei+"?filter=open", "")

	filters := o.meiC.want(200, "GET", "/api/v1_2/performance/employees/"+o.mei+"/goals/filters", "")
	for i, want := range []string{
		`{"actions":{"canCloseGoal":true,"canEditGoal":true,"canEditGoalProgressBar":true,"canReopenGoal":false,"canShareGoal":true},"count":1,"id":"status-inProgress","name":"In progress"}`,
		`{"actions":{"canCloseGoal":true,"canEditGoal":true,"canEditGoalProgressBar":true,"canReopenGoal":false,"canShareGoal":true},"count":1,"id":"status-completed","name":"Completed"}`,
		`{"actions":{"canCloseGoal":false,"canEditGoal":false,"canEditGoalProgressBar":false,"canReopenGoal":true,"canShareGoal":false},"count":1,"id":"status-closed","name":"Closed"}`,
	} {
		equal(t, "filter", asJSON(filters.at("filters", i)), want)
	}
	o.exec("INSERT INTO goals (employee_id, title, due) SELECT $1::text::bigint, 'More', '2026-12-31' FROM generate_series(1, 60)", o.mei)
	equal(t, "at most", len(o.meiC.want(200, "GET", mei, "").at("goals").([]any)), 50)

	for what, body := range map[string]string{
		"nothing": `{}`, "blank": goalBody(" ", o.mei, ""), "long": goalBody(strings.Repeat("é", 1025), o.mei, ""),
		"no step": goalBody("X", o.mei, `,"milestones":[]`), "blank step": goalBody("X", o.mei, `,"milestones":[{"title":" "}]`),
		"long step":  goalBody("X", o.mei, `,"milestones":[{"title":"`+strings.Repeat("x", 101)+`"}]`),
		"many steps": goalBody("X", o.mei, `,"milestones":[`+strings.Repeat(`{"title":"x"},`, 10)+`{"title":"x"}]`),
		"early day":  goalBody("X", o.mei, `,"percentComplete":50,"completionDate":"2026-06-01"`),
		"later day":  goalBody("X", o.mei, `,"percentComplete":100,"completionDate":"2026-06-16"`),
		"percent":    goalBody("X", o.mei, `,"percentComplete":101`), "without the owner": goalBody("X", o.other, ""),
		"no such day": `{"title":"X","dueDate":"2026-02-30","sharedWithEmployeeIds":[` + o.mei + `]}`, "unknown": goalBody("X", o.mei, `,"weight":3`),
	} {
		t.Log(what)
		o.ada.want(400, "POST", mei, body)
	}
}

func TestGoalsHidden(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	setGoal(o.meiC, o.mei, "Repair e-bikes", "")
	may := func(c *client, employee string) any {
		t.Helper()
		return c.want(200, "GET", goalsPath(employee)+"/canCreateGoals", "").at("canCreateGoals")
	}
	equal(t, "oneself", may(o.meiC, o.mei), true)
	equal(t, "the manager", may(o.rosa, o.mei), true)
	equal(t, "someone further below", may(o.rosa, o.noa), true)
	equal(t, "an administrator", may(o.ada, o.mei), true)

	// Jonas is a colleague, Ben is in the same department, Noa reports to Mei, and Omar has the
	// same manager.
	for _, c := range []*client{o.jonas, o.benC, o.noaC, o.omarC, o.lena} {
		for _, path := range []string{goalsPath(o.mei), goalsPath(o.mei) + "/canCreateGoals", "/api/v1_2/performance/employees/" + o.mei + "/goals/filters"} {
			c.want(403, "GET", path, "")
		}
		c.want(403, "POST", goalsPath(o.mei), goalBody("X", o.mei, ""))
	}
	o.ada.want(404, "GET", goalsPath("99999"), "")
	o.jonas.want(403, "GET", goalsPath("99999"), "")
	o.ada.want(404, "GET", goalsPath("0"), "")

	// A role that only shows goals.
	o.role(o.ada, "Goals", o.number(o.ada, "jonas@example.com"), "", `{"scope":"everyone","field":"goals","level":"view"}`)
	equal(t, "only sees", may(o.jonas, o.mei), false)
	equal(t, "sees", titles(o.jonas.want(200, "GET", goalsPath(o.mei), "")), "Repair e-bikes")
	equal(t, "no progress", o.jonas.want(200, "GET", goalsPath(o.mei), "").at("goals", 0, "actions", "canEditGoalProgressBar"), false)
	o.jonas.want(403, "POST", goalsPath(o.mei), goalBody("X", o.mei, ""))

	// Who left sees their own and changes nothing. Their manager lost sight of nobody else.
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	equal(t, "afterwards", titles(o.meiC.want(200, "GET", goalsPath(o.mei), "")), "Repair e-bikes")
	equal(t, "no more goals", may(o.meiC, o.mei), false)
	o.meiC.want(403, "POST", goalsPath(o.mei), goalBody("X", o.mei, ""))
	o.meiC.want(403, "GET", goalsPath(o.noa), "")
}

// goalPath is one goal, or something of it with more.
func goalPath(employee, goal, more string) string { return goalsPath(employee) + "/" + goal + more }

func changePath(employee, goal string) string {
	return "/api/v1_1/performance/employees/" + employee + "/goals/" + goal
}

// step is the id of a milestone, by its place.
func step(r reply, i int) string {
	r.t.Helper()
	return fmt.Sprint(int64(r.at("goal", "milestones", i, "id").(float64)))
}

// how tells the progress of a goal in an answer.
func how(r reply) string {
	r.t.Helper()
	return fmt.Sprint(r.at("goal", "percentComplete"), " ", r.at("goal", "status"), " ", r.at("goal", "completionDate"))
}

func TestGoalProgress(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := setGoal(o.rosa, o.mei, "Repair e-bikes", "")
	path := goalPath(o.mei, id, "/progress")
	equal(t, "half", how(o.meiC.want(200, "PUT", path, `{"percentComplete":50}`)), "50 in_progress <nil>")
	equal(t, "all", how(o.meiC.want(200, "PUT", path, `{"percentComplete":100,"completionDate":"2026-06-10"}`)), "100 completed 2026-06-10T00:00:00Z")
	for _, body := range []string{`{}`, `{"percentComplete":100}`, `{"percentComplete":99,"completionDate":"2026-06-10"}`, `{"percentComplete":-1}`, `{"percentComplete":100,"completionDate":"2026-06-16"}`} {
		o.meiC.want(400, "PUT", path, body)
	}
	equal(t, "less again", how(o.rosa.want(200, "PUT", path, `{"percentComplete":0,"completionDate":null}`)), "0 in_progress <nil>")

	made := o.rosa.want(201, "POST", goalsPath(o.mei), goalBody("First aid", o.mei, threeSteps))
	steps := made.at("goal", "id").(string)
	o.meiC.want(400, "PUT", goalPath(o.mei, steps, "/progress"), `{"percentComplete":50}`)
	tick := func(i int, complete string) string {
		t.Helper()
		return how(o.meiC.want(200, "PUT", goalPath(o.mei, steps, "/milestones/"+step(made, i)+"/progress"), `{"complete":`+complete+`}`))
	}
	equal(t, "one of three", tick(0, "true"), "33 in_progress <nil>")
	equal(t, "the same again", tick(0, "true"), "33 in_progress <nil>")
	equal(t, "two of three", tick(2, "true"), "67 in_progress <nil>")
	equal(t, "three of three", tick(1, "true"), "100 completed 2026-06-15T00:00:00Z")
	equal(t, "not after all", tick(1, "false"), "67 in_progress <nil>")
	got := o.meiC.want(200, "GET", goalsPath(o.mei), "")
	if got.at("goals", 1, "milestones", 0, "completedDateTime") == nil || got.at("goals", 1, "milestones", 1, "completedDateTime") != nil {
		t.Errorf("milestones = %v", got.at("goals", 1, "milestones"))
	}
	o.meiC.want(400, "PUT", goalPath(o.mei, steps, "/milestones/"+step(made, 0)+"/progress"), `{}`)
	o.meiC.want(404, "PUT", goalPath(o.mei, steps, "/milestones/99999/progress"), `{"complete":true}`)
	o.meiC.want(404, "PUT", goalPath(o.mei, id, "/milestones/"+step(made, 0)+"/progress"), `{"complete":true}`)

	// Someone who isn't allowed, and a goal under the id of someone else.
	for _, c := range []*client{o.jonas, o.lena} {
		c.want(403, "PUT", path, `{"percentComplete":10}`)
		c.want(403, "PUT", goalPath(o.mei, steps, "/milestones/"+step(made, 0)+"/progress"), `{"complete":true}`)
		c.want(403, "PUT", goalPath(o.mei, "99999", "/progress"), `{"percentComplete":10}`)
	}
	o.jonas.want(404, "PUT", goalPath(o.other, id, "/progress"), `{"percentComplete":10}`)
	o.ada.want(404, "PUT", goalPath(o.other, id, "/progress"), `{"percentComplete":10}`)
	for _, wrong := range []string{"0", "-1", "abc"} {
		o.meiC.want(404, "PUT", goalPath(o.mei, wrong, "/progress"), `{"percentComplete":10}`)
	}
}

func TestGoalMilestonesTogether(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	for range 5 {
		made := o.rosa.want(201, "POST", goalsPath(o.mei), goalBody("First aid", o.mei, `,"milestones":[{"title":"a"},{"title":"b"}]`))
		id := made.at("goal", "id").(string)
		done := make(chan int, 2)
		for i, c := range []*client{o.meiC, o.rosa} {
			go func() {
				req, _ := http.NewRequestWithContext(t.Context(), "PUT", o.url+goalPath(o.mei, id, "/milestones/"+step(made, i)+"/progress"), strings.NewReader(`{"complete":true}`))
				res, err := c.http.Do(req)
				if err != nil {
					done <- 0
					return
				}
				_ = res.Body.Close()
				done <- res.StatusCode
			}()
		}
		equal(t, "first", <-done, 200)
		equal(t, "second", <-done, 200)
		var percent int
		if err := o.db.QueryRow(t.Context(), "SELECT percent FROM goals WHERE id = $1::text::bigint", id).Scan(&percent); err != nil {
			t.Fatal(err)
		}
		equal(t, "both count", percent, 100)
	}
}

func TestGoalChange(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := setGoal(o.meiC, o.mei, "Repair e-bikes", `,"description":"All makes","percentComplete":20`)
	path := changePath(o.mei, id)
	change := func(more string) reply {
		t.Helper()
		return o.meiC.want(200, "PUT", path, goalBody("Repair any bike", o.mei, more))
	}
	got := change("")
	equal(t, "title", got.at("goal", "title"), "Repair any bike")
	equal(t, "kept", got.at("goal", "description"), "All makes")
	equal(t, "progress kept", how(got), "20 in_progress <nil>")
	equal(t, "emptied", change(`,"description":null`).at("goal", "description"), "")
	equal(t, "done", how(change(`,"percentComplete":100,"completionDate":"2026-06-01"`)), "100 completed 2026-06-01T00:00:00Z")
	equal(t, "still the same day", how(change(`,"percentComplete":100`)), "100 completed 2026-06-01T00:00:00Z")
	equal(t, "done today", how(change(`,"percentComplete":30`))+how(change(`,"percentComplete":100`)), "30 in_progress <nil>100 completed 2026-06-15T00:00:00Z")

	// Milestones take over, and leave again.
	got = change(`,"milestonesEnabled":true,"percentComplete":70,"milestones":[{"title":"One"},{"title":"Two"}]`)
	equal(t, "derived", how(got), "0 in_progress <nil>")
	o.meiC.want(200, "PUT", goalPath(o.mei, id, "/milestones/"+step(got, 0)+"/progress"), `{"complete":true}`)
	equal(t, "left alone", how(change("")), "50 in_progress <nil>")
	equal(t, "null is left alone", how(change(`,"milestonesEnabled":null`)), "50 in_progress <nil>")
	o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"percentComplete":10`))
	one, two := step(got, 0), step(got, 1)
	got = change(`,"milestonesEnabled":true,"milestones":[{"id":` + one + `,"title":"First"},{"title":"Three"}],"deletedMilestoneIds":[` + two + `]`)
	equal(t, "first", got.at("goal", "milestones", 0, "title"), "First")
	equal(t, "added", got.at("goal", "milestones", 1, "title"), "Three")
	equal(t, "how many", len(got.at("goal", "milestones").([]any)), 2)
	equal(t, "progress", how(got), "50 in_progress <nil>")
	third := step(got, 1)
	equal(t, "what is open is gone", how(change(`,"milestonesEnabled":true,"deletedMilestoneIds":[`+third+`]`)), "100 completed 2026-06-15T00:00:00Z")

	other := o.meiC.want(201, "POST", goalsPath(o.mei), goalBody("Other", o.mei, threeSteps))
	for what, more := range map[string]string{
		"of another goal": `{"id":` + step(other, 0) + `,"title":"X"}`, "no title": `{"title":""}`,
		"too many": strings.Repeat(`{"title":"x"},`, 9) + `{"title":"x"}`,
	} {
		t.Log(what)
		o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"milestonesEnabled":true,"milestones":[`+more+`]`))
	}
	o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"milestonesEnabled":true,"deletedMilestoneIds":[`+step(other, 0)+`]`))
	o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"milestonesEnabled":true,"deletedMilestoneIds":[`+one+`]`))
	o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"milestonesEnabled":true,"deletedMilestoneIds":[`+one+`],"milestones":[{"id":`+one+`,"title":"X"}]`))
	equal(t, "nothing changed", titles(o.meiC.want(200, "GET", goalsPath(o.mei), "")), "Repair any bike;Other")
	got = change(`,"milestonesEnabled":false`)
	equal(t, "by hand", how(got), "0 in_progress <nil>")
	equal(t, "no milestones", got.at("goal", "milestones"), nil)
	o.meiC.want(400, "PUT", path, goalBody("X", o.mei, `,"milestonesEnabled":true`))

	o.jonas.want(403, "PUT", path, goalBody("X", o.mei, ""))
	o.ada.want(404, "PUT", changePath(o.other, id), goalBody("X", o.other, ""))
	for _, body := range []string{`{}`, goalBody("", o.mei, ""), goalBody("X", o.other, ""), goalBody("X", o.mei, `,"weight":3`)} {
		o.meiC.want(400, "PUT", path, body)
	}
}

func TestGoalCloseAndDelete(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	own, given := setGoal(o.meiC, o.mei, "Repair e-bikes", `,"percentComplete":40`), setGoal(o.rosa, o.mei, "First aid", threeSteps)
	o.jonas.want(403, "POST", goalPath(o.mei, own, "/close"), "")
	equal(t, "closed", how(o.meiC.want(201, "POST", goalPath(o.mei, own, "/close"), `{"comment":"The shop sold them"}`)), "40 closed <nil>")
	equal(t, "without a comment", how(o.meiC.want(201, "POST", goalPath(o.mei, given, "/close"), "")), "0 closed <nil>")
	var comment string
	if err := o.db.QueryRow(t.Context(), "SELECT string_agg(text, ';') FROM goal_comments").Scan(&comment); err != nil {
		t.Fatal(err)
	}
	equal(t, "comment", comment, "The shop sold them")

	for _, one := range [][3]string{{"POST", goalPath(o.mei, own, "/close"), ""}, {"PUT", goalPath(o.mei, own, "/progress"), `{"percentComplete":50}`}, {"PUT", changePath(o.mei, own), goalBody("X", o.mei, "")}} {
		o.meiC.want(403, one[0], one[1], one[2])
		o.ada.want(403, one[0], one[1], one[2])
	}
	o.jonas.want(403, "POST", goalPath(o.mei, own, "/reopen"), "")
	equal(t, "open again", how(o.meiC.want(201, "POST", goalPath(o.mei, own, "/reopen"), "")), "40 in_progress <nil>")
	o.meiC.want(403, "POST", goalPath(o.mei, own, "/reopen"), "")

	// Nobody deletes what someone else set for them.
	o.meiC.want(403, "DELETE", goalPath(o.mei, given, ""), "")
	o.jonas.want(403, "DELETE", goalPath(o.mei, own, ""), "")
	o.meiC.want(204, "DELETE", goalPath(o.mei, own, ""), "")
	o.rosa.want(204, "DELETE", goalPath(o.mei, given, ""), "")
	o.rosa.want(404, "DELETE", goalPath(o.mei, given, ""), "")
	equal(t, "none", titles(o.meiC.want(200, "GET", goalsPath(o.mei)+"?filter=status-all", "")), "")
}

// Where only managers set goals, people still say how far they are.
func TestGoalsSetByManagers(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	own := setGoal(o.meiC, o.mei, "Repair e-bikes", "")
	o.exec("UPDATE role_access SET level = 'view' WHERE field = 'goals' AND scope = 'self'")
	o.meiC.want(403, "POST", goalsPath(o.mei), goalBody("X", o.mei, ""))
	equal(t, "progress", how(o.meiC.want(200, "PUT", goalPath(o.mei, own, "/progress"), `{"percentComplete":50}`)), "50 in_progress <nil>")
	o.meiC.want(403, "PUT", changePath(o.mei, own), goalBody("X", o.mei, `,"percentComplete":60`))
	o.meiC.want(403, "POST", goalPath(o.mei, own, "/close"), "")
	o.meiC.want(403, "DELETE", goalPath(o.mei, own, ""), "")
	o.exec("DELETE FROM role_access WHERE field = 'goals' AND scope = 'self'")
	o.meiC.want(403, "GET", goalsPath(o.mei), "")
	o.meiC.want(403, "PUT", goalPath(o.mei, own, "/progress"), `{"percentComplete":50}`)
}

func TestGoalShared(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := setGoal(o.meiC, o.mei, "Repair e-bikes", "")
	setGoal(o.meiC, o.mei, "Private", "")
	o.meiC.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"From before"}`)
	share := func(c *client, status int, ids ...string) reply {
		t.Helper()
		return c.want(status, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+strings.Join(ids, ",")+`]}`)
	}
	o.jonas.want(403, "GET", goalPath(o.mei, id, "/comments"), "")
	share(o.jonas, 403, o.mei, o.other)
	equal(t, "shared with", asJSON(share(o.meiC, 200, o.mei, o.other, o.other).at("goal", "sharedWithEmployeeIds")), "["+o.mei+","+o.other+"]")

	// Only this goal, with its comments.
	got := o.jonas.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "")
	equal(t, "title", got.at("goal", "title"), "Repair e-bikes")
	equal(t, "comment", got.at("comments", 0, "text"), "From before")
	equal(t, "no progress", got.at("goal", "actions", "canEditGoalProgressBar"), false)
	equal(t, "no new goals", got.at("canCreateGoals"), false)
	o.jonas.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"I can help"}`)
	o.jonas.want(403, "GET", goalsPath(o.mei), "")
	o.jonas.want(403, "PUT", goalPath(o.mei, id, "/progress"), `{"percentComplete":10}`)
	o.jonas.want(403, "PUT", changePath(o.mei, id), goalBody("X", o.mei, ""))
	o.jonas.want(403, "POST", goalPath(o.mei, id, "/close"), "")
	o.jonas.want(403, "DELETE", goalPath(o.mei, id, ""), "")
	share(o.jonas, 403, o.mei)

	for _, ids := range [][]string{{}, {o.other}, {o.mei, "99999"}} {
		share(o.meiC, 400, ids...)
	}
	// Whoever leaves loses it, and doesn't stop others from saving it.
	o.ada.want(200, "POST", people+"/"+o.other+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	o.jonas.want(403, "GET", goalPath(o.mei, id, "/aggregate"), "")
	o.meiC.want(200, "PUT", changePath(o.mei, id), goalBody("Repair", o.mei+","+o.other, ""))
	share(o.meiC, 200, o.mei, o.hr)
	share(o.meiC, 400, o.mei, o.other)
	o.lena.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "")
	o.meiC.want(200, "PUT", changePath(o.mei, id), goalBody("Repair", o.mei, ""))
	o.lena.want(403, "GET", goalPath(o.mei, id, "/aggregate"), "")
	// From the start.
	shared := o.meiC.want(201, "POST", goalsPath(o.mei), goalBody("Together", o.mei+","+o.hr, "")).at("goal", "id").(string)
	o.lena.want(200, "GET", goalPath(o.mei, shared, "/aggregate"), "")
	o.meiC.want(400, "POST", goalsPath(o.mei), goalBody("X", o.mei+","+o.other, ""))

	// Whom to choose from.
	options := func(c *client, query string) string {
		t.Helper()
		all := []string{}
		for _, one := range c.want(200, "GET", goalsPath(o.mei)+"/shareOptions"+query, "").at("persons").([]any) {
			all = append(all, one.(map[string]any)["displayFirstName"].(string)+" "+one.(map[string]any)["lastName"].(string))
		}
		return strings.Join(all, ";")
	}
	equal(t, "options", options(o.meiC, ""), "Lena Koch;Rosa Diaz")
	equal(t, "found", options(o.rosa, "?search=koc&limit=5"), "Lena Koch")
	equal(t, "one", options(o.meiC, "?limit=1"), "Lena Koch")
	o.meiC.want(400, "GET", goalsPath(o.mei)+"/shareOptions?search=", "")
	o.meiC.want(400, "GET", goalsPath(o.mei)+"/shareOptions?limit=101", "")
	o.lena.want(403, "GET", goalsPath(o.mei)+"/shareOptions", "")
}

func TestGoalComments(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id, other := setGoal(o.meiC, o.mei, "Repair e-bikes", ""), setGoal(o.meiC, o.mei, "Other", "")
	path := goalPath(o.mei, id, "/comments")
	first := o.rosa.want(201, "POST", path, `{"text":"  How is it going? "}`)
	equal(t, "text", first.at("text"), "How is it going?")
	equal(t, "own", fmt.Sprint(first.at("canEdit"), first.at("canDelete")), "true true")
	mine := o.meiC.want(201, "POST", path, `{"text":"Well"}`).at("id").(string)
	theirs := first.at("id").(string)
	see := func(c *client) string {
		t.Helper()
		all := ""
		for _, one := range c.want(200, "GET", path, "").at("comments").([]any) {
			one := one.(map[string]any)
			all += fmt.Sprint(one["text"], " ", one["canEdit"], " ", one["canDelete"], ";")
		}
		return all
	}
	equal(t, "Mei", see(o.meiC), "How is it going? false false;Well true true;")
	equal(t, "Ada", see(o.ada), "How is it going? false true;Well false true;")
	o.meiC.want(403, "PUT", path+"/"+theirs, `{"text":"X"}`)
	o.meiC.want(403, "DELETE", path+"/"+theirs, "")
	o.ada.want(403, "PUT", path+"/"+theirs, `{"text":"X"}`)
	equal(t, "changed", o.meiC.want(200, "PUT", path+"/"+mine, `{"text":"Very well"}`).at("text"), "Very well")
	for _, body := range []string{`{}`, `{"text":" "}`, `{"text":"` + strings.Repeat("x", 10001) + `"}`} {
		o.meiC.want(400, "POST", path, body)
		o.meiC.want(400, "PUT", path+"/"+mine, body)
	}
	o.meiC.want(404, "PUT", goalPath(o.mei, other, "/comments/"+mine), `{"text":"X"}`)
	o.meiC.want(404, "DELETE", goalPath(o.mei, other, "/comments/"+mine), "")
	o.meiC.want(404, "DELETE", path+"/abc", "")
	for _, one := range [][3]string{{"GET", path, ""}, {"POST", path, `{"text":"X"}`}, {"PUT", path + "/" + mine, `{"text":"X"}`}, {"DELETE", path + "/" + mine, ""}} {
		o.jonas.want(403, one[0], one[1], one[2])
		o.ada.want(404, one[0], strings.Replace(one[1], "/"+o.mei+"/", "/"+o.other+"/", 1), one[2])
	}
	o.meiC.want(204, "DELETE", path+"/"+mine, "")
	o.ada.want(204, "DELETE", path+"/"+theirs, "")
	equal(t, "none", see(o.meiC), "")
	o.meiC.want(201, "POST", path, `{"text":"Last"}`)
	o.meiC.want(201, "POST", goalPath(o.mei, id, "/close"), "")
	equal(t, "closed", see(o.meiC), "Last false false;")
	o.meiC.want(403, "POST", path, `{"text":"X"}`)
}

func TestGoalAligned(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	bosses := setGoal(o.rosa, o.boss, "Best workshop in town", "")
	closed := setGoal(o.rosa, o.boss, "Old", "")
	o.rosa.want(201, "POST", goalPath(o.boss, closed, "/close"), "")
	meis := setGoal(o.meiC, o.mei, "Repair e-bikes", "")
	strange := setGoal(o.jonas, o.other, "Sell more", "")
	id := setGoal(o.rosa, o.noa, "First aid", `,"alignsWithOptionId":`+bosses)
	path := goalsPath(o.noa) + "/alignmentOptions"
	options := func(c *client, query string) string {
		t.Helper()
		all := []string{}
		for _, one := range c.want(200, "GET", path+query, "").at("alignsWithOptions").([]any) {
			all = append(all, one.(map[string]any)["title"].(string))
		}
		return strings.Join(all, ";")
	}
	equal(t, "everyone above", options(o.rosa, ""), "Best workshop in town;Repair e-bikes")
	equal(t, "what Mei may see", options(o.meiC, ""), "Repair e-bikes")
	equal(t, "for a goal", options(o.rosa, "?goalId="+id), "Best workshop in town;Repair e-bikes")
	o.rosa.want(404, "GET", path+"?goalId=0", "")
	o.rosa.want(404, "GET", path+"?goalId="+meis, "")
	o.noaC.want(403, "GET", path, "")
	o.jonas.want(403, "GET", path, "")

	// Mei may change the goal, but not see what it helps with.
	aligned := func(c *client) any {
		t.Helper()
		return c.want(200, "GET", goalPath(o.noa, id, "/aggregate"), "").at("goal", "alignsWithOptionId")
	}
	equal(t, "Rosa", aligned(o.rosa), bosses)
	equal(t, "Mei", aligned(o.meiC), nil)
	equal(t, "Noa", aligned(o.noaC), nil)
	for _, more := range []string{"", `,"alignsWithOptionId":null`} {
		o.meiC.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, more))
		equal(t, "still there", aligned(o.rosa), bosses)
	}
	o.noaC.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+meis))
	equal(t, "not by the owner", aligned(o.rosa), bosses)
	o.noaC.want(400, "POST", goalsPath(o.noa), goalBody("X", o.noa, `,"alignsWithOptionId":`+meis))
	for _, wrong := range []string{strange, closed, id, "99999"} {
		o.rosa.want(400, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+wrong))
	}
	// Goals that Mei can't see take no place in the list.
	if _, err := o.db.Exec(t.Context(), "INSERT INTO goals (employee_id, title, due) SELECT $1::text::bigint, 'Early', '2026-01-01' FROM generate_series(1, 500)", o.boss); err != nil {
		t.Fatal(err)
	}
	equal(t, "what Mei may see of many", options(o.meiC, ""), "Repair e-bikes")
	// Mei doesn't learn whether a goal exists that they can't see.
	o.meiC.want(400, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+bosses))
	o.meiC.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+meis))
	equal(t, "Mei's", aligned(o.meiC), meis)
	o.rosa.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":0`))
	equal(t, "none", aligned(o.rosa), nil)
	if _, err := o.db.Exec(t.Context(), "DELETE FROM goals WHERE title = 'Early'"); err != nil {
		t.Fatal(err)
	}
	// The one it has is an option even when it is closed.
	o.rosa.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+meis))
	o.meiC.want(201, "POST", goalPath(o.mei, meis, "/close"), "")
	equal(t, "closed", options(o.rosa, "?goalId="+id), "Best workshop in town;Repair e-bikes")
	o.rosa.want(200, "PUT", changePath(o.noa, id), goalBody("First aid", o.noa, `,"alignsWithOptionId":`+meis))
	o.meiC.want(204, "DELETE", goalPath(o.mei, meis, ""), "")
	equal(t, "deleted", aligned(o.rosa), nil)
}

func TestGoalAggregates(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	id := setGoal(o.meiC, o.mei, "Repair e-bikes", "")
	o.meiC.want(200, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+o.mei+","+o.other+`]}`)
	done := setGoal(o.meiC, o.mei, "Done", `,"percentComplete":100`)
	o.ada.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"Good"}`)
	o.rosa.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"Yes"}`)
	persons := func(r reply) string {
		all := []string{}
		for _, one := range r.at("persons").([]any) {
			one := one.(map[string]any)
			all = append(all, strings.TrimSpace(fmt.Sprint(one["displayFirstName"], " ", one["lastName"]))+fmt.Sprint(" ", one["employeeId"] != nil, " ", one["userId"] != nil))
		}
		return strings.Join(all, ";")
	}
	const everyone = "Mei Tanaka true true;Rosa Diaz true true;Jonas Weber true true;Ada Bello false true"
	got := o.rosa.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "")
	equal(t, "persons", sorted(persons(got)), sorted(everyone))
	equal(t, "may", fmt.Sprint(got.at("canAlign"), got.at("canCreateGoals")), "true true")
	equal(t, "options", asJSON(got.at("alignsWithOptions")), "[]")
	equal(t, "comments", len(got.at("comments").([]any)), 2)
	equal(t, "Mei can't align", o.meiC.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "").at("canAlign"), false)

	all := "/api/v1_2/performance/employees/" + o.mei + "/goals/aggregate"
	got = o.meiC.want(200, "GET", all, "")
	equal(t, "goals", titles(got), "Repair e-bikes;Done")
	equal(t, "all persons", sorted(persons(got)), sorted(everyone))
	equal(t, "counts", asJSON(got.at("comments")), `[{"commentCount":2,"goalId":"`+id+`"},{"commentCount":0,"goalId":"`+done+`"}]`)
	equal(t, "filters", got.at("filters", "filters", 1, "count"), 1.0)
	got = o.meiC.want(200, "GET", all+"?filter=status-completed", "")
	equal(t, "selected", got.at("selectedFilter"), "status-completed")
	equal(t, "completed", titles(got), "Done")
	equal(t, "only Mei", persons(got), "Mei Tanaka true true")
	o.jonas.want(403, "GET", all, "")
	o.jonas.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "")
	o.jonas.want(403, "GET", goalPath(o.mei, done, "/aggregate"), "")
}

func sorted(list string) string {
	all := strings.Split(list, ";")
	slices.Sort(all)
	return strings.Join(all, ";")
}

const ownGoals = "/api/serenehr/1/goals"

func TestGoalPages(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	mine := "/api/serenehr/1/employees/" + o.mei + "/goals"
	id := o.rosa.want(201, "POST", goalsPath(o.mei), goalBody("First aid", o.mei+","+o.other, threeSteps+`,"description":"For the shop"`)).at("goal", "id").(string)
	o.exec("INSERT INTO goals (employee_id, title, due) SELECT $1::text::bigint, 'Goal ' || n, '2027-01-01' FROM generate_series(2, 51) n", o.mei)
	o.rosa.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"First"}`)
	o.jonas.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"Second"}`)

	got := o.meiC.want(200, "GET", mine+"?state=inProgress", "")
	equal(t, "a page", len(got.at("goals").([]any)), 50)
	equal(t, "more", got.at("hasMore"), true)
	equal(t, "counts", asJSON(got.at("counts")), `{"closed":0,"completed":0,"inProgress":51}`)
	equal(t, "may", fmt.Sprint(got.at("canCreate"), got.at("canAlign")), "true false")
	equal(t, "line", asJSON(got.at("goals", 0)), `{"comments":2,"completedOn":null,"dueDate":"2026-12-31","employeeId":"`+o.mei+`","employeeName":"Mei Tanaka","id":"`+id+`","milestones":3,"milestonesDone":0,"percentComplete":0,"state":"inProgress","title":"First aid"}`)
	got = o.meiC.want(200, "GET", mine+"?state=inProgress&page=2", "")
	equal(t, "goal 51", titles(got), "Goal 51")
	equal(t, "no more", got.at("hasMore"), false)
	equal(t, "none completed", titles(o.meiC.want(200, "GET", mine+"?state=completed", "")), "")
	o.meiC.want(400, "GET", mine+"?state=open", "")
	o.meiC.want(400, "GET", mine+"?page=0", "")
	for _, c := range []*client{o.jonas, o.lena} {
		c.want(403, "GET", mine, "")
	}

	got = o.jonas.want(200, "GET", ownGoals+"/shared?state=inProgress", "")
	equal(t, "shared with Jonas", titles(got), "First aid")
	equal(t, "whose", got.at("goals", 0, "employeeName"), "Mei Tanaka")
	equal(t, "how many", asJSON(got.at("counts")), `{"closed":0,"completed":0,"inProgress":1}`)
	equal(t, "nothing for Lena", asJSON(o.lena.want(200, "GET", ownGoals+"/shared", "").at("counts")), `{"closed":0,"completed":0,"inProgress":0}`)
	equal(t, "nor for Ada", titles(o.ada.want(200, "GET", ownGoals+"/shared", "")), "")

	got = o.jonas.want(200, "GET", ownGoals+"/"+id, "")
	equal(t, "description", got.at("description"), "For the shop")
	equal(t, "step", got.at("steps", 0, "title"), "Choose a course")
	equal(t, "not done", got.at("steps", 0, "done"), false)
	equal(t, "persons", got.at("sharedWith", 0, "name"), "Jonas Weber")
	equal(t, "rights", asJSON(got.at("rights")), `{"canAlign":false,"canComment":true,"canDelete":false,"canEdit":false,"canReopen":false,"canSetProgress":false,"canShare":false}`)
	equal(t, "Rosa's rights", asJSON(o.rosa.want(200, "GET", ownGoals+"/"+id, "").at("rights")), `{"canAlign":true,"canComment":true,"canDelete":true,"canEdit":true,"canReopen":false,"canSetProgress":true,"canShare":true}`)
	written := o.jonas.want(200, "GET", ownGoals+"/"+id+"/comments", "")
	equal(t, "newest", fmt.Sprint(written.at("comments", 0, "text"), written.at("comments", 0, "author"), written.at("comments", 0, "canEdit")), "SecondJonas Webertrue")
	equal(t, "first", fmt.Sprint(written.at("comments", 1, "text"), written.at("comments", 1, "author"), written.at("comments", 1, "canEdit")), "FirstRosa Diazfalse")
	equal(t, "that is all", written.at("hasMore"), false)
	for _, path := range []string{ownGoals + "/" + id, ownGoals + "/" + id + "/comments", ownGoals + "/99999", ownGoals + "/abc"} {
		o.lena.want(404, "GET", path, "")
	}
	o.ada.want(404, "GET", ownGoals+"/99999", "")

	equal(t, "in the profile", o.rosa.want(200, "GET", "/api/serenehr/1/employees/"+o.mei+"/profile", "").at("canSeeGoals"), true)
	equal(t, "not in it", o.lena.want(200, "GET", "/api/serenehr/1/employees/"+o.mei+"/profile", "").at("canSeeGoals"), false)

	// What Jonas gets when he isn't here anymore.
	o.ada.want(200, "POST", people+"/"+o.other+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	got = o.jonas.want(200, "GET", ownGoals+"/shared", "")
	equal(t, "nothing", titles(got)+asJSON(got.at("counts")), `{"closed":0,"completed":0,"inProgress":0}`)
	o.jonas.want(404, "GET", ownGoals+"/"+id, "")
}

func TestGoalLog(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	last := func() (id int64) {
		if err := o.db.QueryRow(t.Context(), "SELECT coalesce(max(id), 0) FROM log").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// since are the entries that something made: what happened to what, with the parts.
	since := func(do func()) string {
		t.Helper()
		before := last()
		do()
		all := []string{}
		for _, one := range o.ada.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
			one := one.(map[string]any)
			if int64(one["id"].(float64)) > before {
				all = append(all, fmt.Sprint(one["by"], " ", one["action"], " ", one["subject"], " ", one["people"].([]any)[0].(map[string]any)["name"], " ", asJSON(one["fields"]), one["label"]))
			}
		}
		slices.Reverse(all)
		return strings.Join(all, "\n")
	}
	var made reply
	equal(t, "set", since(func() {
		made = o.rosa.want(201, "POST", goalsPath(o.mei), goalBody("Secret plan", o.mei+","+o.other, `,"milestones":[{"title":"Secret step"}],"description":"Secret words"`))
	}), `Rosa Diaz add goal Mei Tanaka ["goalText","dueDate","progress","goalTitle","milestones"]
Rosa Diaz add goalMilestone Mei Tanaka ["goalTitle"]
Rosa Diaz add goalShare Mei Tanaka ["sharedWith"]`)
	id := made.at("goal", "id").(string)
	equal(t, "opened", since(func() {
		o.rosa.want(200, "GET", goalPath(o.mei, id, "/aggregate"), "")
		o.rosa.want(200, "GET", ownGoals+"/"+id, "")
		o.rosa.want(200, "GET", goalsPath(o.mei), "")
	}), "")
	equal(t, "ticked", since(func() {
		o.meiC.want(200, "PUT", goalPath(o.mei, id, "/milestones/"+step(made, 0)+"/progress"), `{"complete":true}`)
	}), `Mei Tanaka change goalMilestone Mei Tanaka ["completed"]
Mei Tanaka change goal Mei Tanaka ["completed","progress"]`)
	equal(t, "commented", since(func() { o.jonas.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"Secret note"}`) }), `Jonas Weber add goalComment Mei Tanaka ["goalText"]`)
	equal(t, "deleted", since(func() { o.rosa.want(204, "DELETE", goalPath(o.mei, id, ""), "") }), `Rosa Diaz remove goal Mei Tanaka []`)
	var told int
	if err := o.db.QueryRow(t.Context(), "SELECT count(*) FROM log l WHERE l::text ILIKE '%secret%'").Scan(&told); err != nil {
		t.Fatal(err)
	}
	equal(t, "texts in the log", told, 0)
}

// Whoever only changes the title may not know that the list changed meanwhile.
func TestGoalChangeLeavesShares(t *testing.T) {
	o := newOffice(t)
	id := fmt.Sprint(o.meiC.want(201, "POST", goalsPath(o.mei), goalBody("First aid", o.mei, "")).at("goal", "id"))
	o.meiC.want(200, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+o.mei+","+o.other+`]}`)
	path := "/api/v1_1/performance/employees/" + o.mei + "/goals/" + id
	got := o.rosa.want(200, "PUT", path, `{"title":"First aid course","dueDate":"2026-12-31"}`)
	equal(t, "title", got.at("goal", "title"), "First aid course")
	equal(t, "shared with", asJSON(got.at("goal", "sharedWithEmployeeIds")), "["+o.mei+","+o.other+"]")
	o.rosa.want(400, "PUT", path, `{"title":"X","dueDate":"2026-12-31","sharedWithEmployeeIds":[]}`)
	o.meiC.want(400, "POST", goalsPath(o.mei), `{"title":"X","dueDate":"2026-12-31"}`)
}

// whileWaiting sends a request that has to wait for what lock locks. Then change happens, and
// the request goes on.
func (o *office) whileWaiting(c *client, method, path, body, lock, change string, args ...any) (int, string) {
	t := o.t
	t.Helper()
	tx, err := o.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), lock); err != nil {
		t.Fatal(err)
	}
	type result struct {
		status int
		body   string
	}
	done := make(chan result, 1)
	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), method, o.url+path, strings.NewReader(body))
		res, err := c.http.Do(req)
		if err != nil {
			done <- result{0, err.Error()}
			return
		}
		defer func() { _ = res.Body.Close() }()
		text, _ := io.ReadAll(res.Body)
		done <- result{res.StatusCode, string(text)}
	}()
	for waiting := 0; waiting == 0; {
		select {
		case got := <-done:
			t.Fatalf("%s %s didn't wait: %d %s", method, path, got.status, got.body)
		case <-time.After(10 * time.Millisecond):
		}
		if err := o.db.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(t.Context(), change, args...); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := <-done
	return got.status, got.body
}

// Someone is taken out while their request runs. They don't get what is written afterwards.
func TestGoalCommentsAfterSharing(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	for _, more := range []string{"/comments", "/aggregate", ""} {
		id := setGoal(o.meiC, o.mei, "First aid", "")
		o.meiC.want(200, "PUT", goalPath(o.mei, id, "/sharedWith"), `{"sharedWithEmployeeIds":[`+o.mei+","+o.other+`]}`)
		o.meiC.want(201, "POST", goalPath(o.mei, id, "/comments"), `{"text":"Before"}`)
		path := goalPath(o.mei, id, more)
		if more == "" {
			path = "/api/serenehr/1/goals/" + id + "/comments"
		}
		status, body := o.whileWaiting(o.jonas, "GET", path, "", "LOCK TABLE goal_comments",
			"WITH gone AS (DELETE FROM goal_shares WHERE goal_id = $1::text::bigint) INSERT INTO goal_comments (goal_id, employee_id, text) VALUES ($1::text::bigint, $2::text::bigint, 'After')", id, o.mei)
		equal(t, path, status, 200)
		equal(t, "before", strings.Contains(body, "Before"), true)
		equal(t, "after", strings.Contains(body, "After"), false)
	}
}

// The goal that another one shall help with is deleted at the same moment.
func TestGoalAlignedWithDeleted(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	bosses := setGoal(o.rosa, o.boss, "Best workshop in town", "")
	id := setGoal(o.meiC, o.mei, "First aid", "")
	status, body := o.whileWaiting(o.rosa, "PUT", changePath(o.mei, id), goalBody("First aid", o.mei, `,"alignsWithOptionId":`+bosses),
		"SELECT FROM goals WHERE id = "+bosses+" FOR UPDATE", "DELETE FROM goals WHERE id = $1::text::bigint", bosses)
	equal(t, "status", status, 400)
	equal(t, "says where", strings.Contains(body, "alignsWithOptionId"), true)
}

// Whoever hasn't started yet sees no goals of others, so the profile doesn't offer them.
func TestGoalsInProfileBeforeStart(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.role(o.ada, "Goals", o.number(o.ada, "lena@example.com"), "", `{"scope":"everyone","field":"goals","level":"view"}`)
	offered := func() any {
		t.Helper()
		return o.lena.want(200, "GET", "/api/serenehr/1/employees/"+o.mei+"/profile", "").at("canSeeGoals")
	}
	equal(t, "at work", offered(), true)
	o.ada.want(200, "POST", people+"/"+o.hr, `{"hireDate":"2026-07-01"}`)
	o.lena.want(403, "GET", "/api/serenehr/1/employees/"+o.mei+"/goals", "")
	equal(t, "before the start", offered(), false)
}
