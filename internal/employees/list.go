package employees

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// standard are the fields that every record of the list has, by the names it uses.
var standard = []string{"firstName", "lastName", "preferredName", "photoUrl", "jobTitleName", "status"}

// sortable are the fields that the list can be sorted by, besides employeeId.
var sortable = []string{"firstName", "lastName", "preferredName", "displayName", "jobTitleName", "status"}

type position struct {
	ID int64 `json:"i"` // the item beside the wanted part
	At int   `json:"n"` // where it was, in case it is gone
}

type listQuery struct {
	names         []string // as they were asked for, beside the standard ones
	filters       map[string]string
	ids           []int64
	sort          []string
	limit         int
	after, before *position
	values        url.Values // all of the above, in the form of the description
}

// unpack changes filter={"city":"Porto"} into filter[city]=Porto, and page likewise. The
// description has the second form, and BambooHR's Python library sends the first.
func unpack(values url.Values, wrong map[string]string) {
	for _, name := range []string{"filter", "page"} {
		if !values.Has(name) {
			continue
		}
		var inside map[string]any
		read := json.NewDecoder(strings.NewReader(values.Get(name)))
		read.UseNumber()
		if err := read.Decode(&inside); err != nil || inside == nil || read.More() || len(values[name]) > 1 {
			wrong[name] = "Send it as " + name + "[name]=value, or once as a JSON object."
			continue
		}
		values.Del(name)
		for key, value := range inside {
			full := name + "[" + key + "]"
			if values.Has(full) {
				wrong[full] = "Send it once."
			}
			several, isList := value.([]any)
			if !isList {
				several = []any{value}
			}
			for _, one := range several {
				switch one := one.(type) {
				case nil:
				case string, json.Number, bool:
					values.Add(full, fmt.Sprint(one))
				default:
					wrong[full] = "It must be a text or a number."
				}
			}
		}
	}
}

func readList(r *http.Request, cat *fields.Catalog) (listQuery, error) {
	q := listQuery{filters: map[string]string{}, limit: 250}
	wrong := map[string]string{}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		wrong["query"] = "The address isn't encoded correctly."
	}
	unpack(values, wrong)
	q.values = values
	cursor := func(name, text string) *position {
		var p position
		data, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil || json.Unmarshal(data, &p) != nil || p.At < 0 {
			wrong[name] = "Use the one from the answer before."
		}
		return &p
	}
	for name, all := range values {
		if wrong[name] != "" {
			continue
		}
		value := all[0]
		switch inner, isFilter := strings.CutPrefix(name, "filter["); {
		case name == "fields" || name == "fields[]":
			q.names = append(q.names, splitList(strings.Join(all, ","))...)
		case name == "sort":
			q.sort = splitList(value)
			for _, by := range q.sort {
				if by = strings.TrimPrefix(by, "-"); by != "employeeId" && !slices.Contains(sortable, by) {
					wrong["sort"] = "It can be: employeeId, " + strings.Join(sortable, ", ") + "."
				}
			}
		case name == "page[limit]":
			if q.limit, err = strconv.Atoi(value); err != nil || q.limit < 1 || q.limit > 2500 {
				wrong[name] = "It must be a whole number from 1 to 2500."
			}
		case name == "page[after]":
			q.after = cursor(name, value)
		case name == "page[before]":
			q.before = cursor(name, value)
		case name == "filter[ids]" || name == "filter[ids][]":
			if q.ids == nil {
				q.ids = []int64{}
			}
			for _, text := range splitList(strings.Join(all, ",")) {
				id, ok := httpapi.ParseID(text)
				if !ok {
					wrong[name] = "Every id must be a number."
				}
				q.ids = append(q.ids, id)
			}
		case isFilter && cat.Find(strings.TrimSuffix(inner, "]")) != nil:
			f := cat.Find(strings.TrimSuffix(inner, "]"))
			if f.Custom && f.Table != nil {
				wrong[name] = "This parameter isn't supported here."
			} else {
				q.filters[f.Name] = value
			}
		default:
			wrong[name] = "This parameter isn't supported here."
		}
	}
	if q.after != nil && q.before != nil {
		wrong["page[before]"] = "Send either after or before."
	}
	if len(q.names) > 400 {
		wrong["fields"] = "It can have at most 400 names."
	}
	if len(wrong) > 0 {
		return q, httpapi.Invalid(wrong)
	}
	return q, nil
}

// matches says whether a record has what the filters ask for. A field that the viewer may
// not see never matches: otherwise trying values would give it away.
func matches(record *Record, cat *fields.Catalog, filters map[string]string) bool {
	for name, wanted := range filters {
		f := cat.Find(name)
		value := record.Values[name]
		if record.Can(f) < access.View || value == nil {
			return false
		}
		if f.Type == fields.List && !f.List || f.Type == fields.Date || f.Type == fields.Checkbox {
			if !strings.EqualFold(*value, wanted) {
				return false
			}
		} else if !strings.Contains(strings.ToLower(*value), strings.ToLower(wanted)) {
			return false
		}
	}
	return true
}

