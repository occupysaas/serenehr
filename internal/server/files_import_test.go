package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/occupysaas/serenehr/internal/bamboohr/bamboohrtest"
)

const filesPath = readPath + "/files"

func paper(id, name, created, shared string, data []byte) object {
	return object{"id": id, "name": name, "originalFileName": "scan-" + name, "size": len(data), "dateCreated": created, "createdBy": "Somebody There", "shareWithEmployee": shared, "data": data}
}

// filing is an account with files of two people, whose people are here.
type filing struct {
	*site
	ada               *client
	fake              *bamboohrtest.Fake
	noor              string
	contracts, health string // our categories
}

var contract, letter = bytes.Repeat([]byte("contract\x00"), 9000), []byte("surgery")

func newFiling(t *testing.T) *filing {
	t.Helper()
	fake := acme()
	fake.Tables, fake.Rows = nil, nil
	fake.Files = map[string][]object{
		"11": {{"id": 31, "name": "Contracts", "files": []object{paper("501", "contract.pdf", "2024-01-15T12:30:00+0000", "yes", contract), paper("502", "empty.pdf", "", "no", nil)}},
			{"id": 32, "name": "Health", "files": []object{paper("503", "Surgery Noor.pdf", "2025-03-01T00:00:00+0000", "no", letter)}}},
		"12": {{"id": 31, "name": "Contracts", "files": []object{paper("504", "ivo.pdf", "2023-01-01T00:00:00+0000", "no", []byte("ivo"))}}},
	}
	f := &filing{fake: fake}
	f.site, f.ada, _ = movedIn(t, fake)
	f.noor = f.text("SELECT ours FROM imported_ids WHERE kind = 'person' AND source = '11'")
	return f
}

// match notes where the two categories go.
func (f *filing) match() {
	f.t.Helper()
	to := f.ada.want(200, "POST", filesPath+"/categories", `{"site":"acme","categories":{"31":{"to":"new","name":"Contracts","medical":false},"32":{"to":"new","name":"Health","medical":true}}}`).at("categories").(map[string]any)
	f.contracts, f.health = to["31"].(string), to["32"].(string)
}

// listed are the files of a person as the page gets them, each with its person and category.
func (f *filing) listed(person string) (all []object) {
	f.t.Helper()
	for _, c := range ask(f.ada, 200, "files/list", object{"person": person}).at("categories").([]any) {
		c := c.(map[string]any)
		for _, one := range c["files"].([]any) {
			one := one.(map[string]any)
			one["category"] = c["id"]
			all = append(all, one)
		}
	}
	return all
}

func (f *filing) copy(c *client, status int, person string, file object) reply {
	f.t.Helper()
	return ask(c, status, "files/copy", object{"person": person, "file": file})
}

func (f *filing) stored() string {
	f.t.Helper()
	return f.text("SELECT coalesce(string_agg(f.name || ' ' || c.name || ' ' || f.size_bytes, ', ' ORDER BY f.name), '') FROM employee_files f JOIN employee_file_categories c ON c.id = f.category_id")
}

