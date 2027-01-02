// Package retention knows how long each kind of record about a person is kept, and deletes,
// scrubs and copies them. Nothing here happens by itself: an administrator confirms it.
package retention

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// The kinds of records. Files have one for each category: see FileKind.
const (
	Job       = guard.Job
	Pay       = guard.Pay
	TimeOff   = guard.TimeOff
	Reviews   = guard.Reviews
	Custom    = guard.Custom
	Voluntary = guard.Voluntary
	Account   = "account"
	// Profile is what is left at the end: the name, the number and the status.
	Profile = "profile"
	// Log isn't about one person, and is counted from each entry.
	Log = "log"
	// File is the kind of every category in retention_periods.
	File = guard.File
)

// FileKind is the kind of the files in a category.
func FileKind(category int64) string { return guard.FileKind(category) }

// Category is the one of a kind of files, or 0.
func Category(kind string) int64 {
	text, ok := strings.CutPrefix(kind, File+":")
	if !ok {
		return 0
	}
	id, _ := strconv.ParseInt(text, 10, 64)
	return id
}

// Part is where records of a kind are: some rows of a table, or some columns of employees.
type Part struct {
	Table string
	// Employee is the SQL for whose record a row t is.
	Employee string
	// Where chooses the rows, as SQL, or is empty for all.
	Where string
	// Made is the SQL for the day on which a row t was made, where {x} is the company's day of
	// a moment x. It is empty for what has no such day. Then the day somebody left counts.
	Made string
	// Columns are those of employees that belong to the kind. They become empty.
	Columns []string
	// With is the table whose rows these go with by themselves. They aren't counted.
	With string
	// Quiet rows are deleted, but not counted: there is nothing in them for a person to read.
	Quiet bool
	// Keep says that the rows stay if names are only scrubbed, and Notes are the columns that
	// become empty then.
	Keep  bool
	Notes []string
	// Counted says that the rows are only counted here, and unask takes out of them what goes.
	Counted bool
}

const own = "t.employee_id"

// changes are the earlier values of rows in a table of an employee's history.
func changes(where string) Part {
	return Part{Table: "history_changes", Employee: own, Where: where, Made: "{t.changed_at}"}
}