func compare(a, b *Record, cat *fields.Catalog, sort []string) int {
	for _, by := range sort {
		name, down := strings.CutPrefix(by, "-")
		result := 0
		if name == "employeeId" {
			result = cmp.Compare(a.ID, b.ID)
		} else {
			f := cat.Find(name).Name
			x, y := a.Values[f], b.Values[f]
			switch {
			case x == nil && y == nil:
			case x == nil:
				result = -1
			case y == nil:
				result = 1
			default:
				result = cmp.Compare(strings.ToLower(*x), strings.ToLower(*y))
			}
		}
		if down {
			result = -result
		}
		if result != 0 {
			return result
		}
	}
	return cmp.Compare(a.ID, b.ID)
}

// list reads every record that the viewer may see, then filters, sorts and cuts. That keeps
// the access rule in one place, and is quick for the thousands of people it is made for.
func (s *Service) list(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q, err := readList(r, v.Catalog)
	if err != nil {
		return err
	}
	needed := map[*fields.Field]bool{}
	for _, name := range slices.Concat(standard, q.names) {
		if f := v.Catalog.Find(name); f != nil && !(f.Custom && f.Table != nil) {
			needed[f] = true
		}
	}
	sortedBy := map[string]string{}
	for _, by := range q.sort {
		if name := strings.TrimPrefix(by, "-"); name != "employeeId" {
			needed[v.Catalog.Find(name)] = true
			sortedBy[name] = ""
		}
	}
	for name := range q.filters {
		needed[v.Catalog.Find(name)] = true
	}
	wanted := make([]*fields.Field, 0, len(needed))
	for f := range needed {
		wanted = append(wanted, f)
	}
	records, err := Load(r.Context(), s.DB, v, wanted, q.ids)
	if err != nil {
		return err
	}
	records = slices.DeleteFunc(records, func(record Record) bool {
		// The order would give away a field that the viewer may not see.
		for name := range sortedBy {
			if record.Can(v.Catalog.Find(name)) < access.View {
				return true
			}
		}
		return !matches(&record, v.Catalog, q.filters)
	})
	slices.SortFunc(records, func(a, b Record) int { return compare(&a, &b, v.Catalog, q.sort) })

	from, to := 0, len(records)
	where := func(p *position) (int, bool) {
		i := slices.IndexFunc(records, func(record Record) bool { return record.ID == p.ID })
		return i, i >= 0
	}
	if q.after != nil {
		if i, found := where(q.after); found {
			from = i + 1
		} else {
			from = min(q.after.At, len(records))
		}
	}
	if q.before != nil {
		if i, found := where(q.before); found {
			to = i
		} else {
			to = min(q.before.At, len(records))
		}
		from = max(0, to-q.limit)
	}
	to = min(to, from+q.limit)

	// Someone who is found by a value shows it too.
	if err := s.opened(r.Context(), v, records[from:to], wanted); err != nil {
		return err
	}
	data := make([]map[string]any, 0, to-from)
	for i := range records[from:to] {
		data = append(data, listed(&records[from+i], v.Catalog, q.names))
	}
	cursor := func(at int) string {
		text, _ := json.Marshal(position{records[at].ID, at})
		return base64.RawURLEncoding.EncodeToString(text)
	}
	page := map[string]any{"limit": q.limit, "nextCursor": nil, "prevCursor": nil}
	links := map[string]any{"self": map[string]string{"href": r.URL.RequestURI()}}
	link := func(rel, name, at string) {
		values := maps.Clone(q.values)
		values.Del("page[after]")
		values.Del("page[before]")
		values.Set(name, at)
		links[rel] = map[string]string{"href": r.URL.EscapedPath() + "?" + values.Encode()}
	}
	if to < len(records) && to > from {
		page["nextCursor"] = cursor(to - 1)
		link("next", "page[after]", cursor(to-1))
	}
	if from > 0 && to > from {
		page["prevCursor"] = cursor(from)
		link("prev", "page[before]", cursor(from))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"data": data, "meta": map[string]any{"total": len(records), "page": page}, "_links": links})
	return nil
}

func listed(record *Record, cat *fields.Catalog, names []string) map[string]any {
	item := map[string]any{"employeeId": strconv.FormatInt(record.ID, 10)}
	restricted := []string{}
	for _, name := range slices.Concat(standard, names) {
		f := cat.Find(name)
		if _, done := item[name]; done || f == nil || (f.Custom && f.Table != nil) {
			continue
		}
		value := record.Values[f.Name]
		item[name] = value
		if f.IsMoney() && value != nil {
			amount, currency, _ := strings.Cut(*value, " ")
			item[name] = map[string]string{"amount": amount, "currency": currency}
		}
		if record.Can(f) < access.View {
			restricted = append(restricted, name)
		}
	}
	item["_restrictedFields"] = restricted
	return item
}
