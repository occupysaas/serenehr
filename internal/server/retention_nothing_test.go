package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/retention"
)

const (
	goneID     = "730912845"
	goneNumber = "840912377"
	goneWord   = "Quillfeather"
)

// gone fills every table for one person, who left in 2015 and did things for others, and returns
// the id of the account. Every text about the person has an unusual word.
func (a *archive) gone() string {
	a.t.Helper()
	ada := a.adaC
	mei := a.hire(ada, "Mei", "Tanaka", "")
	a.link(ada, mei, "mei@example.com")
	a.exec("ALTER TABLE employees ALTER id RESTART WITH " + goneID)
	a.exec("ALTER TABLE users ALTER number RESTART WITH " + goneNumber)
	a.addUser("quillfeather@example.com", "Quillfeather Gone", false)
	a.options(ada, "jobTitle", "Mechanic")
	id := a.hire(ada, goneWord, "Gone", `,"hireDate":"2010-01-01","jobTitle":"Mechanic"`+paid)
	a.link(ada, id, "quillfeather@example.com")
	a.exec("UPDATE employees SET (employee_number, middle_name, preferred_name, pronouns, birth_date, gender, marital_status, work_email, home_email, work_phone, work_extension, mobile_phone, home_phone, linkedin_url, address1, address2, city, state, zipcode, country, original_hire_date) = ($2, $2, $2, $2, '1980-01-01', $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, $2, '2010-01-01') WHERE id = $1::text::bigint", id, goneWord)
	ada.want(201, "POST", people+"/"+id+"/photo", inJSON(picture(a.t, 300, 300)))
	general := categoryIDBySlug(a.t, ada, "general")
	_, _ = uploadMultipart(a.t, ada, "/api/serenehr/1/employees/"+id+"/files", general, goneWord+".pdf", "yes", []byte(goneWord), 201)
	types := ada.want(201, "POST", "/api/serenehr/1/time-off/types", `{"name":"Vacation","units":"days"}`).at("id").(string)
	policy := ada.want(201, "POST", "/api/serenehr/1/time-off/types/"+types+"/policies", `{"name":"Full-time","kind":"manual"}`).at("id").(string)
	ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Shirt","type":"text","tab":1,"section":1}`)
	ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Courses","type":"grid","tab":1,"columns":[{"name":"Course","type":"text"}]}`)
	round := addRound(ada, "A round", form)
	round = strings.TrimPrefix(round, roundsPath+"/")

	// $1 is the person, $2 the word, $3 somebody else.
	for _, sql := range []string{
		"UPDATE pay_rows SET comment = $2 WHERE employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO week_rows (employee_id, starts, hours) SELECT $1::text::bigint, '2010-01-01', '8,8,8,8,8,0,0' WHERE $2 <> $3",
		"INSERT INTO history_changes (employee_id, table_name, row_id, removed, before) SELECT $1::text::bigint, x, 1, false, jsonb_build_object('comment', $2::text) FROM unnest('{jobInfo,compensation,employmentStatus,workWeek,custom_table_courses}'::text[]) x WHERE $3 <> ''",
		"INSERT INTO custom_field_values (employee_id, field_id, value) SELECT $1::text::bigint, id, $2 FROM custom_fields WHERE $3 <> ''",
		"INSERT INTO custom_table_rows (employee_id, table_id, values) SELECT $1::text::bigint, id, jsonb_build_object('course', $2::text) FROM custom_tables WHERE $3 <> ''",
		"INSERT INTO time_off_assignments (employee_id, type_id, policy_id) SELECT $1::text::bigint, " + types + ", " + policy + " WHERE $2 <> $3",
		"INSERT INTO time_off_cuts (employee_id, type_id, day, reset) SELECT $1::text::bigint, " + types + ", '2014-01-01', false WHERE $2 <> $3",
		"INSERT INTO approvals (kind, employee_id, asked_by, steps, state) SELECT k, $1::text::bigint, e.user_id, '[{\"all\":false,\"approvers\":[{\"kind\":\"manager\",\"id\":\"\"}]}]', 'approved' FROM employees e, unnest('{timeOff,details}'::text[]) k WHERE e.id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO approval_decisions (approval_id, step, slots, approved, note) SELECT id, 0, '{0}', true, $2 FROM approvals WHERE employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO change_requests (approval_id, employee_id, fields, note) SELECT id, employee_id, jsonb_build_object('city', $2::text), $2 FROM approvals WHERE kind = 'details' AND employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO time_off_requests (employee_id, type_id, approval_id, state, starts, ends, note, answer) SELECT employee_id, " + types + ", id, 'approved', '2014-06-02', '2014-06-03', $2, $2 FROM approvals WHERE kind = 'timeOff' AND employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO time_off_request_days (request_id, day, amount) SELECT id, '2014-06-02', 1 FROM time_off_requests WHERE employee_id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, note) SELECT $1::text::bigint, " + types + ", '2014-01-01', 'adjustment', 5, $2 WHERE $3 <> ''",
		"INSERT INTO goals (employee_id, title, description, due, with_milestones) SELECT $1::text::bigint, $2, $2, '2014-12-31', true WHERE $3 <> ''",
		"INSERT INTO goal_milestones (goal_id, employee_id, title) SELECT id, employee_id, $2 FROM goals WHERE employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO goal_shares (goal_id, employee_id, shared_with) SELECT id, employee_id, $3::text::bigint FROM goals WHERE employee_id = $1::text::bigint AND $2 <> ''",
		"INSERT INTO goal_comments (goal_id, employee_id, author_id, text) SELECT g.id, g.employee_id, e.user_id, $2 FROM goals g JOIN employees e ON e.id = g.employee_id WHERE e.id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO review_people (round_id, employee_id) SELECT " + round + ", x::bigint FROM unnest(ARRAY[$1::text, $3::text]) x WHERE $2 <> ''",
		"INSERT INTO review_papers (round_id, employee_id, kind, writer_id, done_at) SELECT " + round + ", $1::text::bigint, 'self', $1::text::bigint, '2014-12-31'::timestamptz WHERE $2 <> $3",
		"INSERT INTO review_papers (round_id, employee_id, kind, writer_id, done_at) SELECT " + round + ", $3::text::bigint, 'note', $1::text::bigint, '2014-12-31'::timestamptz WHERE $2 <> ''",
		"INSERT INTO review_papers (round_id, employee_id, kind, writer_id) SELECT " + round + ", $3::text::bigint, 'manager', $1::text::bigint WHERE $2 <> ''",
		"INSERT INTO review_answers (paper_id, question_id, text) SELECT p.id, (SELECT min(id) FROM review_questions), $2 FROM review_papers p WHERE p.employee_id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO review_ended_people SELECT " + round + ", $1::text::bigint, false WHERE $2 <> $3",
		"INSERT INTO review_ended (round_id, employee_id, kind, writer_id, begun, done) SELECT " + round + ", x::bigint, 'note', $1::text::bigint, true, true FROM unnest(ARRAY[$1::text, $3::text]) x WHERE $2 <> ''",
		"INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) SELECT a::bigint, b::bigint, '2014-01-01', '2014-01-02' FROM (VALUES ($1::text, $3::text), ($3::text, $1::text)) x(a, b) WHERE $2 <> ''",
		"INSERT INTO imported_ids (site, kind, source, ours, employee_id) SELECT 'acme', 'person', '77', $1::text, $1::text::bigint WHERE $2 <> $3",
		"WITH o AS (INSERT INTO job_openings (title, place, employment_type, active_on, lead_id) SELECT 'Mechanic', 1, 'Full-Time', '2014-01-01', $1::text::bigint WHERE $2 <> $3 RETURNING id) INSERT INTO job_teams SELECT id, $1::text::bigint FROM o",
		"INSERT INTO record_requests (employee_id, copy, deletion, asked_on, extension) SELECT $1::text::bigint, true, true, '2026-01-01', $2 WHERE $3 <> ''",
		"WITH h AS (INSERT INTO holds (name, ended_at) SELECT 'Over', now() WHERE $2 <> $3 RETURNING id) INSERT INTO hold_people SELECT id, $1::text::bigint FROM h",
		"INSERT INTO kept_versions (employee_id, source, was, removed) SELECT $1::text::bigint, 'goals', jsonb_build_object('title', $2::text), false WHERE $3 <> ''",
		// The account.
		"INSERT INTO role_members SELECT r.id, e.user_id FROM roles r, employees e WHERE r.name = 'HR' AND e.id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO saved_lists (owner_id, name, shared, choices) SELECT user_id, $2, false, '{}' FROM employees WHERE id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO api_tokens (user_id, name, token_hash) SELECT user_id, $2, 'made up' FROM employees WHERE id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO sessions (token_hash, user_id, expires_at) SELECT 'made up', user_id, now() FROM employees WHERE id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO oidc_links (issuer, subject, user_id) SELECT 'https://id.example.com', $2, user_id FROM employees WHERE id = $1::text::bigint AND $3 <> ''",
		"INSERT INTO known_browsers (user_id, hash) SELECT user_id, 'made up' FROM employees WHERE id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO away_feeds (user_id, secret_hash, team, language) SELECT user_id, 'made up', false, 'en' FROM employees WHERE id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO notification_preferences (user_id, language) SELECT user_id, 'de' FROM employees WHERE id = $1::text::bigint AND $2 <> $3 ON CONFLICT DO NOTHING",
		"INSERT INTO review_told (round_id, user_id, what) SELECT " + round + ", user_id, 'reviewDue' FROM employees WHERE id = $1::text::bigint AND $2 <> $3",
		// Messages to them, and about them to somebody else.
		"INSERT INTO notification_deliveries (kind, user_id, link) SELECT 'deadline', user_id, '/people?employee=' || $1::text FROM employees WHERE id IN ($1::text::bigint, $3::text::bigint) AND $2 <> ''",
		"INSERT INTO notification_deliveries (kind, approval_id, link) SELECT 'approvalWaiting', id, '/approvals' FROM approvals WHERE employee_id = $1::text::bigint AND $2 <> $3",
		"INSERT INTO notifications (delivery_id, user_id, kind, link) SELECT id, user_id, 'deadline', link FROM notification_deliveries WHERE user_id IS NOT NULL AND $1 <> $2 AND $2 <> $3",
		"INSERT INTO notification_sent (delivery_id, user_id, message_id) SELECT id, user_id, 'made up' FROM notification_deliveries WHERE user_id IS NOT NULL AND $1 <> $2 AND $2 <> $3",
	} {
		if _, err := a.db.Exec(a.t.Context(), sql, id, goneWord, mei); err != nil {
			a.t.Fatalf("%s: %v", sql, err)
		}
	}
	a.leaves(id, "2015-01-01")
	a.exec("UPDATE status_rows SET comment = $1", goneWord)
	a.exec("INSERT INTO job_rows (employee_id, starts, manager_id) VALUES ($1::text::bigint, '2012-01-01', $2::text::bigint)", mei, id)
	a.old()
	return a.text("SELECT user_id::text FROM employees WHERE id = $1::text::bigint", id)
}

