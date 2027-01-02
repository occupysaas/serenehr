package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// connected is somebody whom others mention everywhere, and who was deleted.
type connected struct {
	*archive
	mei, kai          string // Mei reported to the person, and so did Kai, who has the same name as the person
	field, old        string // custom fields, the second one archived
	table, col, other string // a custom table with columns, the second one archived
	round             string
	goal              string
	user              string
}

// around makes the person and everything of others that mentions them. Nothing is deleted yet.
func around(t *testing.T) *connected {
	t.Helper()
	c := &connected{archive: newArchive(t)}
	ada := c.adaC
	c.us()
	c.exec("ALTER TABLE employees ALTER id RESTART WITH " + goneID)
	c.exec("ALTER TABLE users ALTER number RESTART WITH " + goneNumber)
	c.addUser("quillfeather@example.com", "Quillfeather Gone", false)
	c.addUser("rosa@example.com", "Rosa Diaz", false)
	gone := c.hire(ada, goneWord, "Gone", `,"preferredName":"Quilly"`)
	c.link(ada, gone, "quillfeather@example.com")
	c.user = c.text("SELECT user_id::text FROM employees WHERE id = $1::text::bigint", gone)
	c.mei, c.kai = c.hire(ada, "Mei", "Tanaka", `,"hireDate":"2010-01-01"`), c.hire(ada, "Kai", "Adler", `,"hireDate":"2010-01-01"`)
	rosa := c.hire(ada, "Rosa", "Diaz", "")
	c.link(ada, c.mei, "mei@example.com")
	c.link(ada, rosa, "rosa@example.com")
	c.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'rosa@example.com'")
	c.exec("UPDATE roles SET permissions = '{employees.add,lists.manage,timeoff.manage,log.view,files.manage,jobs.manage,reviews.manage}' WHERE name = 'HR'")
	c.exec("INSERT INTO role_access (role_id, scope, field, level) SELECT id, 'everyone', f, 'edit' FROM roles, unnest('{*,goals,timeOff,reviews}'::text[]) f WHERE name = 'HR' ON CONFLICT DO NOTHING")

	custom := func(name string) string {
		return ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"`+name+`","type":"employee","tab":1,"section":1,"required":`+fmt.Sprint(name == "Mentor")+`}`).at("alias").(string)
	}
	c.field, c.old = custom("Mentor"), custom("Buddy")
	made := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Courses","type":"grid","tab":1,"columns":[{"name":"Course","type":"text"},{"name":"Teacher","type":"employee","required":true},{"name":"Helper","type":"employee"}]}`)
	c.table = made.at("alias").(string)
	c.col, c.other = made.at("fields", 1, "alias").(string), made.at("fields", 2, "alias").(string)
	for _, id := range []string{c.mei, c.kai} {
		me := people + "/" + id
		ada.want(200, "POST", me+"/tables/jobInfo", `{"date":"2011-01-01","reportsTo":"`+gone+`"}`)
		ada.want(200, "POST", me, fmt.Sprintf(`{%q:%q,%q:%q}`, c.field, gone, c.old, gone))
		ada.want(200, "POST", me+"/tables/"+c.table, fmt.Sprintf(`{"course":"First aid",%q:%q,%q:%q}`, c.col, gone, c.other, gone))
	}
	// Mei had another manager and teacher later, so the person is in what the rows said before.
	first := c.text("SELECT max(id)::text FROM job_rows WHERE employee_id = $1::text::bigint", c.mei)
	ada.want(200, "POST", people+"/"+c.mei+"/tables/jobInfo/"+first, `{"reportsTo":"`+c.kai+`"}`)
	ada.want(200, "POST", people+"/"+c.mei+"/tables/jobInfo", `{"date":"2012-01-01","reportsTo":"`+gone+`"}`)
	row := c.text("SELECT max(id)::text FROM custom_table_rows WHERE employee_id = $1::text::bigint", c.mei)
	ada.want(200, "POST", people+"/"+c.mei+"/tables/"+c.table+"/"+row, `{"course":"Another"}`)
	c.exec("UPDATE custom_fields SET archived = true WHERE name = $1", c.old)
	c.exec("UPDATE custom_table_fields SET archived = true WHERE alias = $1", c.other)

	types := ada.want(201, "POST", "/api/serenehr/1/time-off/types", `{"name":"Vacation","units":"days"}`).at("id").(string)
	policy := ada.want(201, "POST", "/api/serenehr/1/time-off/types/"+types+"/policies", `{"name":"Full-time","kind":"manual"}`).at("id").(string)
	c.round = strings.TrimPrefix(addRound(ada, "A round", form), roundsPath+"/")
	up, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+c.mei+"/files", categoryIDBySlug(t, ada, "general"), "x.pdf", "yes", []byte("made up"), 201)
	// $1 is the person, $2 the account, $3 Mei.
	for _, sql := range []string{
		"UPDATE employee_files SET created_by = $2::text::uuid WHERE $1 <> $3",
		"UPDATE history_changes SET user_id = $2::text::uuid WHERE $1 <> $3",
		"INSERT INTO imports (user_id, added, changed, same, left_out, columns) SELECT $2::text::uuid, 1, 0, 0, 0, '{}' WHERE $1 <> $3",
		"INSERT INTO time_off_assignments (employee_id, type_id, policy_id) SELECT $3::text::bigint, " + types + ", " + policy + " WHERE $1 <> $2",
		"INSERT INTO approvals (kind, employee_id, asked_by, steps, state) SELECT k, $3::text::bigint, $2::text::uuid, '[{\"all\":false,\"approvers\":[{\"kind\":\"person\",\"id\":\"" + goneNumber + "\"}]}]', 'approved' FROM unnest('{timeOff,details}'::text[]) k WHERE $1 <> ''",
		"INSERT INTO approval_decisions (approval_id, step, slots, user_id, approved) SELECT id, 0, '{0}', $2::text::uuid, true FROM approvals WHERE $1 <> $3",
		"INSERT INTO change_requests (approval_id, employee_id, fields) SELECT id, employee_id, jsonb_build_object('" + c.field + "', $1::text) FROM approvals WHERE kind = 'details' AND $2 <> $3",
		"INSERT INTO time_off_requests (employee_id, type_id, approval_id, state, starts, ends, created_by, changed_by) SELECT employee_id, " + types + ", id, 'approved', '2026-06-22', '2026-06-22', $2::text::uuid, $2::text::uuid FROM approvals WHERE kind = 'timeOff' AND $1 <> $3",
		"INSERT INTO time_off_request_days (request_id, day, amount) SELECT id, '2026-06-22', 1 FROM time_off_requests WHERE $1 <> $2 AND $2 <> $3",
		"INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by) SELECT $3::text::bigint, " + types + ", '2026-01-01', k, 5, CASE WHEN k = 'adjustment' THEN $2::text::uuid END FROM unnest('{adjustment,accrued}'::text[]) k WHERE $1 <> ''",
		"INSERT INTO goals (employee_id, title, due, with_milestones, created_by) SELECT $3::text::bigint, 'A goal', '2026-12-31', true, $2::text::uuid WHERE $1 <> ''",
		"INSERT INTO goal_milestones (goal_id, employee_id, title, done_at, changed_by) SELECT id, employee_id, 'A step', now(), $2::text::uuid FROM goals WHERE $1 <> $3",
		"INSERT INTO goal_shares (goal_id, employee_id, shared_with) SELECT id, employee_id, $1::text::bigint FROM goals WHERE $2 <> $3",
		"INSERT INTO goal_comments (goal_id, employee_id, author_id, text) SELECT id, employee_id, $2::text::uuid, 'Well done' FROM goals WHERE $1 <> $3",
		"INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) SELECT $3::text::bigint, $1::text::bigint, '2026-06-01', '2026-06-30' WHERE $2 <> ''",
		"WITH o AS (INSERT INTO job_openings (title, place, employment_type, active_on, lead_id, created_by, status) SELECT 'Mechanic', 1, 'Full-Time', '2026-06-01', $1::text::bigint, $2::text::uuid, 'Open' WHERE $3 <> '' RETURNING id) INSERT INTO job_teams SELECT id, $1::text::bigint FROM o",
		"UPDATE review_rounds SET started_at = now(), created_by = $2::text::uuid WHERE $1 <> $3",
		"INSERT INTO review_people (round_id, employee_id, taken, chosen, writer_id, kept_for_id, opened_at, opened_to) SELECT " + c.round + ", $3::text::bigint, true, true, $1::text::bigint, $1::text::bigint, now(), $1::text::bigint WHERE $2 <> ''",
		"INSERT INTO review_papers (round_id, employee_id, kind, writer_id, done_at, note) SELECT " + c.round + ", $3::text::bigint, k, $1::text::bigint, now(), CASE k WHEN 'note' THEN 'Good work' ELSE '' END FROM unnest('{manager,note}'::text[]) k WHERE $2 <> ''",
		"INSERT INTO saved_lists (owner_id, name, shared, choices) SELECT $2::text::uuid, 'Everybody', true, '{\"fields\":[\"displayName\",\"supervisor\"]}' WHERE $1 <> $3",
		"INSERT INTO kept_versions (employee_id, source, was, removed, user_id) SELECT $3::text::bigint, x.source, x.was, false, $2::text::uuid FROM (VALUES ('job_rows', jsonb_build_object('manager_id', $1::text::bigint)), ('goals', jsonb_build_object('created_by', $2::text::uuid)), ('approvals', jsonb_build_object('steps', '[{\"all\": false, \"approvers\": [{\"id\": \"" + goneNumber + "\", \"kind\": \"person\"}]}]'::jsonb)), ('custom_table_rows', jsonb_build_object('table_id', (SELECT id FROM custom_tables WHERE name = '" + c.table + "'), 'values', jsonb_build_object('" + c.col + "', $1::text))), ('custom_field_values', jsonb_build_object('value', $1::text, 'field_id', (SELECT id FROM custom_fields WHERE name = '" + c.field + "')))) x(source, was)",
	} {
		if _, err := c.db.Exec(t.Context(), sql, gone, c.user, c.mei); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	_ = up
	c.goal = c.text("SELECT id::text FROM goals")
	c.leaves(gone, "2015-01-01")
	c.exec("UPDATE goals SET created_at = now()")
	return c
}

