// Package bamboohrtest is a made-up BambooHR for tests. It answers as the description in
// BambooHR's MIT-licensed libraries says, without any network.
package bamboohrtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/occupysaas/serenehr/internal/bamboohr"
)

// Object is something in an answer.
type Object = map[string]any

// Fake is an account.
type Fake struct {
	Site, Key string
	// Fields, Tables and Lists are what the general lists have.
	Fields, Tables, Lists []Object
	// People have an "id" and values under any name that BambooHR has for them.
	People []Object
	// Rows are those of each table. They have "id" and "employeeId".
	Rows map[string][]Object
	// Types, Policies, Requests and Holidays are about time off. Balances and Assigned are by person.
	Types, Policies, Requests, Holidays []Object
	Balances, Assigned                  map[string][]Object
	// Files are the categories of each person. Their "files" have a "size" and the "data".
	Files map[string][]Object
	// PageSize is at most this, whatever was asked for.
	PageSize int

	mu     sync.Mutex
	hidden map[string]bool
	next   []Answer
	asked  []string
	other  []string
}

// Answer is what comes back instead of the usual. nil and no error is the usual.
type Answer func(*http.Request) (*http.Response, error)

// Hide keeps something from the key: a field or column of a person, of everyone if person is
// "", or the whole person if name is "".
func (f *Fake) Hide(person, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hidden == nil {
		f.hidden = map[string]bool{}
	}
	f.hidden[person+"/"+name] = true
}

// ShowAll takes back every Hide.
func (f *Fake) ShowAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hidden = nil
}

func (f *Fake) hides(person, name string) bool {
	return f.hidden[person+"/"+name] || f.hidden["/"+name] || f.hidden[person+"/"]
}

// Next spoils the next answers, one each.
func (f *Fake) Next(answers ...Answer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next = append(f.next, answers...)
}

// Asked are the requests so far, as "path?query", and those that went to another host.
func (f *Fake) Asked() (here, elsewhere []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked), slices.Clone(f.other)
}

