package retention

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Standing is how it is with one kind of a person's records.
type Standing struct {
	Kind string `json:"kind"`
	// Count is how much would go, and Rows how much there is. They differ if only names are
	// scrubbed.
	Count int `json:"count"`
	Rows  int `json:"rows"`
	// Kept says that facts without a name stay.
	Kept bool `json:"kept"`
	// Made is the day of the latest record, if the kind has one.
	Made string `json:"made"`
	// Required and Due are the days from which the law doesn't ask for it, and from which the
	// company doesn't keep it. Both are empty for somebody who works here, and without rules.
	Required string `json:"required"`
	Due      string `json:"due"`
}

// Person is somebody with all kinds of records that there are about them.
type Person struct {
	ID   int64
	Name string
	// Left is the day on which they left, or empty for somebody who works here.
	Left     string
	Redacted bool
	Held     bool
	user     string
	// requests are what they asked for, and until when.
	requests string
	Kinds    []Standing
}

// find returns the standing of a kind, or nil.
func (p *Person) find(kind string) *Standing {
	for i := range p.Kinds {
		if p.Kinds[i].Kind == kind {
			return &p.Kinds[i]
		}
	}
	return nil
}

// isDue says whether a kind has something that is due on a day.
func (p *Person) isDue(s *Standing, today string) bool {
	return !p.Redacted && s != nil && s.Count > 0 && s.Due != "" && s.Due <= today
}

// due are the kinds that are due.
func (p *Person) due(today string) []string {
	all := []string{}
	for i := range p.Kinds {
		if p.isDue(&p.Kinds[i], today) {
			all = append(all, p.Kinds[i].Kind)
		}
	}
	return all
}

// counting is the SQL that counts every part: kind, employee, rows, what would go, whether facts
// stay, latest day.
func counting(zone, action string) string {
	var all []string
	for _, k := range Kinds {
		for _, p := range k.Parts {
			if p.Quiet || p.Employee == "" || k.Key == Profile || p.With != "" && p.Made == "" && (action != Redact || len(p.Notes) == 0) || p.Table == "employees" && p.Columns == nil {
				continue
			}
			made := "NULL::date"
			if p.Made != "" {
				made = guard.Days(p.Made, zone)
			}
			there, goes, stays := "count(*)", "count(*)", "false"
			var where []string
			if p.Columns != nil {
				where = append(where, "num_nonnulls(t."+strings.Join(p.Columns, ", t.")+") > 0")
			}
			if action == Redact && p.Keep {
				goes, stays = "0", "true"
				if len(p.Notes) > 0 {
					goes = "count(*) FILTER (WHERE " + notes(p) + ")"
				}
			}
			if p.With != "" {
				// A note that stays would be there for good.
				there = "0"
				if len(p.Notes) == 0 || action != Redact || !p.Keep {
					goes = "0"
				}
			}
			if p.Where != "" {
				where = append(where, p.Where)
			}
			where = append(where, "("+p.Employee+") = ANY($1)")
			all = append(all, fmt.Sprintf("SELECT '%s' AS kind, (%s) AS employee, %s AS there, %s AS goes, %s AS stays, max(%s) AS made FROM %s t WHERE %s GROUP BY 2",
				k.Key, p.Employee, there, goes, stays, made, p.Table, strings.Join(where, " AND ")))
		}
	}
	return "SELECT kind, employee, sum(there)::integer, sum(goes)::integer, bool_or(stays), coalesce(to_char(max(made), 'YYYY-MM-DD'), '') FROM (" + strings.Join(all, " UNION ALL ") + ") x GROUP BY kind, employee"
}

// notes is the SQL that says whether a row t has something in its columns for notes.
func notes(p Part) string {
	var all []string
	for _, c := range p.Notes {
		all = append(all, "coalesce(t."+c+", '') <> ''")
	}
	return strings.Join(all, " OR ")
}

// loader reads how it is with people.
type loader struct {
	db       querier
	today    string
	zone     string
	action   string
	rules    *Rules
	counting string
}

