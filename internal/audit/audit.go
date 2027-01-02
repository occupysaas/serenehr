// Package audit shows the log of who changed what and who opened sensitive fields. The
// database writes the changes itself: see migration 0008 and 0019.
package audit

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operation on the log.
type Service struct{ DB *pgxpool.Pool }

// Routes adds it. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/log", as(s.list))
}

// subjects are what the interface calls the tables. Tables with dated rows have their name.
var subjects = map[string]string{
	"employees": "employee", "photos": "photo", "list_options": "listOption", "directory_fields": "directory", "company_settings": "settings",
	"holidays": "holiday", "time_off_types": "timeOffType", "time_off_policies": "timeOffPolicy", "time_off_assignments": "timeOffAssignment",
	"time_off_entries": "timeOffEntry", "roles": "role", "role_access": "roleAccess", "role_members": "roleMember", "users": "account",
	"api_tokens": "token", "oidc_links": "signInLink", "approval_rules": "approvalRule", "approvals": "approval", "stand_ins": "standIn", "time_off_requests": "timeOffRequest",
	"away_feeds": "awayFeed", "change_requests": "changeRequest", "saved_lists": "savedList",
	"goals": "goal", "goal_milestones": "goalMilestone", "goal_shares": "goalShare", "goal_comments": "goalComment",
	"employee_files": "employeeFile", "employee_file_categories": "fileCategory",
	"job_openings": "job", "job_teams": "jobTeam",
	"retention_rules": "recordRules", "records": "records", "holds": "hold", "record_requests": "recordRequest",
	"review_rounds": "reviewRound", "review_people": "reviewPerson", "review_papers": "reviewPaper",
	"custom_fields": "customField", "custom_tables": "customTable", "custom_table_fields": "customTableField",
	"notification_preferences": "notificationPreferences",
}

// other are columns that aren't fields of an employee and are worth telling.
var other = map[string]string{
	"starts": "date", "day": "date", "date": "date", "user_id": "account", "password_hash": "password", "administrator": "administrator", "active": "active",
	"email": "email", "name": "name", "label": "name", "type": "type", "sensitive": "sensitive", "required": "required",
	"archived": "archived", "permissions": "permissions", "amount": "amount", "note": "note",
	"ends": "lastDay", "state": "state", "below": "below", "schedule_changed": "schedule",
	"work_week": "workWeek", "away_everyone": "awayEveryone", "away_feeds": "awayFeeds", "shared": "shared", "choices": "choices",
	"title": "goalTitle", "description": "goalText", "text": "goalText", "due": "dueDate", "percent": "progress", "completed_on": "completed", "done_at": "completed", "closed_at": "closed",
	"with_milestones": "milestones", "aligns_with": "alignedWith", "shared_with": "sharedWith",
	"category_id": "category", "share_with_employee": "shared", "is_medical": "medical",
	"status": "state", "department_id": "department", "location_id": "location", "place": "place", "employment_type": "employmentType", "experience": "experience", "compensation": "pay",
	"internal_code": "internalCode", "questions": "questions", "lead_id": "lead", "opening_id": "jobTeam", "active_on": "lastActive", "deleted_at": "deleted",
	"careers": "careers", "company_name": "companyName", "careers_email": "careersEmail",
	"position": "order", "sort_direction": "sortOrder", "section_group": "group",
	"reminders": "reminders", "language": "language",
}

// names turns columns into the names that the interface knows. Custom field names (custom_*)
// are preserved verbatim so both active and archived custom fields appear in the log.
func names(cat *fields.Catalog, subject string, columns []string) []string {
	all := []string{}
	isCustomTable := strings.HasPrefix(subject, "custom_table_")
	for _, column := range columns {
		name := other[column]
		switch {
		case subject == "", subject == "retention_rules", subject == "records", subject == "holds", subject == "record_requests", subject == "role_access", subject == "change_requests", strings.HasPrefix(subject, "review_"):
			name = column
		case subject == "role_members", subject == "api_tokens", subject == "oidc_links", subject == "away_feeds":
			name = ""
		case subject == "custom_tables" && column == "kind":
			name = "type"
		case isCustomTable:
			if column == "date" || strings.HasPrefix(column, "custom_") {
				name = column
			}
		case strings.HasPrefix(column, "custom_"):
			name = column
		}
		if strings.HasPrefix(column, access.FileCategoryPrefix) {
			name = column
		}
		for _, f := range cat.AllIncludingArchived() {
			if !f.Custom && f.Column == column && (f.Table == nil && subject == "employees" || f.Table != nil && f.Table.SQL == subject) {
				name = f.Name
			}
			if f.Custom && f.Name == column {
				name = f.Name
			}
		}
		if name != "" && !slices.Contains(all, name) {
			all = append(all, name)
		}
	}
	return all
}

const (
	pageSize = 100
	// shownPeople is how many people an entry names. A list can open the pay of everyone.
	shownPeople = 5
)

type person struct {
	ID string `json:"id"`
	// Name is nil if the reader may not see it.
	Name *string `json:"name"`
}

