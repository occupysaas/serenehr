package retention

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
)

// Where the account of somebody is empty because it was deleted, these readers say [Redacted].
// The others only have numbers, or the column can be empty for another reason. Each column of
// Columns that becomes empty is in one of both lists.
var (
	saysRedacted = map[string]string{
		"history_changes.user_id":     "history.history",
		"goal_comments.author_id":     "goals.comments",
		"employee_files.created_by":   "files.list",
		"time_off_entries.created_by": "timeoff.entries, except for what a policy did",
		"imports.user_id":             "imports.list",
		"review_papers.writer_id":     "reviews.named",
		"log.user_id":                 "audit.list", "log.account": "audit.list", "log.employees": "audit.list",
		"kept_versions.user_id": "retention.versions", "holds.created_by": "retention.holds", "holds.ended_by": "retention.holds", "retention_settings.confirmed_by": "retention.rules",
	}
	saysNothing = map[string]string{
		"goals.created_by":              "nobody is shown it",
		"goal_milestones.changed_by":    "programs get a number",
		"time_off_requests.created_by":  "nobody is shown it",
		"time_off_requests.changed_by":  "programs get a number",
		"approvals.asked_by":            "nobody is shown it",
		"approval_decisions.user_id":    "nobody is shown it",
		"record_requests.created_by":    "nobody is shown it",
		"review_people.writer_id":       "the page asks for another one",
		"review_people.kept_for_id":     "only matters while they are the manager",
		"review_people.opened_to":       "nobody reads it anymore",
		"review_ended.writer_id":        "only counts",
		"review_rounds.created_by":      "nobody is shown it",
		"time_off_schedules.created_by": "nobody is shown it",
		"job_openings.created_by":       "nobody is shown it",
		"job_openings.lead_id":          "the page asks for another one",
	}
)

// columns are the company's own columns that have people: the fields and the columns of tables,
// also archived ones.
const (
	peopleFields  = "(SELECT id, name FROM custom_fields WHERE type = 'employee')"
	peopleColumns = "(SELECT t.id, t.name AS table_name, c.alias FROM custom_table_fields c JOIN custom_tables t ON t.id = c.table_id WHERE c.type = 'employee')"
)