// reads asks every route of the description for the people around, and returns the answers.
func (c *connected) reads(who *client) map[string]string {
	c.t.Helper()
	data, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		c.t.Fatal(err)
	}
	var contract struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		c.t.Fatal(err)
	}
	all := map[string]string{}
	for _, path := range slices.Sorted(maps.Keys(contract.Paths)) {
		if contract.Paths[path]["get"] == nil || strings.Contains(path, "/oidc/") || strings.Contains(path, "bamboohr/") {
			continue
		}
		for _, id := range []string{c.mei, c.kai} {
			for _, table := range []string{"jobInfo", c.table} {
				at := path
				switch {
				case strings.Contains(path, "/goals/{id}"):
					at = strings.Replace(at, "{id}", c.goal, 1)
				case strings.Contains(path, "review-rounds/{id}"):
					at = strings.Replace(at, "{id}", c.round, 1)
				case strings.Contains(path, "jobs/{id}"):
					at = strings.Replace(at, "{id}", c.text("SELECT id::text FROM job_openings"), 1)
				}
				at = strings.NewReplacer("{id}", id, "{employeeId}", id, "{employee}", id, "{goalId}", c.goal, "{table}", table, "{round}", c.round, "{kind}", "manager", "{type}", c.text("SELECT id::text FROM time_off_types"),
					"{size}", "small", "{fileId}", c.text("SELECT id::text FROM employee_files"), "{customFieldId}", c.text("SELECT min(id)::text FROM custom_fields"), "{customTableId}", c.text("SELECT min(id)::text FROM custom_tables"), "{file}", "x.ics").Replace(at)
				query := "?start=2026-01-01&end=2026-12-31&from=2010-01-01&to=2026-12-31&since=2010-01-01T00:00:00Z&search=a&month=2026-06"
				if at == people || at == people+"/"+id {
					query = "?fields=displayName,supervisor,supervisorEid," + c.field
				}
				for _, one := range []string{at, at + query} {
					if _, done := all[one]; done {
						continue
					}
					status, text := who.try("GET", one, "")
					if status >= 500 {
						c.t.Errorf("GET %s = %d %s", one, status, text)
					}
					all[one] = fmt.Sprintf("%d %s", status, text)
				}
			}
		}
	}
	return all
}