func TestFilesImport(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	equal(t, "the list", plainJSON(ask(f.ada, 200, "files/list", object{"person": "11"}).body), fmt.Sprintf(`{"categories":[{"files":[{"created":"2024-01-15T12:30:00Z","id":"501","name":"contract.pdf","originalName":"scan-contract.pdf","shared":true,"size":%d},`+
		`{"created":"","id":"502","name":"empty.pdf","originalName":"scan-empty.pdf","shared":false,"size":0}],"id":"31","name":"Contracts"},{"files":[{"created":"2025-03-01T00:00:00Z","id":"503","name":"Surgery Noor.pdf","originalName":"scan-Surgery Noor.pdf","shared":false,"size":7}],"id":"32","name":"Health"}],"hidden":false}`, len(contract)))
	equal(t, "nobody's", plainJSON(ask(f.ada, 200, "files/list", object{"person": "13"}).body), `{"categories":[],"hidden":true}`)
	overview := func(all ...object) reply {
		t.Helper()
		some := []object{}
		for _, one := range all {
			some = append(some, object{"id": one["id"], "size": one["size"], "category": one["category"]})
		}
		return f.ada.want(200, "POST", filesPath+"/overview", plainJSON(object{"site": "acme", "files": some}))
	}
	noor := f.listed("11")
	r := overview(noor...)
	equal(t, "before", plainJSON([]any{r.at("here"), r.at("deleted"), r.at("known"), r.at("changed"), r.at("categories"), r.at("people", "11")}), `[0,0,[],[],{},"Noor Haddad"]`)
	f.match()
	equal(t, "the kinds", f.text("SELECT string_agg(name || ' ' || is_medical, ', ' ORDER BY name) FROM employee_file_categories WHERE id::text IN ($1, $2)", f.contracts, f.health), "Contracts false, Health true")
	before := f.text("SELECT count(*)::text FROM employee_file_categories")
	f.match()
	equal(t, "categories once", f.text("SELECT count(*)::text FROM employee_file_categories"), before)

	equal(t, "copied", f.copy(f.ada, 200, "11", noor[0]).at("copied"), true)
	equal(t, "copied", f.copy(f.ada, 200, "11", noor[2]).at("copied"), true)
	equal(t, "here", f.stored(), fmt.Sprintf("contract.pdf Contracts %d, Surgery Noor.pdf Health 7", len(contract)))
	id := f.text("SELECT id::text FROM employee_files WHERE name = 'contract.pdf'")
	data, _ := rawGet(t, f.ada, "/api/v1/employees/"+f.noor+"/files/"+id, 200)
	equal(t, "the bytes", bytes.Equal(data, contract), true)
	equal(t, "what is known of it", f.text("SELECT original_name || ' ' || share_with_employee || ' ' || to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') || ' ' || (created_by IS NOT NULL) FROM employee_files WHERE id = $1::text::bigint", id), "scan-contract.pdf true 2024-01-15 12:30 true")
	asked, _ := f.fake.Asked()
	equal(t, "again", f.copy(f.ada, 200, "11", noor[0]).at("copied"), false)
	now, _ := f.fake.Asked()
	equal(t, "without asking for it", len(now), len(asked))

	// Two tabs at once.
	ivo := f.listed("12")[0]
	var wait sync.WaitGroup
	for range 2 {
		wait.Go(func() {
			// Which of them copies it, or whether one has to wait, is a matter of luck.
			req, _ := http.NewRequestWithContext(t.Context(), "POST", f.url+filesPath+"/copy", strings.NewReader(plainJSON(object{"site": "acme", "key": theKey, "person": "12", "file": ivo})))
			req.Header = f.ada.header.Clone()
			if res, err := f.ada.http.Do(req); err != nil || res.StatusCode != 200 {
				t.Errorf("at once: %v %v", res, err)
			} else {
				_ = res.Body.Close()
			}
		})
	}
	wait.Wait()
	equal(t, "one of two", f.text("SELECT count(*)::text FROM employee_files WHERE name = 'ivo.pdf'"), "1")

	// Renamed and moved here, and another size there.
	f.exec("UPDATE employee_files SET name = 'ours.pdf', category_id = $1::text::bigint WHERE id = $2::text::bigint", f.health, id)
	noor[0]["size"] = 5
	r = overview(append(noor, ivo)...)
	equal(t, "after", plainJSON([]any{r.at("here"), r.at("deleted"), r.at("known"), r.at("changed"), r.at("categories")}), `[3,0,["501","503","504"],["501"],{"31":"`+f.contracts+`","32":"`+f.health+`"}]`)
	equal(t, "it stays", f.copy(f.ada, 200, "11", noor[0]).at("copied"), false)
	equal(t, "as it is here", f.text("SELECT name FROM employee_files WHERE id = $1::text::bigint", id), "ours.pdf")
	// Deleted here, and then the person too.
	f.ada.want(200, "DELETE", "/api/v1/employees/"+f.noor+"/files/"+id, "")
	r = overview(noor...)
	equal(t, "deleted", plainJSON([]any{r.at("here"), r.at("deleted")}), `[1,1]`)
	equal(t, "it doesn't come back", f.copy(f.ada, 200, "11", noor[0]).at("copied"), false)
	f.exec("DELETE FROM employees WHERE id = $1::text::bigint", f.noor)
	f.copy(f.ada, 422, "11", noor[2])
	id = f.hire(f.ada, "Noor", "Haddad", "")
	f.exec("INSERT INTO imported_ids (site, kind, source, ours, employee_id) VALUES ('acme', 'person', '11', $1, $1::text::bigint)", id)
	equal(t, "nor for the same person again", f.copy(f.ada, 200, "11", noor[2]).at("copied"), false)
	equal(t, "only Ivo's", f.stored(), "ivo.pdf Contracts 3")

	f.ada.want(204, "POST", filesPath+"/done", `{"site":"acme","copied":3,"leftOut":1}`)
	equal(t, "the list of imports", f.text("SELECT source || ' ' || added || ' ' || left_out FROM imports ORDER BY id DESC LIMIT 1"), "files 3 1")
	equal(t, "when", f.ada.want(200, "GET", readPath+"/parts", "").at("last", "files") != nil, true)
}