type entry struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	By      *string   `json:"by"`
	Action  string    `json:"action"`
	Subject string    `json:"subject"`
	People  []person  `json:"people"`
	Count   int       `json:"peopleCount"`
	Account *string   `json:"account"`
	Label   string    `json:"label"`
	Fields  []string  `json:"fields"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.May(access.ViewLog) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to see the log.")
	}
	q := httpapi.ReadQuery(r)
	who := func(name string) *int64 {
		text := q.Text(name)
		if text == "" {
			return nil
		}
		id, ok := httpapi.ParseID(text)
		if !ok {
			q.Wrong(name, "It must be the id of an employee.")
		}
		return &id
	}
	about, by, kind, cursor := who("employee"), who("by"), q.OneOf("kind", "changes", "views"), q.Cursor("id")
	if err := q.Err(); err != nil {
		return err
	}
	var before *int64
	if cursor != nil {
		before = &cursor.ID
	}
	// Exclude log entries of file categories that are or were medical and that the reader has no access to,
	// directly in SQL so pagination stays accurate.
	hiddenMed := []string{}
	type scopedMed struct {
		Field   string  `json:"field"`
		Allowed []int64 `json:"allowed"`
	}
	scoped := []scopedMed{}
	if !v.User.Administrator {
		medRows, err := s.DB.Query(r.Context(), "SELECT id FROM employee_file_categories WHERE is_medical OR was_medical")
		if err != nil {
			return err
		}
		var cid int64
		if _, err := pgx.ForEachRow(medRows, []any{&cid}, func() error {
			everyone, allowed := v.MedicalCategoryAccess(cid)
			if everyone {
				return nil
			}
			field := access.FileCategoryField(cid)
			if len(allowed) == 0 {
				hiddenMed = append(hiddenMed, field)
			} else {
				scoped = append(scoped, scopedMed{Field: field, Allowed: allowed})
			}
			return nil
		}); err != nil {
			return err
		}
	}
	scopedJSON, err := json.Marshal(scoped)
	if err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), `SELECT l.id, l.at, coalesce(u.name, CASE WHEN l.user_id IS NOT NULL THEN $8 END), l.action, l.subject, l.employees,
			coalesce(a.name, CASE WHEN l.account IS NOT NULL THEN $8 END), l.label, l.fields
		FROM log l LEFT JOIN users u ON u.id = l.user_id LEFT JOIN users a ON a.id = l.account
		WHERE ($1::bigint IS NULL OR l.employees @> ARRAY[$1::bigint] OR l.account = (SELECT user_id FROM employees WHERE id = $1))
			AND ($2::bigint IS NULL OR l.user_id = (SELECT user_id FROM employees WHERE id = $2))
			AND ($3 = '' OR (l.action IN ('view', 'export')) = ($3 = 'views')) AND ($4::bigint IS NULL OR l.id < $4)
			AND NOT (l.fields && $6::text[])
			AND NOT EXISTS (
				SELECT 1 FROM jsonb_array_elements($7::jsonb) AS s
				WHERE (s->>'field') = ANY(l.fields)
					AND NOT (l.employees <@ ARRAY(SELECT (x)::bigint FROM jsonb_array_elements_text(s->'allowed') AS x))
			)
		ORDER BY l.id DESC LIMIT $5`, about, by, kind, before, pageSize+1, hiddenMed, scopedJSON, fields.Redacted)
	if err != nil {
		return err
	}
	ids := []int64{}
	all, err := pgx.AppendRows([]entry{}, rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		var people []int64
		var columns []string
		if err := row.Scan(&e.ID, &e.At, &e.By, &e.Action, &e.Subject, &people, &e.Account, &e.Label, &columns); err != nil {
			return e, err
		}
		e.Fields, e.Count, e.People = names(v.Catalog, e.Subject, columns), len(people), []person{}
		// Whoever looks for someone finds them, also in a long list.
		if about != nil && len(people) > shownPeople && slices.Contains(people, *about) {
			people = append([]int64{*about}, slices.DeleteFunc(people, func(id int64) bool { return id == *about })...)
		}
		for _, id := range people[:min(len(people), shownPeople)] {
			ids = append(ids, id)
			e.People = append(e.People, person{ID: strconv.FormatInt(id, 10)})
		}
		subject := e.Subject
		if mapped, ok := subjects[subject]; ok {
			e.Subject = mapped
		}
		for _, t := range v.Catalog.AllTables() {
			if !t.Custom && t.SQL == subject {
				e.Subject = t.Name
			}
			if t.Custom && t.Name == subject {
				e.Subject = t.Name
			}
		}
		return e, nil
	})
	if err != nil {
		return err
	}
	name := v.Catalog.Find("displayName")
	found, err := employees.Load(r.Context(), s.DB, v, []*fields.Field{name}, ids)
	if err != nil {
		return err
	}
	called := map[string]*string{}
	for _, record := range found {
		called[strconv.FormatInt(record.ID, 10)] = record.Values[name.Name]
	}
	// Entries outlive the people that they are about.
	var here []int64
	if err := s.DB.QueryRow(r.Context(), "SELECT ARRAY(SELECT id FROM employees WHERE id = ANY($1))", ids).Scan(&here); err != nil {
		return err
	}
	gone := fields.Redacted
	for _, id := range ids {
		if !slices.Contains(here, id) {
			called[strconv.FormatInt(id, 10)] = &gone
		}
	}
	for i := range all {
		for j := range all[i].People {
			all[i].People[j].Name = called[all[i].People[j].ID]
		}
	}
	labels := map[string]string{}
	for _, f := range v.Catalog.AllIncludingArchived() {
		if f.Custom {
			labels[f.Name] = f.Label
		}
	}
	for _, t := range v.Catalog.AllTables() {
		if t.Custom {
			labels[t.Name] = t.Label
		}
	}
	links := map[string]string{}
	if len(all) > pageSize {
		all = all[:pageSize]
		links["next"] = q.Next(w, r, httpapi.Cursor{Sort: "id", ID: all[pageSize-1].ID})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"results": all, "labels": labels, "_links": links})
	return nil
}