func TestTraces(t *testing.T) {
	t.Parallel()
	c := around(t)
	ada, rosa, mei := c.adaC, c.signIn("rosa@example.com"), c.signIn("mei@example.com")
	named := func(answers map[string]string) (all []string) {
		for path, text := range answers {
			if strings.Contains(text, goneWord) || strings.Contains(text, "Quilly") {
				path, _, _ = strings.Cut(path, "?")
				if !slices.Contains(all, path) {
					all = append(all, path)
				}
			}
		}
		slices.Sort(all)
		return all
	}
	before := named(c.reads(ada))
	if len(before) < 20 {
		t.Errorf("before, only %d routes have the name: %v", len(before), before)
	}
	c.erases(goneID, c.all(goneID), "")
	for who, client := range map[string]*client{"Ada": ada, "HR": rosa, "Mei": mei} {
		answers := c.reads(client)
		for path, text := range answers {
			for _, word := range []string{goneWord, "Quilly", goneNumber, c.user, strings.ReplaceAll(c.user, "-", "")} {
				if strings.Contains(text, word) {
					t.Errorf("%s still reads %s at %s: %.1500s", who, word, path, text)
				}
			}
			if strings.Contains(text, goneID) && !strings.Contains(path, "/log") && !strings.Contains(path, "/records/deleted") {
				t.Errorf("%s still reads the number at %s: %.1500s", who, path, text)
			}
		}
		if who == "Mei" {
			continue
		}
		own := "/api/serenehr/1/employees/" + c.mei
		for what, path := range map[string]string{
			"manager":              people + "/" + c.mei + "?fields=displayName,supervisor,supervisorEid," + c.field,
			"list of people":       people + "?fields=displayName,supervisor,supervisorEid," + c.field,
			"rows and who changed": own + "/history",
			"profile":              own + "/profile",
			"files":                own + "/files",
			"balance":              own + "/time-off/" + c.text("SELECT id::text FROM time_off_types") + "/entries",
			"comments":             "/api/serenehr/1/goals/" + c.goal + "/comments",
			"review":               "/api/serenehr/1/reviews/" + c.round + "/" + c.mei,
			"log":                  logPath,
		} {
			if text := answers[path]; !strings.HasPrefix(text, "200") || !strings.Contains(text, "[Redacted]") {
				t.Errorf("%s: %s doesn't say [Redacted]: %.1500s", who, what, text)
			}
		}
	}
	if text := c.reads(ada)["/api/serenehr/1/imports"]; !strings.Contains(text, "[Redacted]") {
		t.Errorf("imports: %s", text)
	}
	got := ada.want(200, "GET", people+"/"+c.mei+"?fields=supervisor,supervisorEid", "")
	equal(t, "the manager", spaced(got.at("supervisor"), got.at("supervisorEid")), "[Redacted] <nil>")
	left := c.mentions(goneID, goneNumber, c.user, goneWord, "Quilly")
	delete(left, "log")
	equal(t, "nothing else in the database", fmt.Sprint(left), "map[erased:1]")
	earned := ada.want(200, "GET", "/api/serenehr/1/employees/"+c.mei+"/time-off/"+c.text("SELECT id::text FROM time_off_types")+"/entries", "")
	for _, e := range earned.at("entries").([]any) {
		if e := e.(map[string]any); e["kind"] == "accrued" {
			equal(t, "nobody did what the policy does", e["by"], nil)
		}
	}
}