func TestFilesRefused(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	noor := f.listed("11")
	reason := func(status int, person string, file object) any {
		t.Helper()
		return f.copy(f.ada, status, person, file).at("error", "fields", "reason")
	}
	equal(t, "no category yet", reason(422, "11", noor[0]), "category")
	// Something has to be said about medical files, and they only go to such a category.
	general, medical := categoryIDBySlug(t, f.ada, "general"), categoryIDBySlug(t, f.ada, "medical")
	for name, to := range map[string]string{
		"no answer":          `{"to":"` + general + `","name":"Health"}`,
		"medical to general": `{"to":"` + general + `","name":"Health","medical":true}`,
		"nothing":            `{"to":"999","name":"Health","medical":false}`,
		"no text":            `{"to":"","name":"Health","medical":false}`,
	} {
		if f.ada.want(400, "POST", filesPath+"/categories", `{"site":"acme","categories":{"32":`+to+`}}`).at("error", "fields", "categories") == nil {
			t.Errorf("%s: no reason", name)
		}
	}
	f.ada.want(400, "POST", filesPath+"/categories", `{"site":"acme","categories":{"x":{"to":"`+general+`","name":"Health","medical":false}}}`)
	f.ada.want(200, "POST", filesPath+"/categories", `{"site":"acme","categories":{"32":{"to":"`+medical+`","name":"Health","medical":true},"31":{"to":"`+general+`","name":"Contracts","medical":false}}}`)

	one := noor[0]
	as := func(more object) object {
		file := object{}
		for name, value := range one {
			file[name] = value
		}
		for name, value := range more {
			file[name] = value
		}
		return file
	}
	before, _ := f.fake.Asked()
	equal(t, "empty", reason(422, "11", noor[1]), "empty")
	equal(t, "too large", reason(422, "11", as(object{"size": 25<<20 + 1})), "tooLarge")
	equal(t, "a stranger", reason(422, "99", one), "person")
	f.exec("UPDATE employee_file_categories SET archived = true WHERE id = $1::text::bigint", general)
	equal(t, "archived", reason(422, "11", one), "category")
	f.exec("UPDATE employee_file_categories SET archived = false WHERE id = $1::text::bigint", general)
	f.exec("UPDATE employee_file_categories SET is_medical = false WHERE id = $1::text::bigint", medical)
	equal(t, "not medical anymore", reason(422, "11", noor[2]), "category")
	now, _ := f.fake.Asked()
	equal(t, "nobody asked BambooHR", len(now), len(before))

	body := func(data io.Reader, length int64) bamboohrtest.Answer {
		return func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: length, Body: io.NopCloser(data)}, nil
		}
	}
	for _, test := range []struct {
		name   string
		answer bamboohrtest.Answer
		status int
		reason string
	}{
		{"26 MiB that say less", body(bytes.NewReader(make([]byte, 26<<20)), -1), 422, "tooLarge"},
		{"another size", body(strings.NewReader("short"), 5), 422, "otherSize"},
		{"gone", bamboohrtest.Says(404, ""), 422, "missing"},
		{"refused", bamboohrtest.Says(403, ""), 422, "forbidden"},
		{"another key", bamboohrtest.Says(401, ""), 422, "key"},
		{"cut off", bamboohrtest.BreaksOff, 502, "down"},
		{"shorter than it says", body(strings.NewReader("short"), 9), 502, "down"},
		{"a redirect", bamboohrtest.Says(302, "", "Location", "https://evil.example/"), 422, "moved"},
		{"busy", bamboohrtest.Says(429, "", "Retry-After", "7"), 429, "busy"},
	} {
		f.fake.Next(test.answer)
		equal(t, test.name, reason(test.status, "11", one), test.reason)
	}
	_, elsewhere := f.fake.Asked()
	equal(t, "nowhere else", len(elsewhere), 0)
	equal(t, "nothing is stored", f.text("SELECT (SELECT count(*) FROM employee_files) + (SELECT count(*) FROM employee_file_blobs) + (SELECT count(*) FROM imported_files) || ''"), "0")
	for name, more := range map[string]object{"file": {"id": "../1"}, "size": {"size": -1}, "created": {"created": "yesterday"}} {
		if f.copy(f.ada, 400, "11", as(more)).at("error", "fields", "file") == nil {
			t.Errorf("%s: no reason", name)
		}
	}
	equal(t, "a name like a path", f.copy(f.ada, 200, "11", as(object{"name": "../../a\u202e.pdf", "originalName": "\x00"})).at("copied"), true)
	equal(t, "its name", f.text("SELECT name || ' ' || original_name FROM employee_files"), "a.pdf file")
	f.ada.want(400, "POST", filesPath+"/done", `{"site":"../x","copied":1,"leftOut":0}`)
	f.ada.want(400, "POST", filesPath+"/done", `{"site":"acme","copied":-1,"leftOut":0}`)
}

