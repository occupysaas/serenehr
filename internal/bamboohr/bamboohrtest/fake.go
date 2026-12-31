// Package bamboohrtest is a made-up BambooHR for tests. It answers as the description in
// BambooHR's MIT-licensed libraries says, without any network.
package bamboohrtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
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
	case r.Header.Get("Accept") != "application/json":
		_, _ = io.WriteString(w, "<xml/>")
		return
	}
	query := r.URL.Query()
	switch path := strings.TrimPrefix(r.URL.Path, "/api/v1/"); path {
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