// scrub puts [Redacted] where earlier versions of others have the name of somebody. Newer entries
// have a number next to each name. In older ones the name goes, whoever it was.
func scrub(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE history_changes h SET before = x.before, people = x.people FROM (
			SELECT h.id, jsonb_object_agg(b.key, CASE WHEN p.hit THEN to_jsonb($2::text) ELSE b.value END) AS before,
				h.people - coalesce(array_agg(b.key) FILTER (WHERE p.hit), '{}') AS people
			FROM history_changes h CROSS JOIN jsonb_each(h.before) b CROSS JOIN LATERAL (SELECT coalesce(
					(h.table_name = 'jobInfo' AND b.key = 'reportsTo' OR EXISTS (SELECT FROM `+peopleColumns+` c WHERE c.table_name = h.table_name AND c.alias = b.key))
					AND CASE WHEN h.people IS NULL THEN b.value #>> '{}' IN (SELECT unnest(ARRAY[coalesce(e.preferred_name, e.first_name) || ' ' || e.last_name, e.first_name || ' ' || e.last_name]) FROM employees e WHERE e.id = $1)
						ELSE h.people ->> b.key = $1::bigint::text END, false) AS hit) p
			WHERE h.employee_id <> $1 GROUP BY h.id HAVING bool_or(p.hit)) x
		WHERE h.id = x.id`, id, fields.Redacted)
	return err
}

// unlink puts [Redacted] where others have somebody who is about to be deleted, or takes them out.
func unlink(ctx context.Context, tx pgx.Tx, id int64) error {
	batch := &pgx.Batch{}
	batch.Queue("UPDATE employees SET changed_at = now() WHERE id IN (SELECT employee_id FROM job_rows WHERE manager_id = $1)", id)
	batch.Queue("UPDATE job_rows SET manager_id = NULL, manager_gone = true WHERE manager_id = $1", id)
	batch.Queue("UPDATE custom_field_values v SET value = $2 FROM "+peopleFields+" f WHERE f.id = v.field_id AND v.value = $1::bigint::text", id, fields.Redacted)
	batch.Queue(`UPDATE custom_table_rows r SET values = r.values || (SELECT jsonb_object_agg(c.alias, $2::text) FROM `+peopleColumns+` c WHERE c.id = r.table_id AND r.values ->> c.alias = $1::bigint::text)
		WHERE EXISTS (SELECT FROM `+peopleColumns+` c WHERE c.id = r.table_id AND r.values ->> c.alias = $1::bigint::text)`, id, fields.Redacted)
	batch.Queue(`UPDATE change_requests r SET fields = r.fields || (SELECT jsonb_object_agg(f.name, $2::text) FROM `+peopleFields+` f WHERE r.fields ->> f.name = $1::bigint::text)
		WHERE EXISTS (SELECT FROM `+peopleFields+` f WHERE r.fields ->> f.name = $1::bigint::text)`, id, fields.Redacted)
	// The versions that holds keep have the columns as they are in the tables.
	batch.Queue(`UPDATE kept_versions k SET was = k.was || (SELECT jsonb_object_agg(b.key, $2::text) FROM jsonb_each_text(k.was) b
			WHERE b.key IN ('manager_id', 'shared_with', 'stand_in_id', 'writer_id') AND b.value = $1::bigint::text)
		WHERE k.employee_id <> $1 AND $1::bigint::text IN (k.was ->> 'manager_id', k.was ->> 'shared_with', k.was ->> 'stand_in_id', k.was ->> 'writer_id')`, id, fields.Redacted)
	batch.Queue("UPDATE kept_versions k SET was = jsonb_set(k.was, '{value}', to_jsonb($2::text)) FROM "+peopleFields+` f
		WHERE k.source = 'custom_field_values' AND k.was ->> 'field_id' = f.id::text AND k.was ->> 'value' = $1::bigint::text AND k.employee_id <> $1`, id, fields.Redacted)
	batch.Queue(`UPDATE kept_versions k SET was = jsonb_set(k.was, '{values}', k.was -> 'values' || (SELECT jsonb_object_agg(c.alias, $2::text) FROM `+peopleColumns+` c WHERE k.was ->> 'table_id' = c.id::text AND k.was -> 'values' ->> c.alias = $1::bigint::text))
		WHERE k.source = 'custom_table_rows' AND k.employee_id <> $1 AND EXISTS (SELECT FROM `+peopleColumns+` c WHERE k.was ->> 'table_id' = c.id::text AND k.was -> 'values' ->> c.alias = $1::bigint::text)`, id, fields.Redacted)
	batch.Queue(`UPDATE kept_versions k SET was = jsonb_set(k.was, '{fields}', k.was -> 'fields' || (SELECT jsonb_object_agg(f.name, $2::text) FROM `+peopleFields+` f WHERE k.was -> 'fields' ->> f.name = $1::bigint::text))
		WHERE k.source = 'change_requests' AND k.employee_id <> $1 AND EXISTS (SELECT FROM `+peopleFields+` f WHERE k.was -> 'fields' ->> f.name = $1::bigint::text)`, id, fields.Redacted)
	return tx.SendBatch(ctx, batch).Close()
}

// forget takes an account out of the versions that holds keep of others.
func forget(ctx context.Context, tx pgx.Tx, user string, number int64) error {
	batch := &pgx.Batch{}
	batch.Queue(`UPDATE kept_versions k SET was = k.was || x.found FROM (
			SELECT k.id, jsonb_object_agg(b.key, $2::text) AS found FROM kept_versions k, jsonb_each_text(k.was) b WHERE b.value = $1::text::uuid::text GROUP BY k.id) x
		WHERE x.id = k.id`, user, fields.Redacted)
	batch.Queue(`UPDATE kept_versions SET was = jsonb_set(was, '{steps}', replace((was -> 'steps')::text, '{"id": "' || $1::bigint || '", "kind": "person"}', '{"id": "", "kind": "person"}')::jsonb)
		WHERE source = 'approvals' AND was ? 'steps'`, number)
	return tx.SendBatch(ctx, batch).Close()
}

// unfilter takes somebody's own name, addresses and numbers out of the filters of the lists that
// they shared, which others go on using. A filter that fits more people than them stays.
func unfilter(ctx context.Context, tx pgx.Tx, user string) error {
	_, err := tx.Exec(ctx, `WITH mine AS (
			SELECT DISTINCT lower(btrim(x)) AS word FROM users u LEFT JOIN employees e ON e.user_id = u.id, unnest(ARRAY[u.email, u.name, e.first_name || ' ' || e.last_name, e.preferred_name || ' ' || e.last_name, e.first_name, e.last_name, e.middle_name, e.preferred_name,
				e.employee_number, e.work_email, e.home_email, e.work_phone, e.mobile_phone, e.home_phone, e.linkedin_url, e.address1]) x WHERE u.id = $1 AND btrim(x) <> '')
		UPDATE saved_lists l SET choices = jsonb_set(l.choices, '{filters}', (
			SELECT jsonb_agg(CASE WHEN EXISTS (SELECT FROM mine WHERE mine.word = lower(btrim(f ->> 'contains')) OR mine.word ~ '[@/]' AND position(mine.word IN lower(f ->> 'contains')) > 0) THEN f || jsonb_build_object('contains', $2::text) ELSE f END ORDER BY n)
			FROM jsonb_array_elements(l.choices -> 'filters') WITH ORDINALITY x(f, n)))
		WHERE l.owner_id = $1 AND l.shared AND jsonb_typeof(l.choices -> 'filters') = 'array' AND l.choices -> 'filters' <> '[]'`, user, fields.Redacted)
	return err
}