func TestFilesAccess(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	f.match()
	one := f.listed("11")[0]
	f.addUser("rosa@example.com", "Rosa Diaz", false)
	f.role(f.ada, "Nearly all", f.number(f.ada, "rosa@example.com"), `"employees.add","files.manage","timeoff.manage","holidays.manage"`, `{"scope":"everyone","field":"*","level":"edit"}`)
	rosa, nobody := f.signIn("rosa@example.com"), f.anonymous()
	before := f.tables()
	for step, body := range map[string]object{
		"list": {"key": theKey, "person": "11"}, "overview": {"files": []object{}}, "categories": {"categories": object{}},
		"copy": {"key": theKey, "person": "11", "file": one}, "done": {"copied": 1, "leftOut": 0},
	} {
		body["site"] = "acme"
		rosa.want(403, "POST", filesPath+"/"+step, plainJSON(body))
		nobody.want(401, "POST", filesPath+"/"+step, plainJSON(body))
	}
	equal(t, "nothing was written", f.tables(), before)
	equal(t, "nor offered", rosa.want(200, "GET", readPath+"/parts", "").at("can", "files"), false)
}

// The key and the names of files are nowhere but where the files are.
func TestFilesQuiet(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	f.match()
	noor := f.listed("11")
	f.copy(f.ada, 200, "11", noor[2])
	f.fake.Next(bamboohrtest.Says(404, "Surgery"), bamboohrtest.NoConnection)
	told := plainJSON(f.copy(f.ada, 422, "11", noor[0]).body) + plainJSON(f.copy(f.ada, 502, "11", noor[0]).body) + plainJSON(f.copy(f.ada, 422, "11", noor[1]).body)
	if strings.Contains(told, "pdf") || strings.Contains(told, "Surgery") || strings.Contains(told, theKey) {
		t.Errorf("an error says %s", told)
	}
	rows, err := f.db.Query(t.Context(), "SELECT relname FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if !slices.Contains(names, "log") {
		t.Fatalf("the tables are %v", names)
	}
	for _, name := range names {
		if got := f.text("SELECT count(*)::text FROM "+name+" x WHERE x::text LIKE '%Surgery%' AND $1 <> 'employee_files' OR x::text LIKE '%' || $2 || '%'", name, theKey); got != "0" {
			t.Errorf("%s has it", name)
		}
	}
}