// Says is an answer with this status, headers as pairs, and body.
func Says(status int, body string, headers ...string) Answer {
	return func(*http.Request) (*http.Response, error) {
		h := http.Header{}
		for i := 0; i+1 < len(headers); i += 2 {
			h.Set(headers[i], headers[i+1])
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

// BreaksOff is an answer that stops in the middle.
func BreaksOff(*http.Request) (*http.Response, error) {
	body := io.MultiReader(strings.NewReader(`{"data": [`), broken{})
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(body)}, nil
}

// NoConnection never gets an answer.
func NoConnection(*http.Request) (*http.Response, error) { return nil, errors.New("no connection") }

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// RoundTrip makes it a transport. Only the account's own address leads here.
func (f *Fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Scheme != "https" || r.URL.Host != f.Site+".bamboohr.com" || r.Host != "" && r.Host != r.URL.Host {
		f.other = append(f.other, r.URL.String())
		return nil, errors.New("there is no such host")
	}
	f.asked = append(f.asked, r.URL.RequestURI())
	if len(f.next) > 0 {
		answer := f.next[0]
		f.next = f.next[1:]
		if answer != nil {
			return answer(r)
		}
	}
	w := httptest.NewRecorder()
	f.serve(w, r)
	return w.Result(), nil
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	name, password, _ := r.BasicAuth()
	switch {
	case r.Method != http.MethodGet:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case name != f.Key || password == "":
		w.WriteHeader(http.StatusUnauthorized)
		return
	case f.file(w, r.URL.Path):
		return
	case r.Header.Get("Accept") != "application/json":
		_, _ = io.WriteString(w, "<xml/>")
		return
	}
	query := r.URL.Query()
	switch path := strings.TrimPrefix(r.URL.Path, "/api/v1/"); path {
	case "meta/time_off/types":
		send(w, Object{"timeOffTypes": some(f.Types), "defaultHours": []Object{{"name": "Monday", "amount": "8"}}})
	case "meta/time_off/policies":
		send(w, some(f.Policies))
	case "time_off/requests":
		f.requests(w, query)
	case "holidays":
		f.holidays(w, query)
	case "meta/fields":
		send(w, f.Fields)
	case "meta/tables":
		send(w, f.Tables)
	case "meta/lists":
		send(w, f.Lists)
	case "employees":
		f.people(w, query)
	default:
		parts := strings.Split(path, "/")
		switch {
		case len(parts) == 4 && parts[0] == "employees" && parts[2] == "time_off" && parts[3] == "calculator":
			f.ofPerson(w, parts[1], f.Balances, func(one Object) { one["end"] = query.Get("end") })
		case len(parts) == 7 && parts[1] == "api" && parts[2] == "v1_1" && parts[3] == "employees" && parts[5] == "time_off" && parts[6] == "policies":
			f.ofPerson(w, parts[4], f.Assigned, func(Object) {})
		case len(parts) == 4 && parts[0] == "employees" && parts[2] == "files" && parts[3] == "view":
			f.files(w, parts[1])
		case len(parts) == 2 && parts[0] == "employees":
			f.person(w, parts[1], query)
		case len(parts) == 4 && parts[0] == "employees" && parts[1] == "all" && parts[2] == "tables":
			f.rows(w, parts[3])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func send(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(body); err != nil {
		panic(err)
	}
	_, _ = w.Write(text.Bytes())
}

// names reads the fields that were asked for. Of repeated ones only the last counts.
func names(query url.Values) []string {
	all := query["fields"]
	if len(all) == 0 {
		return nil
	}
	return strings.Split(all[len(all)-1], ",")
}

func (f *Fake) people(w http.ResponseWriter, query url.Values) {
	limit, _ := strconv.Atoi(query.Get("page[limit]"))
	if limit <= 0 {
		limit = 250
	}
	if f.PageSize > 0 {
		limit = min(limit, f.PageSize)
	}
	from := 0
	if after := query.Get("page[after]"); after != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(after, "after "))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		from = n
	}
	to := min(from+limit, len(f.People))
	data := []Object{}
	for _, p := range f.People[from:to] {
		id := p["id"].(string)
		one := Object{"employeeId": id}
		held := []string{}
		for _, name := range append([]string{"firstName", "lastName", "preferredName", "photoUrl", "jobTitleName", "status"}, names(query)...) {
			if !slices.Contains(bamboohr.ListNames, name) {
				continue // Unknown names are left out without a word.
			}
			one[name] = p[name]
			if f.hides(id, name) {
				one[name] = nil
				held = append(held, name)
			}
		}
		one["_restrictedFields"] = held
		data = append(data, one)
	}
	var next any
	if to < len(f.People) {
		next = "after " + strconv.Itoa(to)
	}
	send(w, Object{"data": data, "meta": Object{"total": len(f.People), "page": Object{"limit": limit, "nextCursor": next, "prevCursor": nil}},
		"_links": Object{"next": Object{"href": "https://evil.example/next"}}})
}

func (f *Fake) person(w http.ResponseWriter, id string, query url.Values) {
	at := slices.IndexFunc(f.People, func(p Object) bool { return p["id"] == id })
	if at < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.hidden[id+"/"] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	one := Object{"id": id}
	for _, name := range names(query) {
		if value, ok := f.People[at][name]; ok && !f.hides(id, name) {
			one[name] = value
		}
	}
	send(w, one)
}

func (f *Fake) rows(w http.ResponseWriter, table string) {
	all, ok := f.Rows[table]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rows := []Object{}
	for _, row := range all {
		id := row["employeeId"].(string)
		if f.hides("", table) || f.hidden[id+"/"] || f.hidden[id+"/"+table] {
			continue
		}
		one := Object{}
		for name, value := range row {
			if !f.hides(id, table+"."+name) {
				one[name] = value
			}
		}
		rows = append(rows, one)
	}
	// They come in no particular order.
	slices.Reverse(rows)
	send(w, rows)
}

func some(all []Object) []Object { return append([]Object{}, all...) }

// ofPerson sends what is there about the time off of somebody.
func (f *Fake) ofPerson(w http.ResponseWriter, id string, from map[string][]Object, change func(Object)) {
	if f.hides(id, "timeOff") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	all := []Object{}
	for _, one := range from[id] {
		one = maps.Clone(one)
		change(one)
		all = append(all, one)
	}
	send(w, all)
}

// requests sends those that have a day in the time that was asked for. What the key may not see is
// left out without a word.
func (f *Fake) requests(w http.ResponseWriter, query url.Values) {
	start, end := query.Get("start"), query.Get("end")
	if start == "" || end == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	all := []Object{}
	for _, one := range f.Requests {
		if one["start"].(string) <= end && one["end"].(string) >= start && !f.hides(one["employeeId"].(string), "requests") {
			all = append(all, one)
		}
	}
	send(w, all)
}

// file sends the bytes of one, if this is the address of one.
func (f *Fake) file(w http.ResponseWriter, path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	if len(parts) != 4 || parts[0] != "employees" || parts[2] != "files" || parts[3] == "view" {
		return false
	}
	for _, category := range f.Files[parts[1]] {
		for _, one := range category["files"].([]Object) {
			if one["id"] == parts[3] {
				data := one["data"].([]byte)
				w.Header().Set("Content-Type", "application/pdf")
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				_, _ = w.Write(data)
				return true
			}
		}
	}
	w.WriteHeader(http.StatusNotFound)
	return true
}

func (f *Fake) files(w http.ResponseWriter, id string) {
	if f.hides(id, "files") || len(f.Files[id]) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	all := []Object{}
	for _, category := range f.Files[id] {
		some := []Object{}
		for _, one := range category["files"].([]Object) {
			one = maps.Clone(one)
			delete(one, "data")
			some = append(some, one)
		}
		category = maps.Clone(category)
		category["files"] = some
		all = append(all, category)
	}
	send(w, Object{"employee": Object{"id": id}, "categories": all})
}

func (f *Fake) holidays(w http.ResponseWriter, query url.Values) {
	page, _ := strconv.Atoi(query.Get("page"))
	size, _ := strconv.Atoi(query.Get("pageSize"))
	from := min((page-1)*size, len(f.Holidays))
	send(w, Object{"data": some(f.Holidays[from:min(from+size, len(f.Holidays))]),
		"meta": Object{"page": page, "pageSize": size, "totalPages": (len(f.Holidays) + size - 1) / size, "totalItems": len(f.Holidays)}})
}