// Kinds has every kind except files and the log, in the order in which they are
// deleted.
var Kinds = []struct {
	Key   string
	Parts []Part
}{
	{Voluntary, []Part{
		{Table: "employees", Employee: "t.id", Columns: guard.VoluntaryColumns},
		{Table: "photos", Employee: own, Where: "t.size = 'original'"},
		{Table: "photos", Employee: own, Quiet: true},
		{Table: "change_requests", Employee: own, Where: "t.fields ?| '{" + strings.Join(voluntaryNames(), ",") + "}'", Counted: true},
	}},
	{Reviews, []Part{
		{Table: "goals", Employee: own, Made: "{t.created_at}"},
		{Table: "goal_milestones", Employee: own, With: "goals"},
		{Table: "goal_shares", Employee: own, With: "goals"},
		{Table: "goal_comments", Employee: own, Made: "{t.created_at}", With: "goals"},
		{Table: "review_papers", Employee: own, Made: "{coalesce(t.done_at, t.begun_at)}"},
		{Table: "review_answers", Employee: "(SELECT p.employee_id FROM review_papers p WHERE p.id = t.paper_id)", With: "review_papers"},
		{Table: "review_people", Employee: own, Quiet: true},
		{Table: "review_ended", Employee: own, Quiet: true},
		{Table: "review_ended_people", Employee: own, Quiet: true},
	}},
	{Custom, []Part{
		{Table: "custom_field_values", Employee: own, Made: "{t.made_at}"},
		{Table: "custom_table_rows", Employee: own, Made: "coalesce({t.made_at}, t.starts)"},
		changes("t.table_name LIKE 'custom\\_%'"),
	}},
	{TimeOff, []Part{
		{Table: "time_off_entries", Employee: own, Made: "CASE WHEN t.kind IN ('opening', 'returned') OR t.kind IN ('accrued', 'expired', 'reset') AND t.hours IS NULL OR EXISTS (SELECT FROM time_off_requests q WHERE q.id = t.request_id AND q.imported) THEN t.day ELSE {t.created_at} END",
			Keep: true, Notes: []string{"note"}},
		{Table: "time_off_requests", Employee: own, Made: "CASE WHEN t.imported THEN t.ends ELSE {t.created_at} END", Keep: true, Notes: []string{"note", "answer"}},
		{Table: "time_off_request_days", Employee: "(SELECT q.employee_id FROM time_off_requests q WHERE q.id = t.request_id)", With: "time_off_requests", Keep: true},
		{Table: "approvals", Employee: own, Where: "t.kind = 'timeOff'", Quiet: true, Keep: true},
		{Table: "approval_decisions", Employee: "(SELECT a.employee_id FROM approvals a WHERE a.id = t.approval_id)", Where: "EXISTS (SELECT FROM approvals a WHERE a.id = t.approval_id AND a.kind = 'timeOff')",
			With: "approvals", Keep: true, Notes: []string{"note"}},
		{Table: "time_off_assignments", Employee: own, Keep: true},
		{Table: "time_off_cuts", Employee: own, Quiet: true, Keep: true},
	}},
	{Pay, []Part{
		{Table: "pay_rows", Employee: own, Made: "coalesce({t.made_at}, t.starts)", Keep: true, Notes: []string{"comment"}},
		changes("t.table_name = 'compensation'"),
	}},
	{Job, []Part{
		{Table: "employees", Employee: "t.id", Columns: guard.JobColumns},
		{Table: "job_rows", Employee: own, Made: "coalesce({t.made_at}, t.starts)", Keep: true},
		{Table: "week_rows", Employee: own, Made: "coalesce({t.made_at}, t.starts)", Keep: true},
		{Table: "approvals", Employee: own, Where: "t.kind = 'details'", Made: "{t.created_at}"},
		{Table: "approval_decisions", Employee: "(SELECT a.employee_id FROM approvals a WHERE a.id = t.approval_id)", Where: "EXISTS (SELECT FROM approvals a WHERE a.id = t.approval_id AND a.kind = 'details')", With: "approvals"},
		{Table: "change_requests", Employee: own, With: "approvals"},
		changes("t.table_name IN ('jobInfo', 'workWeek')"),
	}},
	{Account, []Part{
		{Table: "users", Employee: "(SELECT e.id FROM employees e WHERE e.user_id = t.id)"},
		{Table: "stand_ins", Employee: own},
		{Table: "role_members", With: "users"},
		{Table: "saved_lists", With: "users"},
		{Table: "sessions", With: "users"},
		{Table: "api_tokens", With: "users"},
		{Table: "oidc_links", With: "users"},
		{Table: "known_browsers", With: "users"},
		{Table: "away_feeds", With: "users"},
		{Table: "notification_preferences", With: "users"},
		{Table: "notification_deliveries", With: "users"},
		{Table: "notifications", With: "users"},
		{Table: "notification_sent", With: "users"},
		{Table: "review_told", With: "users"},
	}},
	{Profile, []Part{
		{Table: "employees", Employee: "t.id", Keep: true},
		{Table: "status_rows", Employee: own, With: "employees", Keep: true, Notes: []string{"comment"}},
		{Table: "history_changes", Employee: own, Where: "t.table_name = 'employmentStatus'", With: "employees"},
		{Table: "imported_ids", Employee: own, With: "employees"},
		{Table: "job_teams", Employee: own, With: "employees"},
		{Table: "hold_people", Employee: own, With: "employees"},
		{Table: "kept_versions", Employee: own, With: "employees"},
		{Table: "record_requests", Employee: own, With: "employees"},
	}},
}

// filePart are the files of every category.
var filePart = Part{Table: "employee_files", Employee: own, Made: "{t.created_at}"}

// tables are the names of all that belong to a kind.
func tables() map[string]bool {
	all := map[string]bool{"employee_files": true, "employee_file_blobs": true, "log": true}
	for _, k := range Kinds {
		for _, p := range k.Parts {
			all[p.Table] = true
		}
	}
	return all
}

// Tables are the names of all tables with records about people, in order.
func Tables() []string { return slices.Sorted(maps.Keys(tables())) }

