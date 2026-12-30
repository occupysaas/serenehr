package history

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

type changedEmployee struct {
	ID       string    `json:"id"`
	Action   string    `json:"action"`
	Last     time.Time `json:"lastChanged"`
	employee int64
}

// changedSince finds the employees that v may see and that changed. A row that takes effect
// is a change too, at midnight of its day.
func (s *Service) changedSince(r *http.Request, v *access.Viewer, since time.Time) ([]changedEmployee, error) {
	var dated []string
	for _, t := range fields.Tables {
		dated = append(dated, "SELECT employee_id, starts FROM "+t.SQL)
	}
	dated = append(dated, "SELECT employee_id, starts FROM custom_table_rows WHERE starts IS NOT NULL")
	rows, err := s.DB.Query(r.Context(), `SELECT * FROM (SELECT e.id, e.created_at, greatest(e.changed_at,
			(SELECT max(d.starts) FROM (`+strings.Join(dated, " UNION ALL ")+`) d WHERE d.employee_id = e.id AND d.starts <= $2::date)::timestamp AT TIME ZONE $3) AS last
		FROM employees e) c WHERE last > $1 ORDER BY id`, since, v.Today, s.Company.ZoneName())
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (changedEmployee, error) {
		c := changedEmployee{Action: "Updated"}
		var created time.Time
		err := row.Scan(&c.employee, &created, &c.Last)
		if created.After(since) {
			c.Action = "Inserted"
		}
		c.ID, c.Last = strconv.FormatInt(c.employee, 10), c.Last.UTC()
		return c, err
	})
	return slices.DeleteFunc(all, func(c changedEmployee) bool { return !v.Sees(c.employee) }), err
}

func (s *Service) changed(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	since, ok := httpapi.ParseTime(q.Text("since"))
	if !ok {
		q.Wrong("since", "It must be a time such as 2026-12-31T00:00:00Z.")
	}
	kind := q.OneOf("type", "inserted", "updated", "deleted", "all")
	if err := q.Err(); err != nil {
		return err
	}
	found, err := s.changedSince(r, v, since)
	if err != nil {
		return err
	}
	latest, all := since, map[string]changedEmployee{}
	for _, c := range found {
		if kind != "" && kind != "all" && !strings.EqualFold(kind, c.Action) {
			continue
		}
		all[c.ID] = c
		if c.Last.After(latest) {
			latest = c.Last
		}
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"latest": latest.UTC(), "employees": all})
	return nil
}

func (s *Service) changedRows(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	t := v.Catalog.FindTable(r.PathValue("table"))
	if t == nil {
		return errTable
	}
	q := httpapi.ReadQuery(r)
	since, ok := httpapi.ParseTime(q.Text("since"))
	if !ok {
		q.Wrong("since", "It must be a time such as 2026-12-31T00:00:00Z.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	found, err := s.changedSince(r, v, since)
	if err != nil {
		return err
	}
	type entry struct {
		Last time.Time        `json:"lastChanged"`
		Rows []map[string]any `json:"rows"`
	}
	ids, last := []int64{}, map[int64]time.Time{}
	for _, c := range found {
		ids = append(ids, c.employee)
		last[c.employee] = c.Last
	}
	rows, err := Rows(r.Context(), s.DB, v, t, ids)
	if err != nil {
		return err
	}
	all := map[string]*entry{}
	for i := range rows {
		id := strconv.FormatInt(rows[i].Employee, 10)
		if all[id] == nil {
			all[id] = &entry{Last: last[rows[i].Employee]}
		}
		all[id].Rows = append(all[id].Rows, rows[i].flat())
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"table": t.Name, "employees": all})
	return nil
}