func TestTracesNames(t *testing.T) {
	t.Parallel()
	c := around(t)
	ada := c.adaC
	// Kai has the same name from now on, and was the teacher of somebody too.
	c.exec("UPDATE employees SET first_name = $1, last_name = 'Gone', preferred_name = 'Quilly' WHERE id = $2::text::bigint", goneWord, c.kai)
	note := func(value, people string) {
		c.exec("INSERT INTO history_changes (employee_id, table_name, row_id, removed, before, people) VALUES ($1::text::bigint, 'jobInfo', 1, false, jsonb_build_object('reportsTo', $2::text), $3::text::jsonb)", c.mei, value, people)
	}
	c.exec("DELETE FROM history_changes")
	note("Quilly Gone", `{"reportsTo":"`+goneID+`"}`)
	note("Quilly Gone", `{"reportsTo":"`+c.kai+`"}`)
	c.exec("INSERT INTO history_changes (employee_id, table_name, row_id, removed, before) SELECT $1::text::bigint, 'jobInfo', 1, false, jsonb_build_object('reportsTo', x) FROM unnest('{Quilly Gone,Quillfeather Gone,Quilly Gone-Berg,Another Name}'::text[]) x", c.mei)
	c.exec("INSERT INTO history_changes (employee_id, table_name, row_id, removed, before) VALUES ($1::text::bigint, 'compensation', 1, false, '{\"comment\":\"Quilly Gone\"}')", c.mei)
	c.erases(goneID, c.all(goneID), "")
	equal(t, "what it says now", c.text("SELECT string_agg(coalesce(before ->> 'reportsTo', before ->> 'comment'), ', ' ORDER BY id) FROM history_changes"),
		"[Redacted], Quilly Gone, [Redacted], [Redacted], Quilly Gone-Berg, Another Name, Quilly Gone")
	equal(t, "the other one", c.value(ada, c.kai, "displayName"), "Quilly Gone")

	// From now on a change has the numbers.
	c.exec("DELETE FROM history_changes")
	ada.want(200, "POST", people+"/"+c.mei+"/tables/jobInfo", `{"date":"2013-01-01","reportsTo":"`+c.kai+`"}`)
	ada.want(200, "DELETE", people+"/"+c.mei+"/tables/jobInfo/"+c.text("SELECT max(id)::text FROM job_rows"), "")
	ada.want(200, "DELETE", people+"/"+c.mei+"/tables/"+c.table+"/"+c.text("SELECT max(id)::text FROM custom_table_rows WHERE employee_id = $1::text::bigint", c.mei), "")
	equal(t, "numbers", c.text("SELECT string_agg(people::text, ' ' ORDER BY id) FROM history_changes"), `{"reportsTo": "`+c.kai+`"} {}`)
}

