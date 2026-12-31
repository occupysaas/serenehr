package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/imports"
)

// again makes a value of another type with the same JSON.
func again[T any](t *testing.T, v any) (to T) {
	t.Helper()
	if err := json.Unmarshal([]byte(plainJSON(v)), &to); err != nil {
		t.Fatal(err)
	}
	return to
}

// readAll reads everything that may be read, as the page does.
func readAll(c *client) *imports.Snapshot {
	t := c.site.t
	t.Helper()
	layout := ask(c, 200, "layout", nil)
	s := again[imports.Snapshot](t, layout.body)
	s.Rows, s.More = map[string][]bamboohr.Row{}, map[string][]string{}
	var listed, others, tables []string
	for _, f := range s.Fields {
		switch {
		case f.Never:
		case f.Listed:
			listed = append(listed, f.Name)
		default:
			others = append(others, f.Name)
		}
	}
	for _, one := range s.Tables {
		if one.Never {
			continue
		}
		tables = append(tables, one.Name)
		var columns []string
		for _, column := range one.Columns {
			if !column.Never {
				columns = append(columns, column.Name)
			}
		}
		answer := ask(c, 200, "table", object{"table": one.Name, "columns": columns})
		s.Rows[one.Name] = again[[]bamboohr.Row](t, answer.at("rows"))
		s.More[one.Name] = again[[]string](t, answer.at("more"))
	}
	with := object{"fields": listed, "tables": tables}
	for {
		page := ask(c, 200, "people", with)
		s.Total = again[int](t, page.at("total"))
		s.People = append(s.People, again[[]bamboohr.Person](t, page.at("people"))...)
		if page.at("next") == nil {
			break
		}
		with["cursor"] = page.at("next")
	}
	for i, p := range s.People {
		if len(others) == 0 {
			break
		}
		for name, value := range ask(c, 200, "person", object{"person": p.ID, "fields": others}).at("values").(map[string]any) {
			s.People[i].Values[name] = value
		}
	}
	return &s
}

// account sends what was read, and choices unless they are nil, to one of the steps.
func account(c *client, status int, step string, snapshot, with any) reply {
	t := c.site.t
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range map[string]any{"snapshot": snapshot, "choices": with} {
		if value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok {
			text = plainJSON(value)
		}
		_ = form.WriteField(name, text)
	}
	_ = form.Close()
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.site.url+readPath+step, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	answer, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	text, _ := io.ReadAll(answer.Body)
	if answer.StatusCode != status {
		t.Fatalf("POST %s = %d %.3000s, want %d", step, answer.StatusCode, text, status)
	}
	out := reply{t: t}
	if err := json.Unmarshal(text, &out.body); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAccountReport(t *testing.T) {
	t.Parallel()
	fake := acme()
	s, ada, _ := newAccount(t, fake)
	fake.PageSize = 2
	fake.Hide("12", "birthDate")
	read := readAll(ada)
	before := s.tables()
	r := account(ada, 200, "/report", read, nil)
	equal(t, "people", spaced(r.at("people"), r.at("left"), r.at("noName"), r.at("noStatus"), r.at("notCame"), r.at("gaps"), r.at("otherSite")), "3 1 0 0 0 true ")
	var missing []string
	for _, f := range again[[]imports.FieldReport](t, r.at("fields")) {
		if f.Missing > 0 || f.Out != "" {
			missing = append(missing, fmt.Sprint(f.Name, " ", f.Missing, f.Out))
		}
	}
	equal(t, "missing", strings.Join(missing, "; "), "dateOfBirth 1; age 0derived; ssn 0never; 4340 1; customDesk 1; customLanguages 2; customBudget 2; customBuddy 2")
	var tables []string
	for _, one := range again[[]imports.TableReport](t, r.at("tables")) {
		tables = append(tables, strings.TrimSpace(fmt.Sprint(one.Name, " ", one.Rows, " ", one.Out, one.More)))
	}
	equal(t, "tables", strings.Join(tables, "; "), "jobInfo 2 []; compensation 1 [unheardOf]; employmentStatus 1 []; employeeEducation 1 []; customReviews 0 []; employeeCreditCards 0 never[]")
	equal(t, "a suggestion", spaced(r.at("suggested", "fields", "9"), r.at("suggested", "fields", "4340"), r.at("suggested", "tables", "jobInfo", "to")), "birthDate new jobInfo")
	equal(t, "what is here", s.tables(), before)

	account(ada, 400, "/report", nil, nil)
	equal(t, "nonsense", account(ada, 400, "/report", "{", nil).at("error", "fields", "reason"), "snapshot")
	account(ada, 413, "/report", strings.Repeat(" ", 32<<20+1), nil)
	mei := s.signIn("mei@example.com")
	account(mei, 403, "/report", read, nil)
	account(s.anonymous(), 401, "/report", read, nil)
}