// load reads them: these people, or all who left.
func (l *loader) load(ctx context.Context, ids []int64) ([]*Person, error) {
	// Whoever is going to start again hasn't left for good.
	left := "CASE WHEN NOT EXISTS (SELECT FROM status_rows n JOIN list_options o ON o.id = n.status_id WHERE n.employee_id = e.id AND n.starts > $1::date AND NOT o.ends) THEN " + fields.Find("terminationDate").Select() + " END"
	rows, err := l.db.Query(ctx, "SELECT e.id, "+fields.Find("displayName").Select()+", coalesce("+left+", ''), e.redacted_at IS NOT NULL, on_hold(e.id), coalesce(e.user_id::text, ''), (SELECT coalesce(string_agg(concat_ws(' ', q.id, q.copy, q.deletion, q.extended_to, q.closed_at), ',' ORDER BY q.id), '') FROM record_requests q WHERE q.employee_id = e.id) FROM "+fields.From+
		" WHERE CASE WHEN $2::bigint[] IS NULL THEN "+left+" IS NOT NULL AND e.redacted_at IS NULL ELSE e.id = ANY($2) END ORDER BY 3, 2, 1", l.today, ids)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Person, error) {
		p := &Person{}
		return p, row.Scan(&p.ID, &p.Name, &p.Left, &p.Redacted, &p.Held, &p.user, &p.requests)
	})
	if err != nil || len(all) == 0 {
		return all, err
	}
	by := map[int64]*Person{}
	found := make([]int64, len(all))
	for i, p := range all {
		by[p.ID], found[i] = p, p.ID
	}
	standings := map[int64]map[string]Standing{}
	add := func(id int64, s Standing) {
		if standings[id] == nil {
			standings[id] = map[string]Standing{}
		}
		if was, ok := standings[id][s.Kind]; ok {
			s = Standing{s.Kind, s.Count + was.Count, s.Rows + was.Rows, s.Kept || was.Kept, max(s.Made, was.Made), max(s.Required, was.Required), max(s.Due, was.Due)}
		}
		standings[id][s.Kind] = s
	}
	dated := func(p *Person, s Standing, period Period) Standing {
		if p.Left != "" && l.rules.Confirmed {
			s.Required, s.Due = guard.Until(p.Left, s.Made, period.Required), guard.Until(p.Left, s.Made, period.Kept)
		}
		return s
	}
	if l.counting == "" {
		l.counting = counting(l.zone, l.action)
	}
	if rows, err = l.db.Query(ctx, l.counting, found); err != nil {
		return nil, err
	}
	var id int64
	var s Standing
	if _, err = pgx.ForEachRow(rows, []any{&s.Kind, &id, &s.Rows, &s.Count, &s.Kept, &s.Made}, func() error {
		if s.Rows > 0 {
			add(id, dated(by[id], s, l.rules.Periods[s.Kind]))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// The profile counts from the day on which somebody last wrote down that they came or left.
	written := map[int64]string{}
	if rows, err = l.db.Query(ctx, "SELECT employee_id, to_char(max(made), 'YYYY-MM-DD') FROM (SELECT t.employee_id, "+guard.Days("{t.made_at}", l.zone)+" AS made FROM status_rows t WHERE t.employee_id = ANY($1)"+
		" UNION ALL SELECT t.employee_id, "+guard.Days("{t.changed_at}", l.zone)+" FROM history_changes t WHERE t.employee_id = ANY($1) AND t.table_name = 'employmentStatus') x WHERE made IS NOT NULL GROUP BY 1", found); err != nil {
		return nil, err
	}
	var made string
	if _, err = pgx.ForEachRow(rows, []any{&id, &made}, func() error { written[id] = made; return nil }); err != nil {
		return nil, err
	}
	// Every file has the longest periods of the categories that it was in.
	if rows, err = l.db.Query(ctx, `SELECT employee_id, category_id, earlier, count(*), to_char(max((created_at AT TIME ZONE $2)::date), 'YYYY-MM-DD')
		FROM employee_files WHERE employee_id = ANY($1) GROUP BY 1, 2, 3`, found, l.zone); err != nil {
		return nil, err
	}
	var in int64
	var earlier []int64
	var files Standing
	if _, err = pgx.ForEachRow(rows, []any{&id, &in, &earlier, &files.Count, &files.Made}, func() error {
		files.Kind, files.Rows = FileKind(in), files.Count
		period := l.rules.Periods[files.Kind]
		for _, c := range earlier {
			period = period.longer(l.rules.Periods[FileKind(c)])
		}
		add(id, dated(by[id], files, period))
		return nil
	}); err != nil {
		return nil, err
	}
	order := l.rules.kinds()
	for _, p := range all {
		// The profile goes last, and not before the history of jobs would.
		last := dated(p, Standing{Kind: Profile, Count: 1, Rows: 1, Kept: l.action == Redact, Made: written[p.ID]}, l.rules.Periods[Job])
		for _, kind := range order {
			s, ok := standings[p.ID][kind]
			if !ok {
				continue
			}
			last.Required, last.Due = max(last.Required, s.Required), max(last.Due, s.Due)
			p.Kinds = append(p.Kinds, s)
		}
		if p.Redacted {
			last.Count = 0
		}
		p.Kinds = append(p.Kinds, last)
	}
	return all, nil
}

// seen is a short text that changes with anything that decides whether records may go.
func (p *Person) seen(rules *Rules, more ...any) string {
	text, _ := json.Marshal([]any{p.ID, p.Name, p.Left, p.Redacted, p.Held, p.user != "", p.requests, p.Kinds, rules.Version, more})
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:8])
}

// moreDue are the people who have something due with other periods and nothing now.
func moreDue(now, then []*Person, today string) int {
	was := map[int64][]string{}
	for _, p := range now {
		was[p.ID] = p.due(today)
	}
	more := 0
	for _, p := range then {
		if slices.ContainsFunc(p.due(today), func(kind string) bool { return !slices.Contains(was[p.ID], kind) }) {
			more++
		}
	}
	return more
}

// with returns rules with other periods, as if they were confirmed.
func (r *Rules) with(periods map[string]Period) *Rules {
	other := *r
	other.Confirmed, other.Periods = true, maps.Clone(periods)
	return &other
}
