package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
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