// mentions are the tables that have one of these texts somewhere, with how many rows.
func (s *site) mentions(words ...string) map[string]int {
	s.t.Helper()
	all := map[string]int{}
	for _, table := range strings.Fields(s.text("SELECT string_agg(tablename, ' ') FROM pg_tables WHERE schemaname = 'public'")) {
		var n int
		if err := s.db.QueryRow(s.t.Context(), "SELECT count(*) FROM "+table+" t WHERE to_jsonb(t)::text ILIKE ANY (SELECT '%' || unnest($1::text[]) || '%')", words).Scan(&n); err != nil {
			s.t.Fatal(err)
		}
		if n > 0 {
			all[table] = n
		}
	}
	return all
}

// searched is everything that would tell who somebody was.
func searched(user string) []string {
	return []string{goneID, goneNumber, user, strings.ReplaceAll(user, "-", ""), goneWord}
}

func TestEraseLeavesNothing(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	a.us()
	user := a.gone()
	before := a.mentions(searched(user)...)
	// Otherwise the test wouldn't notice what a table keeps.
	for _, table := range retention.Tables() {
		if before[table] == 0 && !slices.Contains([]string{"employee_file_blobs", "review_answers", "time_off_request_days", "approval_decisions"}, table) {
			t.Errorf("the test has nothing in %s", table)
		}
	}
	a.day("2050-01-01")
	a.erases(goneID, a.all(goneID), "")
	left := a.mentions(searched(user)...)
	equal(t, "where there is something left", fmt.Sprint(left), fmt.Sprintf("map[erased:1 log:%d]", left["log"]))
	equal(t, "what others wrote or got", a.text("SELECT (SELECT count(*) FROM review_papers) || ' ' || (SELECT count(*) FROM job_rows WHERE manager_gone) || ' ' || (SELECT count(*) FROM job_openings) || ' ' || (SELECT count(*) FROM review_ended)"), "1 1 1 1")
	equal(t, "files and the rest without owner", a.text("SELECT (SELECT count(*) FROM employee_file_blobs) || ' ' || (SELECT count(*) FROM review_answers) || ' ' || (SELECT count(*) FROM time_off_request_days) || ' ' || (SELECT count(*) FROM approval_decisions) || ' ' || (SELECT count(*) FROM notifications)"), "0 0 0 0 0")
}
