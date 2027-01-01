package away

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/calendar"
)

// ahead is how far Until looks. Longer leave than that is told up to there.
const ahead = 400

// Until finds who is away on a day and the last day of that absence, as Away joins it. Days of
// which only a part is taken don't count. The caller decides who may know it.
func Until(ctx context.Context, db calendar.DB, employees []int64, day string) (map[int64]string, error) {
	until := map[int64]string{}
	days, plan, err := taken(ctx, db, employees, addDays(day, -31), addDays(day, ahead))
	if err != nil {
		return nil, err
	}
	for id, all := range days {
		whole := []Day{}
		for _, one := range all {
			if one.Part >= wholeDay {
				whole = append(whole, one)
			}
		}
		for _, a := range absences(whole, func(day string) bool { return plan.Day(id, day).Hours > 0 }) {
			if a.Start <= day && day <= a.End {
				until[id] = a.End
			}
		}
	}
	return until, nil
}

// taken has the days that approved requests take, in order, and the calendar of whoever has any.
func taken(ctx context.Context, db calendar.DB, employees []int64, first, last string) (map[int64][]Day, *calendar.Calendar, error) {
	days := map[int64][]Day{}
	if len(employees) == 0 {
		return days, nil, nil
	}
	rows, err := db.Query(ctx, `SELECT q.employee_id, d.day::text, min(q.id), coalesce(sum(d.amount) FILTER (WHERE t.units = 'days'), 0)::float8, coalesce(sum(d.amount) FILTER (WHERE t.units = 'hours'), 0)::float8
		FROM time_off_requests q JOIN time_off_request_days d ON d.request_id = q.id JOIN time_off_types t ON t.id = q.type_id
		WHERE q.state = 'approved' AND q.employee_id = ANY($1) AND d.day BETWEEN $2::text::date AND $3::text::date GROUP BY 1, 2 ORDER BY 1, 2`, employees, first, last)
	if err != nil {
		return nil, nil, err
	}
	hours, ids := map[int64][]float64{}, []int64{}
	var id int64
	var one Day
	var inHours float64
	if _, err := pgx.ForEachRow(rows, []any{&id, &one.Date, &one.Request, &one.Part, &inHours}, func() error {
		if days[id] == nil {
			ids = append(ids, id)
		}
		days[id], hours[id] = append(days[id], one), append(hours[id], inHours)
		return nil
	}); err != nil || len(ids) == 0 {
		return days, nil, err
	}
	plan, err := calendar.Load(ctx, db, ids, first, last, last)
	if err != nil {
		return nil, nil, err
	}
	for id, all := range days {
		for i := range all {
			// A day that became free after someone took it is still theirs.
			if h := plan.Day(id, all[i].Date).Hours; h > 0 {
				all[i].Part += hours[id][i] / h
			} else {
				all[i].Part = 1
			}
		}
	}
	return days, plan, nil
}