func TestTracesSave(t *testing.T) {
	t.Parallel()
	c := around(t)
	ada := c.adaC
	c.erases(goneID, c.all(goneID), "")
	me := people + "/" + c.mei
	gone := `"[Redacted]"`
	ada.want(200, "POST", me, fmt.Sprintf(`{%q:%s,"city":"Porto"}`, c.field, gone))
	equal(t, "a field", spaced(c.value(ada, c.mei, c.field), c.value(ada, c.mei, "city")), "[Redacted] Porto")
	row := me + "/tables/" + c.table + "/" + c.text("SELECT max(id)::text FROM custom_table_rows WHERE employee_id = $1::text::bigint", c.mei)
	ada.want(200, "POST", row, fmt.Sprintf(`{%q:%s,"course":"A third"}`, c.col, gone))
	ada.want(200, "POST", row, `{"course":"A fourth"}`)
	equal(t, "a row of a table", c.text("SELECT values ->> $1 FROM custom_table_rows WHERE employee_id = $2::text::bigint", c.col, c.mei), "[Redacted]")
	c.options(ada, "department", "Workshop")
	job := me + "/tables/jobInfo/" + c.text("SELECT max(id)::text FROM job_rows WHERE employee_id = $1::text::bigint", c.mei)
	ada.want(200, "POST", job, `{"department":"Workshop"}`)
	ada.want(200, "POST", job, `{"reportsTo":`+gone+`,"date":"2012-02-01"}`)
	equal(t, "a job", spaced(c.value(ada, c.mei, "supervisor"), c.value(ada, c.mei, "department")), "[Redacted] Workshop")
	ada.want(200, "POST", me, `{"jobTitle":null,"supervisor":`+gone+`}`)
	equal(t, "the profile", c.value(ada, c.mei, "supervisor"), "[Redacted]")
	ada.want(200, "POST", job, `{"reportsTo":"`+c.kai+`"}`)
	equal(t, "another manager", c.value(ada, c.mei, "supervisor"), "Kai Adler")
	ada.want(406, "POST", job, `{"reportsTo":`+gone+`}`)
	kai := people + "/" + c.kai
	ada.want(200, "POST", kai+"/tables/jobInfo/"+c.text("SELECT max(id)::text FROM job_rows WHERE employee_id = $1::text::bigint", c.kai), `{"reportsTo":null}`)
	equal(t, "no manager", c.value(ada, c.kai, "supervisor"), nil)
	ada.want(409, "POST", people, `{"firstName":"New","lastName":"Example","`+c.field+`":`+gone+`}`)
}

func TestTracesReports(t *testing.T) {
	t.Parallel()
	c := around(t)
	c.erases(goneID, c.all(goneID), "")
	const reports = "/api/serenehr/1/reports"
	choices := `"choices":{"fields":["displayName","supervisor","` + c.field + `"],"who":"all"}`
	for path, body := range map[string]string{"/run": `{` + choices + `,"page":1}`, "/export": `{` + choices + `,"language":"en"}`} {
		status, text := c.adaC.try("POST", reports+path, body)
		if status != 200 || !strings.Contains(text, "[Redacted]") || strings.Contains(text, goneWord) || strings.Contains(text, "Quilly") {
			t.Errorf("%s: %d %.1500s", path, status, text)
		}
	}
	equal(t, "the shared list", c.adaC.want(200, "GET", reports+"/lists", "").at("lists", 0, "name"), "Everybody")
}
