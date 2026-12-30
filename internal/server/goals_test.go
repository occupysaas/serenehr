package server

import (
	"fmt"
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
