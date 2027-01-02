package retention

import (
	"slices"
	"strings"

	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// How a cell is shown.
const (
	plain  = ""
	day    = "day"
	moment = "moment" // in the company's time zone
	yes    = "yes"
	choice = "choice" // one of our own lists, translated as choice.…
	worded = "worded" // translated as the cell's words.…
	// The rest are JSON that is made of fields, which copier.pairs reads.
	earlier = "earlier"
	asked   = "asked"
	custom  = "custom"
	row     = "row"
)

// cell is a value in the copy. label is the key of its translation. from are the columns that it
// shows, those of the sheet's own table without the table's name.
type cell struct {
	name, label, from string
	sql               string // or the first of from
	show, words       string
	keys              map[string]string // or the keys of its words, by value
}

// sheet are the rows of a table in the copy.
type sheet struct {
	kind, name string
	title      string // the key of its translation
	table      string
	source     string // what comes after FROM, where the table is t. Or empty for just that.
	where      string // or empty for the employee's own
	order      string
	cells      []cell
}

const openPaper = "(t.kind = 'self' OR t.kind = 'manager' AND t.done_at IS NOT NULL AND t.set_aside_at IS NULL AND EXISTS (SELECT FROM review_people p WHERE p.round_id = t.round_id AND p.employee_id = t.employee_id AND p.opened_at IS NOT NULL))"

// approvalStates are the words for a request's state.
var approvalStates = map[string]string{"pending": "requestState.requested", "approved": "requestState.approved", "refused": "requestState.denied", "cancelled": "requestState.canceled"}

func named(id string) string {
	return "(SELECT " + fields.Find("displayName").Select() + " FROM employees e WHERE e.id = " + id + ")"
}

var (
	recorded = cell{name: "recordedAt", label: "copy.recordedAt", from: "made_at", show: moment}
	created  = cell{name: "recordedAt", label: "copy.recordedAt", from: "created_at", show: moment}
	changed  = cell{name: "changedAt", label: "copy.changedAt", from: "changed_at", show: moment}
)

func changesOf(kind, where string) sheet {
	return sheet{kind: kind, name: "earlierValues", title: "copy.earlierValues", table: "history_changes", where: "t.employee_id = $1 AND " + where, order: "t.id", cells: []cell{
		changed,
		{name: "removed", label: "copy.removed", from: "removed", show: yes},
		{name: "before", label: "copy.before", from: "before table_name", sql: "jsonb_build_object('table', t.table_name, 'values', t.before)", show: earlier},
	}}
}

func decisionsOf(kind, about string) sheet {
	return sheet{kind: kind, name: "decisions", title: "copy.decisions", table: "approval_decisions", source: "approval_decisions t JOIN approvals a ON a.id = t.approval_id", where: "a.employee_id = $1 AND a.kind = '" + about + "'", order: "t.id", cells: []cell{
		{name: "decidedAt", label: "copy.decidedAt", from: "created_at", show: moment},
		{name: "step", label: "copy.step", from: "step", sql: "t.step + 1"},
		{name: "approved", label: "requestState.approved", from: "approved", show: yes},
		{name: "note", label: "timeOff.note", from: "note"},
	}}
}

// details are columns of employees.
func details(kind string, in func(column string) bool, more ...cell) sheet {
	s := sheet{kind: kind, name: "details", title: "copy.details", table: "employees", source: "employees e", where: "e.id = $1"}
	for _, f := range fields.All {
		if f.Column != "" && f.Table == nil && in(f.Column) {
			s.cells = append(s.cells, ofField(f, f.Name))
		}
	}
	s.cells = append(s.cells, more...)
	return s
}

func ofField(f *fields.Field, name string) cell {
	c := cell{name: name, label: "field." + f.Name, from: f.Column, sql: f.Select()}
	if f.Type == fields.List {
		c.show = choice
	}
	if f.Type == fields.Money {
		c.from += " currency"
	}
	if f.Type == fields.Person {
		c.from += " manager_gone"
	}
	return c
}

// dated is a table of the employee's history.
func dated(kind, name string) sheet {
	t := fields.FindTable(name)
	s := sheet{kind: kind, name: name, title: "table." + name, table: t.SQL, source: t.SQL + " " + t.Alias, where: t.Alias + ".employee_id = $1", order: t.Alias + ".starts, " + t.Alias + ".id"}
	s.cells = []cell{{name: "date", label: "field.date", from: "starts", sql: t.Alias + ".starts", show: day}}
	for _, c := range t.Columns {
		s.cells = append(s.cells, ofField(c.Field, c.Name))
	}
	s.cells = append(s.cells, cell{name: "recordedAt", label: "copy.recordedAt", from: "made_at", sql: t.Alias + ".made_at", show: moment})
	return s
}

// sheets are all tables in the copy. Files and the photo come with it as they are.
var sheets = []sheet{
	details(Profile, func(c string) bool {
		return !slices.Contains(guard.JobColumns, c) && !slices.Contains(guard.VoluntaryColumns, c)
	},
		cell{name: "recordedAt", label: "copy.recordedAt", from: "created_at", sql: "e.created_at", show: moment},
		cell{name: "changedAt", label: "copy.changedAt", from: "changed_at", sql: "e.changed_at", show: moment}),
	dated(Profile, "employmentStatus"),
	changesOf(Profile, "t.table_name = 'employmentStatus'"),
	{kind: Profile, name: "jobTeams", title: "copy.jobTeams", table: "job_teams", source: "job_teams t JOIN job_openings o ON o.id = t.opening_id", order: "o.id", cells: []cell{
		{name: "jobOpening", label: "log.field.goalTitle", from: "opening_id", sql: "o.title"},
	}},
	{kind: Profile, name: "requests", title: "copy.recordRequests", table: "record_requests", order: "t.id", cells: []cell{
		{name: "askedOn", label: "copy.askedOn", from: "asked_on", show: day},
		{name: "copy", label: "copy.copy", from: "copy", show: yes},
		{name: "deletion", label: "copy.deletion", from: "deletion", show: yes},
		{name: "extendedTo", label: "copy.extendedTo", from: "extended_to", show: day},
		{name: "extension", label: "copy.reason", from: "extension"},
		{name: "closedAt", label: "log.field.closed", from: "closed_at", show: moment},
	}},
	details(Job, func(c string) bool { return slices.Contains(guard.JobColumns, c) }),
	dated(Job, "jobInfo"),
	dated(Job, "workWeek"),
	changesOf(Job, "t.table_name IN ('jobInfo', 'workWeek')"),
	{kind: Job, name: "changeRequests", title: "copy.changeRequests", table: "change_requests", source: "change_requests t JOIN approvals a ON a.id = t.approval_id", order: "a.id", cells: []cell{
		{name: "askedAt", label: "copy.askedOn", from: "approvals.created_at", sql: "a.created_at", show: moment},
		{name: "asked", label: "copy.askedFor", from: "fields", show: asked},
		{name: "note", label: "timeOff.note", from: "note"},
		{name: "state", label: "field.status", from: "approvals.state", sql: "a.state", show: worded, keys: approvalStates},
	}},
	decisionsOf(Job, "details"),
	dated(Pay, "compensation"),
	changesOf(Pay, "t.table_name = 'compensation'"),
	{kind: TimeOff, name: "policies", title: "timeOff.policies", table: "time_off_assignments", source: "time_off_assignments t JOIN time_off_types y ON y.id = t.type_id LEFT JOIN time_off_policies p ON p.id = t.policy_id", order: "t.starts, t.type_id", cells: []cell{
		{name: "type", label: "requests.category", from: "type_id", sql: "y.name"},
		{name: "policy", label: "timeOff.policy", from: "policy_id", sql: "p.name"},
		{name: "date", label: "timeOff.date", from: "starts", show: day},
	}},
	{kind: TimeOff, name: "entries", title: "timeOff.entries", table: "time_off_entries", source: "time_off_entries t JOIN time_off_types y ON y.id = t.type_id", order: "t.day, t.id", cells: []cell{
		{name: "type", label: "requests.category", from: "type_id", sql: "y.name"},
		{name: "date", label: "timeOff.date", from: "day", show: day},
		{name: "kind", label: "timeOff.kind", from: "kind", show: worded, words: "entryKind."},
		{name: "amount", label: "log.field.amount", from: "amount"},
		{name: "units", label: "timeOff.units", sql: "y.units", show: worded, words: "timeOff."},
		{name: "from", label: "copy.from", from: "from_day", show: day},
		{name: "to", label: "copy.to", from: "to_day", show: day},
		{name: "hoursWorked", label: "timeOff.hours", from: "hours"},
		{name: "note", label: "timeOff.note", from: "note"},
		created,
	}},
	{kind: TimeOff, name: "requests", title: "requests.title", table: "time_off_requests", source: "time_off_requests t JOIN time_off_types y ON y.id = t.type_id", order: "t.starts, t.id", cells: []cell{
		{name: "type", label: "requests.category", from: "type_id", sql: "y.name"},
		{name: "from", label: "copy.from", from: "starts", show: day},
		{name: "to", label: "copy.to", from: "ends", show: day},
		{name: "days", label: "timeOff.days", from: "time_off_request_days.day time_off_request_days.amount",
			sql: "(SELECT string_agg(to_char(d.day, 'YYYY-MM-DD') || ': ' || d.amount, '; ' ORDER BY d.day) FROM time_off_request_days d WHERE d.request_id = t.id)"},
		{name: "state", label: "field.status", from: "state", show: worded, words: "requestState."},
		{name: "note", label: "timeOff.note", from: "note"},
		{name: "answer", label: "copy.answer", from: "answer"},
		{name: "imported", label: "requests.imported", from: "imported", show: yes},
		created, changed,
	}},
	decisionsOf(TimeOff, "timeOff"),
	{kind: Reviews, name: "goals", title: "goals.title", table: "goals", order: "t.due, t.id", cells: []cell{
		{name: "goal", label: "copy.number", from: "id"},
		{name: "title", label: "log.field.goalTitle", from: "title"},
		{name: "description", label: "goals.description", from: "description"},
		{name: "due", label: "goals.due", from: "due", show: day},
		{name: "percent", label: "goals.progress", from: "percent"},
		{name: "completedOn", label: "log.field.completed", from: "completed_on", show: day},
		{name: "closedAt", label: "log.field.closed", from: "closed_at", show: moment},
		created, changed,
	}},
	{kind: Reviews, name: "milestones", title: "goals.milestones", table: "goal_milestones", order: "t.goal_id, t.id", cells: []cell{
		{name: "goal", label: "copy.number", from: "goal_id"},
		{name: "title", label: "log.field.goalTitle", from: "title"},
		{name: "doneAt", label: "log.field.completed", from: "done_at", show: moment},
		changed,
	}},
	{kind: Reviews, name: "comments", title: "goals.comments", table: "goal_comments", order: "t.goal_id, t.id", cells: []cell{
		{name: "goal", label: "copy.number", from: "goal_id"},
		// Whoever may comment is somebody whom the person sees in the goal too.
		{name: "author", label: "log.by", from: "author_id", sql: "(SELECT coalesce(" + named("(SELECT x.id FROM employees x WHERE x.user_id = u.id)") + ", u.name) FROM users u WHERE u.id = t.author_id)"},
		{name: "text", label: "goals.comment", from: "text"},
		created, changed,
	}},
	{kind: Reviews, name: "reviews", title: "field.reviews", table: "review_papers", source: "review_papers t JOIN review_rounds r ON r.id = t.round_id", where: "t.employee_id = $1 AND " + openPaper, order: "r.starts, t.id", cells: []cell{
		{name: "review", label: "copy.number", from: "id"},
		{name: "round", label: "reviews.round", from: "round_id", sql: "r.name"},
		{name: "kind", label: "timeOff.kind", from: "kind", show: worded, words: "reviewKind."},
		{name: "writer", label: "log.by", from: "writer_id", sql: named("t.writer_id")},
		{name: "begunAt", label: "copy.recordedAt", from: "begun_at", show: moment},
		{name: "finalAt", label: "copy.finalAt", from: "done_at", show: moment},
		{name: "overall", label: "reviews.overall", from: "overall", sql: "r.scale ->> t.overall"},
	}},
	{kind: Reviews, name: "answers", title: "copy.answers", table: "review_answers", source: "review_answers a JOIN review_papers t ON t.id = a.paper_id JOIN review_rounds r ON r.id = t.round_id JOIN review_questions q ON q.id = a.question_id", where: "t.employee_id = $1 AND " + openPaper, order: "t.id, q.position, q.id", cells: []cell{
		{name: "review", label: "copy.number", from: "paper_id", sql: "a.paper_id"},
		{name: "question", label: "copy.question", from: "question_id", sql: "q.text"},
		{name: "text", label: "copy.answer", from: "text", sql: "a.text"},
		{name: "level", label: "copy.level", from: "level", sql: "r.scale ->> a.level"},
	}},
	{kind: Custom, name: "fields", title: "copy.customFields", table: "custom_field_values", order: "t.field_id", cells: []cell{
		{name: "value", label: "copy.value", from: "field_id value", sql: "jsonb_build_object('field', t.field_id, 'value', t.value)", show: custom},
		recorded,
		{name: "changedAt", label: "copy.changedAt", from: "updated_at", show: moment},
	}},
	{kind: Custom, name: "tables", title: "copy.customTables", table: "custom_table_rows", source: "custom_table_rows t JOIN custom_tables c ON c.id = t.table_id", order: "c.position, c.id, t.starts, t.id", cells: []cell{
		{name: "table", label: "copy.table", from: "table_id", sql: "c.label"},
		{name: "date", label: "field.date", from: "starts", show: day},
		{name: "values", label: "copy.value", from: "values", sql: "jsonb_build_object('table', t.table_id, 'values', t.values)", show: row},
		{name: "recordedAt", label: "copy.recordedAt", from: "made_at created_at", sql: "coalesce(t.made_at, t.created_at)", show: moment},
		{name: "changedAt", label: "copy.changedAt", from: "updated_at", show: moment},
	}},
	changesOf(Custom, "t.table_name LIKE 'custom\\_%'"),
	details(Voluntary, func(c string) bool { return slices.Contains(guard.VoluntaryColumns, c) }),
	{kind: Account, name: "account", title: "account.title", table: "users", source: "users t JOIN employees e ON e.user_id = t.id LEFT JOIN notification_preferences n ON n.user_id = t.id", where: "e.id = $1", order: "t.id", cells: []cell{
		{name: "name", label: "account.name", from: "name"},
		{name: "email", label: "log.field.email", from: "email"},
		{name: "active", label: "log.field.active", from: "active", show: yes},
		{name: "administrator", label: "log.field.administrator", from: "administrator", show: yes},
		{name: "roles", label: "copy.roles", from: "role_members.role_id", sql: "(SELECT string_agg(r.name, '; ' ORDER BY r.name) FROM role_members m JOIN roles r ON r.id = m.role_id WHERE m.user_id = t.id)"},
		{name: "language", label: "copy.language", from: "notification_preferences.language", sql: "n.language"},
		{name: "emails", label: "copy.emails", from: "notification_preferences.email", sql: "n.email", show: yes},
		created,
	}},
	{kind: Account, name: "standIns", title: "copy.standIns", table: "stand_ins", order: "t.starts, t.id", cells: []cell{
		{name: "standIn", label: "account.name", from: "stand_in_id", sql: named("t.stand_in_id")},
		{name: "from", label: "copy.from", from: "starts", show: day},
		{name: "to", label: "copy.to", from: "ends", show: day},
	}},
	{kind: Account, name: "savedLists", title: "copy.savedLists", table: "saved_lists", source: "saved_lists t JOIN employees e ON e.user_id = t.owner_id", where: "e.id = $1", order: "t.id", cells: []cell{
		{name: "name", label: "account.name", from: "name"},
		{name: "shared", label: "copy.shared", from: "shared", show: yes},
		changed,
	}},
}

// columns are those that a cell shows, with their table.
func (c *cell) columns(table string) []string {
	all := strings.Fields(c.from)
	for i, column := range all {
		if !strings.Contains(column, ".") {
			all[i] = table + "." + column
		}
	}
	return all
}

// Copied are the columns that are in the copy.
func Copied() []string {
	// The photo, and the files that are shared with the person.
	all := []string{"photos.data", "employee_files.category_id", "employee_files.name", "employee_files.size_bytes", "employee_files.created_at", "employee_file_blobs.data"}
	for _, s := range sheets {
		for _, c := range s.cells {
			all = append(all, c.columns(s.table)...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

const (
	ids     = "a number that only connects rows"
	who     = "who entered, changed or decided something is about somebody else"
	signIn  = "is only for signing in"
	held    = "says that there is a hold"
	tells   = "tells what is somewhere else in the copy"
	working = "is how the program keeps track, and says nothing about the person"
)

// NotCopied says why a column isn't in the copy, or with .* a whole table.
var NotCopied = map[string]string{
	"log.*": "is who opened and changed what, and about other people too",

	"users.password_hash": signIn, "sessions.*": signIn, "api_tokens.*": signIn, "oidc_links.*": signIn, "known_browsers.*": signIn, "away_feeds.*": signIn,

	"hold_people.*": held, "kept_versions.*": held,

	"goal_shares.*":          "who shared a goal with whom is about others",
	"goals.aligns_with":      "is a goal of somebody else",
	"review_papers.note":     "is a note of an earlier manager, for the manager who writes",
	"history_changes.people": "are numbers of other people, whose names are in the values",

	"goals.created_by": who, "goal_milestones.changed_by": who, "history_changes.user_id": who, "time_off_entries.created_by": who, "time_off_requests.created_by": who, "time_off_requests.changed_by": who,
	"approvals.asked_by": who, "approvals.steps": who, "approval_decisions.user_id": who, "employee_files.created_by": who, "record_requests.created_by": who,

	"notification_deliveries.*": tells, "notifications.*": tells, "notification_sent.*": tells, "review_told.*": tells,

	"review_people.*": working, "review_ended.*": working, "review_ended_people.*": working, "time_off_cuts.*": working, "imported_ids.*": working,
	"employees.redacted_at": working, "photos.size": working, "photos.version": working, "goals.with_milestones": working, "review_papers.set_aside_at": working, "review_papers.version": working, "review_papers.last_save": working,
	"time_off_assignments.paid": working, "time_off_assignments.done": working, "time_off_request_days.covered": working, "time_off_request_days.comes_back": working, "approvals.step": working, "approvals.kind": working,
	"approval_decisions.slots": working, "saved_lists.choices": "has fields and choices, never people", "employee_files.original_name": "is what the file was called on somebody's computer", "employee_files.share_with_employee": "only files that are shared are in the copy",
	"employee_files.earlier": "is for how long the file is kept", "record_requests.told_week": working, "record_requests.told_day": working,

	"employees.id": ids, "employees.user_id": ids, "users.id": ids, "users.number": ids, "approvals.id": ids, "approval_decisions.id": ids, "approval_decisions.approval_id": ids, "change_requests.approval_id": ids, "history_changes.id": ids, "history_changes.row_id": ids,
	"job_rows.id": ids, "pay_rows.id": ids, "status_rows.id": ids, "week_rows.id": ids, "custom_table_rows.id": ids, "goal_milestones.id": ids, "goal_comments.id": ids, "time_off_entries.id": ids, "time_off_entries.request_id": ids,
	"time_off_requests.id": ids, "time_off_requests.approval_id": ids, "time_off_requests.replaces": ids, "time_off_request_days.request_id": ids, "stand_ins.id": ids, "saved_lists.id": ids, "saved_lists.owner_id": ids, "employee_files.id": ids,
	"employee_file_blobs.sha256": working, "employee_file_blobs.file_id": ids, "record_requests.id": ids, "role_members.user_id": ids, "notification_preferences.user_id": ids,
	"photos.employee_id": ids, "approvals.employee_id": ids, "change_requests.employee_id": ids, "history_changes.employee_id": ids, "job_rows.employee_id": ids, "pay_rows.employee_id": ids, "status_rows.employee_id": ids, "week_rows.employee_id": ids,
	"custom_field_values.employee_id": ids, "custom_table_rows.employee_id": ids, "goals.employee_id": ids, "goal_milestones.employee_id": ids, "goal_comments.employee_id": ids, "review_papers.employee_id": ids, "time_off_assignments.employee_id": ids,
	"time_off_entries.employee_id": ids, "time_off_requests.employee_id": ids, "stand_ins.employee_id": ids, "employee_files.employee_id": ids, "job_teams.employee_id": ids, "record_requests.employee_id": ids,
}