// Exceptions are the tables that belong to no kind, with the reason.
var Exceptions = map[string]string{
	"schema_migrations":        "is about the server",
	"oidc_attempts":            "has nobody in it, and is gone after minutes",
	"sign_in_attempts":         "only has hashes that nobody can turn back, and is gone after a day",
	"roles":                    "is about the company",
	"role_access":              "is about the company",
	"list_options":             "is about the company",
	"directory_fields":         "is about the company",
	"company_settings":         "is about the company. The guide says to look at the address on the careers page",
	"holidays":                 "is about the company",
	"time_off_types":           "is about the company",
	"time_off_policies":        "is about the company",
	"time_off_schedules":       "is about the company. Who wrote it becomes empty with the account",
	"approval_rules":           "is about the company. Who decides by name has to be passed on first",
	"employee_file_categories": "is about the company",
	"job_openings":             "is about the company. Its lead and writer become empty with the person",
	"custom_fields":            "is about the company",
	"custom_tables":            "is about the company",
	"custom_table_fields":      "is about the company",
	"imports":                  "only has numbers. Who ran it becomes empty with the account",
	"imported_files":           "only has BambooHR's numbers of files, so that they don't come twice",
	"review_rounds":            "is about the company. Who made it becomes empty with the account",
	"review_questions":         "is about the company",
	"erased":                   "is what was deleted, with numbers only, so that it doesn't come back",
	"erased_sources":           "is what was deleted, with numbers only, so that it doesn't come back",
	"holds":                    "is about the company. Who made it becomes empty with the account",
	"retention_settings":       "is about the company. Who confirmed the rules becomes empty with the account",
	"retention_periods":        "is about the company",
}

// Columns says for each column of the tables above that can have a person's number, or the one of
// an account, what becomes of it when that person is deleted.
var Columns = map[string]string{
	"employees.user_id": "the account goes before",
	"users.id":          "is the account",

	"photos.employee_id": "whose it is", "goals.employee_id": "whose it is", "goal_milestones.employee_id": "whose it is", "goal_shares.employee_id": "whose it is", "goal_comments.employee_id": "whose it is",
	"review_papers.employee_id": "whose it is", "review_people.employee_id": "whose it is", "review_ended.employee_id": "whose it is", "review_ended_people.employee_id": "whose it is",
	"custom_field_values.employee_id": "whose it is", "custom_table_rows.employee_id": "whose it is", "history_changes.employee_id": "whose it is", "time_off_entries.employee_id": "whose it is",
	"time_off_requests.employee_id": "whose it is", "time_off_assignments.employee_id": "whose it is", "time_off_cuts.employee_id": "whose it is", "approvals.employee_id": "whose it is",
	"pay_rows.employee_id": "whose it is", "job_rows.employee_id": "whose it is", "week_rows.employee_id": "whose it is", "status_rows.employee_id": "whose it is", "change_requests.employee_id": "whose it is",
	"stand_ins.employee_id": "whose it is", "imported_ids.employee_id": "whose it is", "job_teams.employee_id": "whose it is", "employee_files.employee_id": "whose it is",
	"sessions.user_id": "whose it is", "api_tokens.user_id": "whose it is", "oidc_links.user_id": "whose it is", "known_browsers.user_id": "whose it is", "away_feeds.user_id": "whose it is", "role_members.user_id": "whose it is",
	"notification_preferences.user_id": "whose it is", "notification_deliveries.user_id": "whose it is", "notifications.user_id": "whose it is", "notification_sent.user_id": "whose it is", "review_told.user_id": "whose it is",

	"kept_versions.employee_id": "whose it is", "kept_versions.was": "becomes [Redacted] where it names them", "kept_versions.user_id": "becomes empty",
	"hold_people.employee_id": "whose it is", "record_requests.employee_id": "whose it is", "record_requests.created_by": "becomes empty", "notifications.about_id": "the message goes with them", "hold_people.hold_id": "is a hold",
	"goals.aligns_with": "is a goal", "goal_milestones.goal_id": "is a goal", "goal_shares.goal_id": "is a goal", "goal_comments.goal_id": "is a goal",
	"review_papers.round_id": "is a round", "review_people.round_id": "is a round", "review_ended.round_id": "is a round", "review_ended_people.round_id": "is a round", "review_told.round_id": "is a round",
	"review_answers.paper_id": "is a review", "review_answers.question_id": "is a question", "custom_field_values.field_id": "is a field", "custom_table_rows.table_id": "is a table",
	"time_off_entries.type_id": "is a type", "time_off_entries.request_id": "is a request", "time_off_requests.type_id": "is a type", "time_off_requests.approval_id": "is an approval", "time_off_request_days.request_id": "is a request",
	"approval_decisions.approval_id": "is an approval", "change_requests.approval_id": "is an approval", "time_off_assignments.type_id": "is a type", "time_off_assignments.policy_id": "is a policy", "time_off_cuts.type_id": "is a type",
	"history_changes.row_id": "is a row", "pay_rows.reason_id": "is a list option", "job_rows.job_title_id": "is a list option", "job_rows.department_id": "is a list option", "job_rows.division_id": "is a list option",
	"job_rows.location_id": "is a list option", "status_rows.status_id": "is a list option", "status_rows.termination_reason_id": "is a list option", "role_members.role_id": "is a role", "job_teams.opening_id": "is a job opening",
	"employee_files.category_id": "is a category", "employee_files.earlier": "are categories", "employee_file_blobs.file_id": "is a file",
	"notification_deliveries.approval_id": "is an approval, and the message goes with it", "notifications.approval_id": "is an approval, and the message goes with it",
	"notifications.delivery_id": "is a message", "notification_sent.delivery_id": "is a message", "notification_sent.message_id": "is made up for an email",
	"notification_deliveries.entity_id": "is a request or a round", "notifications.entity_id": "is a request or a round",
	"saved_lists.choices": "has fields and choices, never people",

	"job_rows.manager_id":              "becomes [Redacted] for who reported to them",
	"custom_field_values.value":        "becomes [Redacted] if it names them",
	"custom_table_rows.values":         "becomes [Redacted] where it names them",
	"history_changes.before":           "becomes [Redacted] where it names them",
	"history_changes.people":           "their number goes",
	"approvals.steps":                  "who decides by name is passed on first",
	"change_requests.fields":           "has values of the person whose request it is",
	"goal_shares.shared_with":          "the goal isn't shared with them anymore",
	"stand_ins.stand_in_id":            "nobody stands in anymore",
	"saved_lists.owner_id":             "shared ones pass to the administrator",
	"review_people.writer_id":          "becomes empty, and somebody decides who writes",
	"review_people.kept_for_id":        "becomes empty",
	"review_people.opened_to":          "becomes empty",
	"review_papers.writer_id":          "becomes empty, and final ones stay with whom they are about",
	"review_ended.writer_id":           "becomes empty",
	"notification_deliveries.about_id": "the message goes with them",
	"notification_deliveries.link":     "the message goes with them",
	"notifications.link":               "the message goes with them",
	"goals.created_by":                 "becomes empty", "goal_milestones.changed_by": "becomes empty", "goal_comments.author_id": "becomes empty", "history_changes.user_id": "becomes empty",
	"time_off_entries.created_by": "becomes empty", "time_off_requests.created_by": "becomes empty", "time_off_requests.changed_by": "becomes empty", "approvals.asked_by": "becomes empty",
	"approval_decisions.user_id": "becomes empty", "employee_files.created_by": "becomes empty",
	"log.user_id": "stays, and shows as [Redacted]", "log.employees": "stays, and shows as [Redacted]", "log.account": "stays, and shows as [Redacted]",
}

