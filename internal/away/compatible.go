package away

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// item is one time off as BambooHR's API has it.
type item struct {
	id         int64
	person     *Person
	kind       *int64 // the category, which is the reason: only for whoever may know it
	start, end string
}

// items has the time off of everyone whom v sees, by its first day. Programs look requests up
// by their ids, so whoever may see someone's time off gets each request as it is. For others
// it is one item for each absence, with the id of its first request.
func (s *Service) items(ctx context.Context, v *access.Viewer, f Filter, first, last string) ([]item, error) {
	all, err := s.visible(ctx, v)
	if err != nil {
		return nil, err
	}
	all = pick(all, v, f)
	private := map[int64]*Person{}
	ids, others := []int64{}, []Person{}
	for i := range all {
		if p := &all[i]; p.Private {
			private[p.ID] = p
			ids = append(ids, p.ID)
		} else {
			others = append(others, *p)
		}
	}
	rows, err := s.DB.Query(ctx, `SELECT id, employee_id, type_id, starts::text, ends::text FROM time_off_requests
		WHERE state = 'approved' AND employee_id = ANY($1) AND starts <= $3::text::date AND ends >= $2::text::date`, ids, first, last)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var one item
		var person, kind int64
		err := row.Scan(&one.id, &person, &kind, &one.start, &one.end)
		one.person, one.kind = private[person], &kind
		return one, err
	})
	if err != nil {
		return nil, err
	}
	if len(others) > 0 {
		// Nothing outside of these days is told, so nobody has to work it out.
		low, high := window(v.Today)
		if low, high = max(low, first), min(high, last); low <= high {
			if others, err = s.absent(ctx, others, low, high); err != nil {
				return nil, err
			}
			for i := range others {
				for _, a := range others[i].Absences {
					out = append(out, item{id: a.Request, person: &others[i], start: a.Start, end: a.End})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b item) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.id, b.id)) })
	return out, nil
}

// readDays checks the first and the last day of what was asked for.
func readDays(q *httpapi.Query, first, last string) {
	for name, day := range map[string]string{"start": first, "end": last} {
		if !fields.ValidDate(day) {
			q.Wrong(name, "It must be a date such as 2026-12-31.")
			return
		}
	}
	if last < first {
		q.Wrong("end", "It must not be before the start.")
	}
}

func (s *Service) whosOut(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	first, last := q.Text("start"), q.Text("end")
	if first == "" {
		first = v.Today
	}
	if last == "" && fields.ValidDate(first) {
		last = addDays(first, 14)
	}
	readDays(q, first, last)
	// Without saved filters there is nothing to switch off.
	if q.Has("filter") {
		q.OneOf("filter", "off")
	}
	if err := q.Err(); err != nil {
		return err
	}
	all, err := s.items(r.Context(), v, Filter{}, first, last)
	if err != nil {
		return err
	}
	holidays, err := calendar.HolidaysOf(r.Context(), s.DB, v.Employee, first, last, v.Today)
	if err != nil {
		return err
	}
	type entry struct {
		ID       int64  `json:"id"`
		Type     string `json:"type"`
		Employee int64  `json:"employeeId,omitempty"`
		Name     string `json:"name"`
		Start    string `json:"start"`
		End      string `json:"end"`
	}
	out := []entry{}
	for _, one := range all {
		out = append(out, entry{one.id, "timeOff", one.person.ID, one.person.Name, one.start, one.end})
	}
	for _, h := range holidays {
		out = append(out, entry{ID: h.ID, Type: "holiday", Name: h.Name, Start: h.Start, End: h.Last()})
	}
	slices.SortStableFunc(out, func(a, b entry) int { return cmp.Compare(a.Start, b.Start) })
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

var condition = regexp.MustCompile(`^\s*(\w+)\s+(?:eq\s+(\d+)|in\s*\(\s*(\d+(?:\s*,\s*\d+)*)\s*\))\s*(?:$|(and)\s)`)

// readFilter reads conditions such as: department in (10, 20) and location eq 5.
func readFilter(text string) (Filter, bool) {
	var f Filter
	known := map[string]*[]int64{"employeeId": &f.Employees, "department": &f.Departments, "division": &f.Divisions, "location": &f.Locations}
	for more := strings.TrimSpace(text) != ""; more; {
		m := condition.FindStringSubmatch(text)
		if m == nil || known[m[1]] == nil {
			return f, false
		}
		text, more = text[len(m[0]):], m[4] != ""
		ids := []int64{}
		for value := range strings.SplitSeq(m[2]+m[3], ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return f, false
			}
			ids = append(ids, id)
		}
		// Two conditions on the same field must both be true.
		if into := known[m[1]]; *into == nil {
			*into = ids
		} else if *into = slices.DeleteFunc(*into, func(id int64) bool { return !slices.Contains(ids, id) }); len(*into) == 0 {
			*into = []int64{-1} // nobody has this
		}
	}
	return f, true
}

func (s *Service) whosOutV1(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	first, last := q.Text("start"), q.Text("end")
	readDays(q, first, last)
	if fields.ValidDate(first) && last > addDays(first, 365) {
		q.Wrong("end", "It must be at most 366 days with the start.")
	}
	f, ok := readFilter(q.Text("filter"))
	if !ok {
		q.Wrong("filter", "It must be conditions such as: department in (10, 20) and location eq 5.")
	}
	f.Reports = q.Bool("directReportsOnly")
	persons := q.Bool("includePersons")
	page, size := q.Int("page", 1, 1, 1_000_000), q.Int("pageSize", 100, 10, 100)
	if err := q.Err(); err != nil {
		var problem *httpapi.Error
		if errors.As(err, &problem) {
			problem.Status = http.StatusUnprocessableEntity
		}
		return err
	}
	all, err := s.items(r.Context(), v, f, first, last)
	if err != nil {
		return err
	}
	type entry struct {
		ID       string `json:"id"`
		Employee int64  `json:"employeeId"`
		Type     *int64 `json:"timeOffTypeId,omitempty"`
		Start    string `json:"start"`
		End      string `json:"end"`
	}
	type person struct {
		ID    int64   `json:"id"`
		First string  `json:"firstName"`
		Last  string  `json:"lastName"`
		Name  string  `json:"displayName"`
		Title *string `json:"jobTitle"`
		Photo *string `json:"photoUrl"`
	}
	data, known := []entry{}, map[string]person{}
	from := min((page-1)*size, len(all))
	for _, one := range all[from:min(from+size, len(all))] {
		p := one.person
		data = append(data, entry{text(one.id), p.ID, one.kind, one.start, one.end})
		known[text(p.ID)] = person{p.ID, p.firstName, p.lastName, p.Name, p.title, p.photo}
	}
	pages := (len(all) + size - 1) / size
	links := map[string]any{}
	for name, to := range map[string]int{"prev": page - 1, "next": page + 1} {
		if to >= 1 && to <= pages {
			values := r.URL.Query()
			values.Set("page", strconv.Itoa(to))
			links[name] = map[string]string{"href": r.URL.EscapedPath() + "?" + values.Encode()}
		}
	}
	answer := map[string]any{"data": data, "_links": links, "meta": map[string]int{"page": page, "pageSize": size, "totalPages": pages, "totalItems": len(all)}}
	if persons {
		answer["persons"] = known
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}