// Unkept are the tables of people whose earlier versions a hold doesn't keep, with the reason.
var Unkept = map[string]string{
	"history_changes":          "is itself what was there before, and nobody can change it",
	"review_answers":           "is kept with its review, once that is final",
	"review_people":            "is who was asked to write, and the log has who decided that",
	"review_ended":             "is worked out when a round ends",
	"review_ended_people":      "is worked out when a round ends",
	"time_off_cuts":            "is worked out",
	"employee_file_blobs":      "can't change, and the file can't be deleted",
	"imported_ids":             "only has numbers",
	"job_teams":                "is about a job opening",
	"hold_people":              "is the hold",
	"kept_versions":            "is what was kept",
	"record_requests":          "is a request, and only its state changes",
	"log":                      "can't change",
	"users":                    "has nothing that can be changed except the password",
	"role_members":             "is what an account may do, and is in the log",
	"saved_lists":              "has fields and choices, never people",
	"sessions":                 "is signing in",
	"api_tokens":               "is signing in",
	"oidc_links":               "is signing in",
	"known_browsers":           "is signing in",
	"away_feeds":               "is signing in",
	"notification_preferences": "is a setting",
	"notification_deliveries":  "tells what is somewhere else",
	"notifications":            "tells what is somewhere else",
	"notification_sent":        "tells what is somewhere else",
	"review_told":              "tells what is somewhere else",
}

// partsOf are the parts of a kind.
func partsOf(kind string) []Part {
	if Category(kind) != 0 {
		return []Part{filePart}
	}
	at := slices.IndexFunc(Kinds, func(k struct {
		Key   string
		Parts []Part
	}) bool {
		return k.Key == kind
	})
	if at < 0 {
		return nil
	}
	return Kinds[at].Parts
}
