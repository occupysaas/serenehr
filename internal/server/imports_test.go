package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

const importsPath = "/api/serenehr/1/imports"

// choices are what the page sends beside the file.
type choices map[string]any

// upload sends a file with choices to one of the steps.
func upload(c *client, status int, step, file string, with choices) reply {
	t := c.site.t
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "secret name.csv")
	_, _ = io.WriteString(part, file)
	if with != nil {
		text, err := json.Marshal(with)
		if err != nil {
			t.Fatal(err)
		}
		_ = form.WriteField("choices", string(text))
	}
	_ = form.Close()
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.site.url+importsPath+step, &body)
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
		t.Fatalf("POST %s = %d %.2000s, want %d", step, answer.StatusCode, text, status)
	}
	out := reply{t: t}
	if err := json.Unmarshal(text, &out.body); err != nil {
		t.Fatal(err)
	}
	return out
}

// matched adds the suggested columns to choices that have none.
func matched(c *client, file string, with choices) choices {
	c.site.t.Helper()
	all := choices{}
	maps.Copy(all, with)
	if all["columns"] == nil {
		all["columns"] = upload(c, 200, "/columns", file, nil).at("suggestions")
	}
	return all
}

// told is a result in short: the four numbers, then each person with changes and problems.
func told(r reply) string {
	r.t.Helper()
	text := fmt.Sprintf("%v+ %v~ %v= %v-", r.at("added"), r.at("changed"), r.at("same"), r.at("leftOut"))
	for _, p := range r.at("people").([]any) {
		p := p.(map[string]any)
		text += fmt.Sprintf("; %v %v %v", p["line"], p["name"], p["what"])
		if p["what"] != "added" {
			for _, c := range p["changes"].([]any) {
				c := c.(map[string]any)
				text += fmt.Sprintf(" %v:%v>%v", c["field"], c["from"], c["to"])
			}
		}
		for _, c := range p["problems"].([]any) {
			c := c.(map[string]any)
			text += fmt.Sprintf(" !%v:%v:%v", c["field"], c["code"], c["value"])
		}
	}
	return text
}

func unclear(r reply) string {
	r.t.Helper()
	var all []string
	for _, u := range r.at("unclear").([]any) {
		u := u.(map[string]any)
		all = append(all, fmt.Sprintf("%v %v %v %v", u["what"], u["field"], u["value"], u["people"]))
	}
	return strings.Join(all, "; ")
}

// preview checks what a file would do.
func preview(c *client, file string, with choices, want string) reply {
	c.site.t.Helper()
	r := upload(c, 200, "/preview", file, matched(c, file, with))
	equal(c.site.t, "preview", told(r), want)
	return r
}

// imported previews a file and then imports it, which must do the same.
func imported(c *client, file string, with choices, want string) reply {
	c.site.t.Helper()
	with = matched(c, file, with)
	with["seen"] = preview(c, file, with, want).at("digest")
	r := upload(c, 200, "", file, with)
	equal(c.site.t, "import", told(r), want)
	return r
}

// spaced is all with spaces in between.
func spaced(all ...any) string { return strings.TrimSuffix(fmt.Sprintln(all...), "\n") }

func newImports(t *testing.T) (*site, *client, *clock) {
	t.Helper()
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	s := newSiteOf(t, &company.Company{Now: func() time.Time { return *now.at.Load() }})
	return s, s.signIn("ada@example.com"), now
}

// value reads one field of an employee.
func (s *site) value(ada *client, id, field string) any {
	s.t.Helper()
	return ada.want(200, "GET", people+"/"+id+"?fields="+field, "").at(field)
}

// tables counts the rows of every table and says when employees changed last.
func (s *site) tables() string {
	s.t.Helper()
	rows, err := s.db.Query(s.t.Context(), "SELECT relname FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace ORDER BY relname")
	if err != nil {
		s.t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			s.t.Fatal(err)
		}
		names = append(names, name)
	}
	var all []string
	for _, name := range append(names, "(SELECT unnest(array_agg(changed_at::text)) FROM employees GROUP BY changed_at) x") {
		var n int
		if err := s.db.QueryRow(s.t.Context(), "SELECT count(*) FROM "+name).Scan(&n); err != nil {
			s.t.Fatal(err)
		}
		all = append(all, fmt.Sprint(name, " ", n))
	}
	var last string
	if err := s.db.QueryRow(s.t.Context(), "SELECT coalesce(max(changed_at)::text, '') FROM employees").Scan(&last); err != nil {
		s.t.Fatal(err)
	}
	return strings.Join(append(all, last), "\n")
}

func TestImportPeople(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.options(ada, "department", "Workshop")
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","workEmail":"jonas@example.com","city":"Bonn"`)
	s.hire(ada, "Noa", "Levi", `,"employeeNumber":"3","workEmail":"noa@example.com","city":"Haifa"`)
	const file = "Employee #,First name,Last name,Work email,City,Department,Work phone,Pay,Kind of pay,Paid per\n" +
		"1,Mei,Tanaka,mei@example.com,Bonn,Workshop,'+1 555 0100,\"52,000.00\",Salary,Year\n" +
		"2,Jonas,Weber,jonas@example.com,Berlin,,,No access,No access,Kein Zugriff\n" +
		"3,Noa,Levi,noa@example.com,,,,,,\n" +
		"4,Rosa,Diaz,rosa@example.com,,,,,,\n"
	r := imported(ada, file, nil, "2+ 1~ 1= 0-; 2 Mei Tanaka added; 3 Jonas Weber changed city:Bonn>Berlin; 4 Noa Levi same; 5 Rosa Diaz added")
	equal(t, "unclear", unclear(r), "")
	var changes []string
	for _, c := range r.at("people", 0, "changes").([]any) {
		c := c.(map[string]any)
		equal(t, "nothing before", c["from"], nil)
		changes = append(changes, fmt.Sprint(c["field"], ":", c["to"]))
	}
	equal(t, "everything about someone new", strings.Join(changes, " "),
		"employeeNumber:1 firstName:Mei lastName:Tanaka workEmail:mei@example.com city:Bonn department:Workshop workPhone:+1 555 0100 payRate:52000.00 USD payType:Salary paidPer:Year")
	equal(t, "kept", s.value(ada, jonas, "city"), "Berlin")
	equal(t, "an account", s.value(ada, jonas, "workEmail"), "jonas@example.com")

	// Again, also with other upper and lower case: nothing changes, and nothing is noted.
	before := s.tables()
	for _, again := range []string{file, strings.ReplaceAll(strings.ReplaceAll(file, "@example.com", "@EXAMPLE.com"), "Workshop", "workSHOP")} {
		preview(ada, again, nil, "0+ 0~ 4= 0-; 2 Mei Tanaka same; 3 Jonas Weber same; 4 Noa Levi same; 5 Rosa Diaz same")
	}
	equal(t, "nothing is left of a preview", s.tables(), before)
	imported(ada, file, nil, "0+ 0~ 4= 0-; 2 Mei Tanaka same; 3 Jonas Weber same; 4 Noa Levi same; 5 Rosa Diaz same")
	equal(t, "people", len(ada.want(200, "GET", people, "").at("data").([]any)), 4)

	list := ada.want(200, "GET", importsPath, "").at("imports").([]any)
	equal(t, "imports", len(list), 2)
	first := list[1].(map[string]any)
	equal(t, "the first", spaced(first["by"], first["added"], first["changed"], first["same"], first["leftOut"]), "Ada Bello 2 1 1 0")
	var kept string
	if err := s.db.QueryRow(t.Context(), "SELECT string_agg(i::text, ' ') FROM imports i").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"secret", "Tanaka", "mei@", "Berlin"} {
		if strings.Contains(kept, private) {
			t.Errorf("%q is kept: %s", private, kept)
		}
	}

	// The next file is matched in the same way.
	upload(ada, 200, "/preview", "Code,Who\n1,Mei\n", choices{"columns": []string{"employeeNumber", "firstName"}})
	with := choices{"columns": []string{"employeeNumber", "preferredName"}}
	imported(ada, "Code,Who\n1,May\n", with, "0+ 1~ 0= 0-; 2 Mei Tanaka changed preferredName:<nil>>May")
	equal(t, "matched as before", fmt.Sprint(upload(ada, 200, "/columns", "who,code,City\nMay,1,\n", nil).at("suggestions")), "[preferredName employeeNumber city]")
}

func TestImportWho(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.hire(ada, "Mei", "Tanaka", `,"employeeNumber":"007","workEmail":"mei@example.com"`)
	jonas := s.hire(ada, "Jonas", "Weber", `,"workEmail":"jonas@example.com"`)
	const head = "Employee #,Work email,First name,Last name,City\n"
	for name, c := range map[string]struct{ line, want string }{
		"by number":                      {"007,,,,Bonn", "0+ 1~ 0= 0-; 2 Mei Tanaka changed city:<nil>>Bonn"},
		"by email without a number":      {",JONAS@example.com,,,Bonn", "0+ 1~ 0= 0-; 2 Jonas Weber changed city:<nil>>Bonn"},
		"by email, a number nobody has":  {"8,jonas@example.com,,,", "0+ 1~ 0= 0-; 2 Jonas Weber changed employeeNumber:<nil>>8"},
		"another email":                  {"007,m@example.com,,,", "0+ 1~ 0= 0-; 2 Mei Tanaka changed workEmail:mei@example.com>m@example.com"},
		"number and email of two people": {"007,jonas@example.com,,,Bonn", "0+ 0~ 0= 1-; 2 Mei Tanaka leftOut !workEmail:twoPeople:jonas@example.com"},
		"by email, with another number":  {"9,mei@example.com,,,Bonn", "0+ 0~ 0= 1-; 2 Mei Tanaka leftOut !employeeNumber:otherNumber:9"},
		"neither":                        {",,Rosa,Diaz,Bonn", "0+ 0~ 0= 1-; 2 Rosa Diaz leftOut !employeeNumber:noKey:"},
		"two lines for one": {"007,,,,Bonn\n,mei@example.com,,,Berlin\n5,r@example.com,Rosa,Diaz,\n5,,Rosa,Diaz,\n6,n@example.com,Noa,Levi,\n7,N@example.com,Noa,Levi,",
			"0+ 0~ 0= 6-; 2 Mei Tanaka leftOut !employeeNumber:twice:007; 3 Mei Tanaka leftOut !workEmail:twice:mei@example.com; 4 Rosa Diaz leftOut !employeeNumber:twice:5; 5 Rosa Diaz leftOut !employeeNumber:twice:5; 6 Noa Levi leftOut !workEmail:twice:n@example.com; 7 Noa Levi leftOut !workEmail:twice:N@example.com"},
		"the same name": {"12,,jonas,WEBER,", "0+ 0~ 0= 1-; 2 jonas WEBER leftOut !lastName:sameName:jonas WEBER"},
		// Excel wrote 007 as 7.
		"a number that is there twice, once with another's email": {"007,jonas@example.com,,,\n007,,,,Bonn",
			"0+ 0~ 0= 2-; 2 Mei Tanaka leftOut !workEmail:twoPeople:jonas@example.com; 3 Mei Tanaka leftOut !employeeNumber:twice:007"},
		"without its zeros":        {"7,,Mei,Tanaka,", "0+ 0~ 0= 1-; 2 Mei Tanaka leftOut !lastName:sameName:Mei Tanaka"},
		"someone new, no name":     {"12,,Rosa,,", "0+ 0~ 0= 1-; 2 Rosa leftOut !lastName:missing:"},
		"two new of the same name": {"12,,Rosa,Diaz,\n13,,Rosa,Diaz,", "2+ 0~ 0= 0-; 2 Rosa Diaz added; 3 Rosa Diaz added"},
	} {
		t.Log(name)
		preview(ada, head+c.line+"\n", nil, c.want)
	}
	imported(ada, head+"12,,jonas,WEBER,\n", choices{"sameName": true}, "1+ 0~ 0= 0-; 2 jonas WEBER added")
	equal(t, "the other one", s.value(ada, jonas, "employeeNumber"), nil)

	// Also under the preferred name.
	ada.want(200, "POST", people+"/"+jonas, `{"preferredName":"Joe"}`)
	preview(ada, head+"14,,Joe,Weber,\n", nil, "0+ 0~ 0= 1-; 2 Joe Weber leftOut !lastName:sameName:Joe Weber")
}

func TestImportWrongLine(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","workEmail":"jonas@example.com","city":"Bonn"`)
	const head = "Employee #,First name,Last name,Work email,City,Date of birth,Pay,Kind of pay,Paid per,Gender\n"
	r := imported(ada, head+
		"1,Mei,Tanaka,mei at example.com,Bonn,1990-02-30,,,,\n"+
		"2,Jonas,Weber,,Berlin,,a lot,Salary,Year,\n"+
		"3,Noa,Levi,JONAS@example.com,Bonn,1990-02-03,52000,Salary,,\n"+
		"4,Rosa,Diaz,rosa@example.com,"+strings.Repeat("x", 101)+",,,,,\n"+
		"5,Lena,Koch,lena@example.com,Bonn,1980-01-02,,,,\n", nil,
		"1+ 0~ 0= 4-; 2 Mei Tanaka leftOut !workEmail:wrong:mei at example.com !birthDate:date:1990-02-30; 3 Jonas Weber leftOut !payRate:amount:a lot; 4 Noa Levi leftOut !employeeNumber:otherNumber:3; 5 Rosa Diaz leftOut !city:tooLong:"+strings.Repeat("x", 101)+"; 6 Lena Koch added")
	equal(t, "cells of who is left out", fmt.Sprint(r.at("people", 1, "cells")), "[2 Jonas Weber  Berlin  a lot Salary Year ]")
	equal(t, "cells of others", r.at("people", 4).(map[string]any)["cells"], nil)
	equal(t, "nothing of the line", s.value(ada, jonas, "city"), "Bonn")
	preview(ada, head+"3,Noa,Levi,,,,52000,Salary,,\n", nil, "0+ 0~ 0= 1-; 2 Noa Levi leftOut !paidPer:missing:")
	// A person from the file has what another line wants.
	preview(ada, "Employee #,First name,Last name\n8,Rosa,\u0007\n", nil, "0+ 0~ 0= 1-; 2 Rosa \u0007 leftOut !lastName:wrong:\u0007")
}

func TestImportChoices(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.options(ada, "department", "Workshop", "Shop")
	ada.want(200, "PUT", "/api/v1/meta/lists/51", `{"options":[{"value":"Old","archived":"yes"}]}`)
	const file = "Employee #,First name,Last name,Department,Gender\n1,Mei,Tanaka,Werkstatt,Female\n2,Jonas,Weber,werkstatt,Männlich?\n3,Noa,Levi,Old,\n4,Rosa,Diaz,SHOP,\n"
	r := preview(ada, file, nil, "1+ 0~ 0= 3-; 2 Mei Tanaka leftOut !department:unclear:Werkstatt; 3 Jonas Weber leftOut !department:unclear:werkstatt !gender:unclear:Männlich?; 4 Noa Levi leftOut !department:unclear:Old; 5 Rosa Diaz added")
	equal(t, "unclear", unclear(r), "choice department Old 1; choice department Werkstatt 2; choice gender Männlich? 1")

	type value = map[string]any
	answers := func(werkstatt, gender value) choices {
		return choices{"values": value{"department": value{"Werkstatt": werkstatt, "Old": value{}}, "gender": value{"Männlich?": gender}}}
	}
	r = preview(ada, file, answers(value{"use": "Workshop"}, value{"use": "Male"}), "4+ 0~ 0= 0-; 2 Mei Tanaka added; 3 Jonas Weber added; 4 Noa Levi added; 5 Rosa Diaz added")
	equal(t, "replaced", spaced(r.at("people", 0, "changes", 3, "to"), r.at("people", 1, "changes", 4, "to"), len(r.at("people", 2, "changes").([]any))), "Workshop Male 3")
	equal(t, "clear", unclear(r), "")
	matchedFile := matched(ada, file, nil)["columns"]
	for name, values := range map[string]choices{
		"a choice that we don't have": answers(value{"use": "Nowhere"}, value{}),
		"an archived one":             answers(value{"use": "Old"}, value{}),
		"add a fixed choice":          answers(value{}, value{"add": true}),
	} {
		t.Log(name)
		values["columns"] = matchedFile
		upload(ada, 400, "/preview", file, values)
	}
	imported(ada, file, answers(value{"add": true}, value{}), "4+ 0~ 0= 0-; 2 Mei Tanaka added; 3 Jonas Weber added; 4 Noa Levi added; 5 Rosa Diaz added")
	var names string
	if err := s.db.QueryRow(t.Context(), "SELECT string_agg(name, ' ' ORDER BY name) FROM list_options WHERE list = 'department'").Scan(&names); err != nil {
		t.Fatal(err)
	}
	equal(t, "departments", names, "Old Shop Werkstatt Workshop")

	// Who has an archived one keeps it, and the same file is still the same.
	ada.want(200, "PUT", "/api/v1/meta/lists/51", `{"options":[{"id":`+s.optionID("department", "Shop")+`,"archived":"yes"}]}`)
	preview(ada, "Employee #,Department\n4,Shop\n", nil, "0+ 0~ 1= 0-; 2 Rosa Diaz same")

	// Dates and amounts that can be read in two ways.
	const written = "Employee #,Date of birth,Pay,Kind of pay,Paid per\n1,03/04/1990,,,\n2,,52.000,Salary,Year\n3,04/04/1990,,,\n4,1990-03-04,400,Salary,Year\n"
	r = preview(ada, written, nil, "0+ 2~ 0= 2-; 2 Mei Tanaka leftOut !birthDate:unclear:03/04/1990; 3 Jonas Weber leftOut !payRate:unclear:52.000; 4 Noa Levi changed birthDate:<nil>>1990-04-04; 5 Rosa Diaz changed birthDate:<nil>>1990-03-04 payRate:<nil>>400.00 USD payType:<nil>>Salary paidPer:<nil>>Year")
	equal(t, "unclear", unclear(r), "dates  03/04/1990 1; decimal  52.000 1")
	r = preview(ada, written, choices{"dates": "mdy", "decimal": ","}, "0+ 4~ 0= 0-; 2 Mei Tanaka changed birthDate:<nil>>1990-03-04; 3 Jonas Weber changed payRate:<nil>>52000.00 USD payType:<nil>>Salary paidPer:<nil>>Year; 4 Noa Levi changed birthDate:<nil>>1990-04-04; 5 Rosa Diaz changed birthDate:<nil>>1990-03-04 payRate:<nil>>400.00 USD payType:<nil>>Salary paidPer:<nil>>Year")
	equal(t, "clear", unclear(r), "")
}

// optionID is the id of a choice.
func (s *site) optionID(list, name string) (id string) {
	s.t.Helper()
	if err := s.db.QueryRow(s.t.Context(), "SELECT id::text FROM list_options WHERE list = $1 AND name = $2", list, name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func TestImportCustomFields(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	const customFields = "/api/serenehr/1/custom-fields"
	for _, f := range []string{
		`{"label":"Skills","type":"multilist","options":["Welding","Paint, lacquer","Sales"]}`,
		`{"label":"Buddy","type":"employee"}`, `{"label":"Bonus","type":"dollar"}`, `{"label":"Share","type":"percentage"}`, `{"label":"Has a key","type":"checkbox"}`,
	} {
		ada.want(201, "POST", customFields, f)
	}
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"77"`)
	const file = "Employee #;First name;Last name;Skills;Buddy;Bonus;Share;Has a key\n1;Mei;Tanaka;Sales, Paint, lacquer;77;1.500,50;12,5;TRUE\n2;Rosa;Diaz;Welding;Weber, Jonas;;;no\n3;Noa;Levi;Sales, Juggling;;;;\n4;Lena;Koch;;Nobody Here;;;\n"
	r := preview(ada, file, nil, "2+ 0~ 0= 2-; 2 Mei Tanaka added; 3 Rosa Diaz added; 4 Noa Levi leftOut !custom_skills:unclear:Sales, Juggling; 5 Lena Koch leftOut !custom_buddy:nobody:Nobody Here")
	equal(t, "unclear", unclear(r), "choice custom_skills Juggling 1")
	r = imported(ada, file, choices{"values": map[string]any{"custom_skills": map[string]any{"Juggling": map[string]any{"add": true}}}},
		"3+ 0~ 0= 1-; 2 Mei Tanaka added; 3 Rosa Diaz added; 4 Noa Levi added; 5 Lena Koch leftOut !custom_buddy:nobody:Nobody Here")
	var to []string
	for _, c := range r.at("people", 0, "changes").([]any)[3:] {
		to = append(to, fmt.Sprint(c.(map[string]any)["to"]))
	}
	equal(t, "values", strings.Join(to, " | "), "Sales, Paint, lacquer | Jonas Weber | 1500.50 USD | 12.5 | true")
	preview(ada, file, nil, "0+ 0~ 3= 1-; 2 Mei Tanaka same; 3 Rosa Diaz same; 4 Noa Levi same; 5 Lena Koch leftOut !custom_buddy:nobody:Nobody Here")
	equal(t, "nobody else", s.value(ada, jonas, "custom_buddy"), nil)
}

func TestImportPreview(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","city":"Bonn","birthDate":"1980-01-02"`)
	const file = "Employee #,First name,Last name,City,Date of birth,Department\n1,Mei,Tanaka,,,Workshop\n2,Jonas,Weber,Berlin,1980-01-03,\n"
	with := matched(ada, file, choices{"values": map[string]any{"department": map[string]any{"Workshop": map[string]any{"add": true}}}})
	const want = "1+ 1~ 0= 0-; 2 Mei Tanaka added; 3 Jonas Weber changed city:Bonn>Berlin birthDate:1980-01-02>1980-01-03"
	before := s.tables()
	with["seen"] = preview(ada, file, with, want).at("digest")
	after := s.tables()
	// Only that somebody opened something is left.
	equal(t, "after a preview", strings.Replace(after, "\nlog ", "\nlog +", 1), strings.Replace(bump(t, before, "log"), "\nlog ", "\nlog +", 1))
	entry := ada.want(200, "GET", logPath, "").at("results", 0).(map[string]any)
	equal(t, "opened", spaced(entry["by"], entry["action"], entry["fields"]), "Ada Bello view [birthDate city]")

	// Someone changes something in between.
	ada.want(200, "POST", people+"/"+jonas, `{"city":"Haifa"}`)
	before = s.tables()
	r := upload(ada, 409, "", file, with)
	equal(t, "the new preview", told(reply{t, r.at("result")}), strings.Replace(want, "Bonn", "Haifa", 1))
	equal(t, "nothing written", s.tables(), bump(t, before, "log"))
	delete(with, "seen")
	upload(ada, 409, "", file, with)
	with["seen"] = r.at("result", "digest")
	equal(t, "now", told(upload(ada, 200, "", file, with)), strings.Replace(want, "Bonn", "Haifa", 1))
	equal(t, "written", s.value(ada, jonas, "city"), "Berlin")
	entry = ada.want(200, "GET", logPath+"?employee="+jonas, "").at("results", 2).(map[string]any)
	equal(t, "in the log", spaced(entry["by"], entry["action"], entry["subject"]), "Ada Bello change employee")

	// One at a time.
	tx, err := s.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtext('serenehr.import'))"); err != nil {
		t.Fatal(err)
	}
	equal(t, "another one", upload(ada, 409, "/preview", file, with).at("error", "message"), "Another import is running.")
	_ = tx.Rollback(t.Context())
	upload(ada, 200, "/preview", file, with)
}

// bump adds one to the rows of a table in what tables says.
func bump(t *testing.T, text, table string) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		var n int
		if _, err := fmt.Sscanf(line, table+" %d", &n); err == nil {
			lines[i] = fmt.Sprint(table, " ", n+1)
			return strings.Join(lines, "\n")
		}
	}
	t.Fatalf("no table %s", table)
	return ""
}

func TestImportAccess(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	for _, one := range [][2]string{{"rosa@example.com", "Rosa Diaz"}, {"lena@example.com", "Lena Koch"}} {
		s.addUser(one[0], one[1], false)
	}
	rosa := s.hire(ada, "Rosa", "Diaz", "")
	mei := s.hire(ada, "Mei", "Tanaka", `,"employeeNumber":"1","reportsTo":"`+rosa+`","payRate":"100","payType":"Hourly","paidPer":"Hour"`)
	s.link(ada, rosa, "rosa@example.com")
	s.link(ada, mei, "mei@example.com")
	const file = "Employee #,First name,Last name,Pay,City,Department,Manager\n1,Mei,Tanaka,200,Bonn,Workshop,Rosa Diaz\n"
	all := []string{"employeeNumber", "firstName", "lastName", "payRate", "city", "department", "manager"}
	for status, someone := range map[int][]*client{403: {s.signIn("mei@example.com"), s.signIn("rosa@example.com"), s.signIn("lena@example.com")}, 401: {s.anonymous()}} {
		for _, c := range someone {
			for _, step := range []string{"/columns", "/preview", ""} {
				upload(c, status, step, file, choices{"columns": all})
			}
			c.want(status, "GET", importsPath, "")
		}
	}

	grant := func(field string) string { return fmt.Sprintf(`{"scope":"everyone","field":%q,"level":"edit"}`, field) }
	s.role(ada, "Hiring", s.number(ada, "lena@example.com"), `"employees.add"`,
		strings.Join([]string{grant("firstName"), grant("lastName"), grant("employeeNumber"), grant("department"), `{"scope":"everyone","field":"city","level":"view"}`, `{"scope":"department","field":"payRate","level":"edit"}`}, ","))
	lena := s.signIn("lena@example.com")
	r := upload(lena, 200, "/columns", file, nil)
	equal(t, "suggested", fmt.Sprintf("%q", r.at("suggestions")), `["employeeNumber" "firstName" "lastName" "" "" "department" ""]`)
	var names []string
	for _, f := range r.at("fields").([]any) {
		names = append(names, f.(map[string]any)["name"].(string))
	}
	slices.Sort(names)
	equal(t, "fields", strings.Join(names, " "), "department employeeNumber firstName jobDate lastName")
	equal(t, "may add choices", r.at("canAdd"), false)
	for i, name := range all {
		only := make([]string, len(all))
		only[0], only[i] = all[0], name
		status := 200
		if slices.Contains([]string{"payRate", "city", "manager"}, name) {
			status = 403
		}
		t.Log(name)
		upload(lena, status, "/preview", file, choices{"columns": only})
		if status == 200 {
			status = 409 // It isn't what was seen.
		}
		upload(lena, status, "", file, choices{"columns": only, "seen": "x"})
	}
	mayMatch := []string{"employeeNumber", "firstName", "lastName", "", "", "department", ""}
	add := map[string]any{"department": map[string]any{"Workshop": map[string]any{"add": true}}}
	upload(lena, 403, "/preview", file, choices{"columns": mayMatch, "values": add})
	upload(ada, 200, "/preview", file, choices{"columns": mayMatch, "values": add})
	lena.want(200, "GET", importsPath, "")

	for _, wrong := range []choices{
		nil, {}, {"columns": all[:3]}, {"columns": []string{"city", "city", "", "", "", "", ""}}, {"columns": []string{"photoUrl", "", "", "", "", "", ""}}, {"columns": []string{"shoeSize", "", "", "", "", "", ""}},
		{"columns": all, "dates": "x"}, {"columns": all, "decimal": ";"}, {"columns": all, "day": "2026-02-30"}, {"columns": all, "colour": "red"},
	} {
		upload(ada, 400, "/preview", file, wrong)
	}
	upload(ada, 400, "/columns", "A,B\n", nil)
	upload(ada, 413, "/columns", "A\n"+strings.Repeat(strings.Repeat("x", 1023)+"\n", 10*1024), nil)
	ada.want(400, "POST", importsPath+"/columns", `{}`)
}

// rowsOf are the days and values of a table's rows, oldest first.
func (s *site) rowsOf(ada *client, id, table string, names ...string) string {
	s.t.Helper()
	var all []string
	for _, row := range ada.want(200, "GET", people+"/"+id+"/tables/"+table, "").body.([]any) {
		row := row.(map[string]any)
		text := fmt.Sprint(row["date"])
		for _, name := range names {
			text += fmt.Sprint(" ", row[name])
		}
		all = append(all, text)
	}
	return strings.Join(all, "; ")
}

// idOf is the id of the employee with a number.
func (s *site) idOf(number string) (id string) {
	s.t.Helper()
	if err := s.db.QueryRow(s.t.Context(), "SELECT id::text FROM employees WHERE employee_number = $1", number).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func TestImportDays(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.options(ada, "department", "Workshop", "Shop", "Office")
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","hireDate":"2020-01-01","department":"Shop","payRate":"100","payType":"Hourly","paidPer":"Hour"`)
	const file = "Employee #,First name,Last name,Hire date,Department,Job since,Pay,Kind of pay,Paid per,Pay since,Employment status,Employment status since\n" +
		"1,Mei,Tanaka,2021-02-01,Workshop,2024-03-01,52000,Salary,Year,2025-01-01,Full-Time,2021-03-01\n" +
		"2,Jonas,Weber,,Office,,120,Hourly,Hour,2026-01-01,,\n" +
		"3,Noa,Levi,2027-01-04,Shop,,,,,,Part-Time,\n" +
		"4,Rosa,Diaz,2022-05-01,Shop,2020-01-01,,,,,,\n" +
		"5,Lena,Koch,,Shop,,,,,,,\n"
	const want = "4+ 1~ 0= 0-; 2 Mei Tanaka added; 3 Jonas Weber changed department:Shop>Office payRate:100.00 USD>120.00 USD payDate:<nil>>2026-01-01; 4 Noa Levi added; 5 Rosa Diaz added; 6 Lena Koch added"
	imported(ada, file, choices{"day": "2026-05-01"}, want)
	equal(t, "job from the file", s.rowsOf(ada, s.idOf("1"), "jobInfo", "department"), "2024-03-01 Workshop")
	equal(t, "pay from the file", s.rowsOf(ada, s.idOf("1"), "compensation", "rate"), "2025-01-01 52000.00 USD")
	equal(t, "status from the file", s.rowsOf(ada, s.idOf("1"), "employmentStatus", "employmentStatus"), "2021-03-01 Full-Time")
	equal(t, "the day that was chosen", s.rowsOf(ada, jonas, "jobInfo", "department"), "2020-01-01 Shop; 2026-05-01 Office")
	equal(t, "pay", s.rowsOf(ada, jonas, "compensation", "rate"), "2020-01-01 100.00 USD; 2026-01-01 120.00 USD")
	equal(t, "a hire date to come", s.rowsOf(ada, s.idOf("3"), "jobInfo", "department"), "2027-01-04 Shop")
	equal(t, "before the hire date", s.rowsOf(ada, s.idOf("4"), "jobInfo", "department"), "2020-01-01 Shop")
	equal(t, "without a hire date", s.rowsOf(ada, s.idOf("5"), "jobInfo", "department"), "2026-06-15 Shop")

	const same = "0+ 0~ 5= 0-; 2 Mei Tanaka same; 3 Jonas Weber same; 4 Noa Levi same; 5 Rosa Diaz same; 6 Lena Koch same"
	imported(ada, file, nil, same)
	imported(ada, file, choices{"day": "2026-07-01"}, same)

	// One before the newest goes in between, and what counts now stays.
	imported(ada, "Employee #,Department,Job since\n2,Workshop,2023-01-01\n", nil, "0+ 1~ 0= 0-; 2 Jonas Weber changed department:Shop>Workshop jobDate:<nil>>2023-01-01")
	equal(t, "in between", s.rowsOf(ada, jonas, "jobInfo", "department"), "2020-01-01 Shop; 2023-01-01 Workshop; 2026-05-01 Office")
	equal(t, "now", s.value(ada, jonas, "department"), "Office")
	preview(ada, "Employee #,Department,Job since\n2,Shop,2023-02-30\n", nil, "0+ 0~ 0= 1-; 2 Jonas Weber leftOut !jobDate:date:2023-02-30")
	r := preview(ada, "Employee #,Department,Job since\n2,Shop,02/03/2023\n", nil, "0+ 0~ 0= 1-; 2 Jonas Weber leftOut !jobDate:unclear:02/03/2023")
	equal(t, "unclear", unclear(r), "dates  02/03/2023 1")
}

func TestImportLeft(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.addUser("rosa@example.com", "Rosa Diaz", true)
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","hireDate":"2020-01-01","employmentHistoryStatus":"Full-Time"`)
	own := s.hire(ada, "Rosa", "Diaz", `,"employeeNumber":"9","hireDate":"2020-01-01","employmentHistoryStatus":"Full-Time"`)
	s.link(ada, own, "rosa@example.com")
	const head = "Employee #,First name,Last name,Hire date,Status,Employment status,Employment status since,Employment ended on,How it ended\n"
	const file = head +
		"1,Mei,Tanaka,2021-02-01,Inactive,,,2024-05-31,Voluntary\n" + // a day alone
		"2,Jonas,Weber,,Inactiv,,,,\n" + // no word that we know
		"3,Noa,Levi,2021-02-01,Inactive,,,,\n" + // since when?
		"4,Lena,Koch,2021-02-01,,Terminated,2025-01-31,,\n" +
		"5,Ada,Bello,2021-02-01,,Terminated,,,\n" + // since when?
		"6,Ben,Okoro,2021-02-01,Inaktiv,Retired,2025-03-31,,\n" +
		"7,Cleo,Marin,2021-02-01,Active,Full-Time,,2026-12-31,\n" // leaves in the future
	retired := choices{"values": map[string]any{"employmentHistoryStatus": map[string]any{"Retired": map[string]any{"add": true, "ends": true}}}}
	imported(ada, file, retired, "4+ 0~ 0= 3-; 2 Mei Tanaka added; 3 Jonas Weber leftOut !status:wrong:Inactiv; 4 Noa Levi leftOut !status:leftSince:Inactive; 5 Lena Koch added; 6 Ada Bello leftOut !employmentHistoryStatus:leftSince:Terminated; 7 Ben Okoro added; 8 Cleo Marin added")
	equal(t, "a day alone", s.rowsOf(ada, s.idOf("1"), "employmentStatus", "employmentStatus", "terminationType"), "2024-05-31 Terminated Voluntary")
	equal(t, "an ended status", s.rowsOf(ada, s.idOf("4"), "employmentStatus", "employmentStatus"), "2025-01-31 Terminated")
	equal(t, "a new one that ends", s.value(ada, s.idOf("6"), "status"), "Inactive")
	equal(t, "still here", s.value(ada, s.idOf("7"), "status"), "Active")
	equal(t, "leaves later", s.rowsOf(ada, s.idOf("7"), "employmentStatus", "employmentStatus"), "2021-02-01 Full-Time; 2026-12-31 Terminated")
	equal(t, "still there", s.value(ada, jonas, "status"), "Active")
	preview(ada, file, nil, "0+ 0~ 4= 3-; 2 Mei Tanaka same; 3 Jonas Weber leftOut !status:wrong:Inactiv; 4 Noa Levi leftOut !status:leftSince:Inactive; 5 Lena Koch same; 6 Ada Bello leftOut !employmentHistoryStatus:leftSince:Terminated; 7 Ben Okoro same; 8 Cleo Marin same")

	for line, want := range map[string]string{
		// What is already so needs no day.
		"4,,,,Inactive,Terminated,,,":        "0+ 0~ 1= 0-; 2 Lena Koch same",
		"4,,,,Active,,,,":                    "0+ 0~ 0= 1-; 2 Lena Koch leftOut !status:backSince:Active",
		"4,,,,Active,Part-Time,2026-06-01,,": "0+ 1~ 0= 0-; 2 Lena Koch changed status:Inactive>Active employmentHistoryStatus:Terminated>Part-Time statusDate:<nil>>2026-06-01 terminationDate:2025-01-31><nil>",
		// The row that is there would have to be corrected.
		"4,,,,,,,2025-02-28,": "0+ 0~ 0= 1-; 2 Lena Koch leftOut !terminationDate:leftBefore:2025-02-28",
		"2,,,,,,,2026-06-30,": "0+ 1~ 0= 0-; 2 Jonas Weber changed status:Active>Inactive employmentHistoryStatus:Full-Time>Terminated terminationDate:<nil>>2026-06-30",
	} {
		preview(ada, head+line+"\n", nil, want)
	}

	// The importer's own last day.
	rosa := s.signIn("rosa@example.com")
	imported(rosa, "Employee #,Employment ended on,City\n9,2026-01-31,\n2,,Bonn\n", nil, "0+ 2~ 0= 0-; 2 Rosa Diaz changed terminationDate:<nil>>2026-01-31; 3 Jonas Weber changed city:<nil>>Bonn")
	equal(t, "gone", s.value(ada, own, "status"), "Inactive")
	equal(t, "the others too", s.value(ada, jonas, "city"), "Bonn")
}

func TestImportManagers(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.options(ada, "department", "Shop")
	const head = "Employee #,First name,Last name,Work email,Manager,Department,Hire date\n"
	const file = head +
		"1,Mei,Tanaka,mei@example.com,9,Shop,2021-02-01\n" +
		"2,Jonas,Weber,jonas@example.com,rosa@example.com,,2021-02-01\n" +
		"3,Noa,Levi,,Jonas Weber,,2021-02-01\n" +
		"4,Lena,Koch,,\"Weber, Jonas\",,2021-02-01\n" +
		"5,Ben,Okoro,,Nobody Here,,2021-02-01\n" +
		"6,Sam,Twin,,,,2021-02-01\n" +
		"7,Sam,Twin,,sam twin,,2021-02-01\n" +
		"8,Bad,Line,not an address,,,2021-02-01\n" +
		"10,Cleo,Marin,,Bad Line,,2021-02-01\n" +
		"11,Dana,Cole,,11,,2021-02-01\n" +
		"9,Rosa,Diaz,rosa@example.com,,,2021-02-01\n"
	imported(ada, file, nil, "10+ 0~ 0= 1-; 2 Mei Tanaka added; 3 Jonas Weber added; 4 Noa Levi added; 5 Lena Koch added; 6 Ben Okoro added !manager:managerUnknown:Nobody Here; 7 Sam Twin added; 8 Sam Twin added !manager:managerSeveral:sam twin; 9 Bad Line leftOut !workEmail:wrong:not an address; 10 Cleo Marin added !manager:managerLeftOut:Bad Line; 11 Dana Cole added !manager:managerCircle:11; 12 Rosa Diaz added")
	leads := func(numbers ...string) string {
		t.Helper()
		var all []string
		for _, number := range numbers {
			all = append(all, fmt.Sprint(s.value(ada, s.idOf(number), "supervisor")))
		}
		return strings.Join(all, ", ")
	}
	equal(t, "managers", leads("1", "2", "3", "4", "5", "9"), "Rosa Diaz, Rosa Diaz, Jonas Weber, Jonas Weber, <nil>, <nil>")
	equal(t, "one row for job and manager", s.rowsOf(ada, s.idOf("1"), "jobInfo", "department", "reportsTo"), "2021-02-01 Shop Rosa Diaz")

	// Running again fills in who was missing. Others are the same.
	fixed := strings.Replace(file, "not an address", "", 1)
	imported(ada, fixed, nil, "1+ 1~ 9= 0-; 2 Mei Tanaka same; 3 Jonas Weber same; 4 Noa Levi same; 5 Lena Koch same; 6 Ben Okoro same !manager:managerUnknown:Nobody Here; 7 Sam Twin same; 8 Sam Twin same !manager:managerSeveral:sam twin; 9 Bad Line added; 10 Cleo Marin changed manager:<nil>>Bad Line; 11 Dana Cole same !manager:managerCircle:11; 12 Rosa Diaz same")

	// Also by the preferred name, and somebody who isn't in the file.
	ada.want(200, "POST", people+"/"+s.idOf("9"), `{"preferredName":"Rosie"}`)
	imported(ada, "Employee #,Manager\n5,Rosie Diaz\n10,rosa diaz\n", nil, "0+ 2~ 0= 0-; 2 Ben Okoro changed manager:<nil>>Rosie Diaz; 3 Cleo Marin changed manager:Bad Line>Rosie Diaz")

	// Someone who is here can be left out too.
	preview(ada, "Employee #,Manager,Work email\n5,3,\n3,,not an address\n10,9,\n", nil, "0+ 0~ 2= 1-; 2 Ben Okoro same !manager:managerLeftOut:3; 3 Noa Levi leftOut !workEmail:wrong:not an address; 4 Cleo Marin same")

	// Two swap places: Jonas leads Noa, and now Noa leads Jonas. Someone between them stays.
	imported(ada, "Employee #,Manager\n2,3\n3,9\n", nil, "0+ 2~ 0= 0-; 2 Jonas Weber changed manager:Rosie Diaz>Noa Levi; 3 Noa Levi changed manager:Jonas Weber>Rosie Diaz")
	// Now Rosa, Noa, Jonas, Lena. Rosa goes below Lena, and only Jonas moves, to nobody they know.
	imported(ada, "Employee #,Manager\n9,4\n2,6\n", nil, "0+ 2~ 0= 0-; 2 Rosa Diaz changed manager:<nil>>Lena Koch; 3 Jonas Weber changed manager:Noa Levi>Sam Twin")

	// Three in a circle, and one below them.
	circle := head + "21,A,One,,22,,\n22,B,Two,,23,,\n23,C,Three,,21,,\n24,D,Four,,21,,\n"
	imported(ada, circle, nil, "4+ 0~ 0= 0-; 2 A One added !manager:managerCircle:22; 3 B Two added !manager:managerCircle:23; 4 C Three added !manager:managerCircle:21; 5 D Four added")
	equal(t, "none of the circle", leads("21", "22", "23", "24"), "<nil>, <nil>, <nil>, A One")
	// With someone who has no line: Sam leads Jonas, so Sam can't be below Jonas.
	preview(ada, "Employee #,Manager\n6,2\n", nil, "0+ 0~ 1= 0-; 2 Sam Twin same !manager:managerCircle:2")

	// Fifty in a row, turned round.
	down, up := "Employee #,First name,Last name,Manager\n", "Employee #,Manager\n"
	for i := range 50 {
		below, above := "", ""
		if i > 0 {
			below = fmt.Sprint(99 + i)
		}
		if i < 49 {
			above = fmt.Sprint(101 + i)
		}
		down += fmt.Sprintf("%d,P%d,Row,%s\n", 100+i, i, below)
		up += fmt.Sprintf("%d,%s\n", 100+i, above)
	}
	with := matched(ada, down, nil)
	with["seen"] = upload(ada, 200, "/preview", down, with).at("digest")
	equal(t, "a row", upload(ada, 200, "", down, with).at("added"), 50.0)
	with = matched(ada, up, nil)
	r := upload(ada, 200, "/preview", up, with)
	// The last one has an empty cell and keeps its manager, so the row is a circle.
	equal(t, "a circle through who isn't changed", r.at("people", 0, "problems", 0, "code"), "managerCircle")
	up = strings.Replace(up, "149,\n", "149,9\n", 1)
	r = upload(ada, 200, "/preview", up, with)
	equal(t, "turned round", r.at("changed"), 50.0)
	equal(t, "without a problem", len(r.at("people", 0, "problems").([]any)), 0)
}

// A list from our reports is a file that people change and bring back.
func TestImportOwnExport(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.options(ada, "department", "Workshop")
	s.options(ada, "division", "North, East")
	s.options(ada, "location", "Haifa")
	s.options(ada, "jobTitle", "Mechanic")
	s.options(ada, "compensationChangeReason", "Annual raise")
	custom := map[string]string{}
	for label, kind := range map[string]string{"Bonus": "money", "Trained": "checkbox", "Share": "percentage", "Notes": "textarea"} {
		custom[label] = ada.want(201, "POST", "/api/serenehr/1/custom-fields", fmt.Sprintf(`{"label":%q,"type":%q,"group":"custom"}`, label, kind)).at("name").(string)
	}
	rosa := s.hire(ada, "Rosa", "Diaz", `,"employeeNumber":"1","hireDate":"2020-01-01"`)
	mei := s.hire(ada, "Mei", "Tanaka", fmt.Sprintf(`,"employeeNumber":"007","workEmail":"mei@example.com","middleName":"-","preferredName":"=May","hireDate":"2021-02-03","birthDate":"1990-03-04",
		"gender":"Female","maritalStatus":"Married","city":"Köln; Süd","workPhone":"+1 555 0100",%q:"100.50 EUR",%q:"true",%q:"12.5",%q:"two\nlines"`, custom["Bonus"], custom["Trained"], custom["Share"], custom["Notes"]))
	for table, row := range map[string]string{
		"jobInfo":          fmt.Sprintf(`{"date":"2021-02-03","jobTitle":"Mechanic","department":"Workshop","division":"North, East","location":"Haifa","reportsTo":%q}`, rosa),
		"compensation":     `{"date":"2021-02-03","rate":"52000.00 EUR","type":"Salary","paidPer":"Year","reason":"Annual raise","comment":"First"}`,
		"employmentStatus": `{"date":"2021-02-03","employmentStatus":"Full-Time","comment":"Second"}`,
	} {
		ada.want(200, "POST", people+"/"+mei+"/tables/"+table, row)
	}
	var names []string
	for _, f := range ada.want(200, "GET", "/api/serenehr/1/reports/fields", "").at("fields").([]any) {
		names = append(names, f.(map[string]any)["name"].(string))
	}
	list, _ := json.Marshal(names)
	export := func(language string) string {
		return wantText(t, ada, 200, "POST", "/api/serenehr/1/reports/export", fmt.Sprintf(`{"language":%q,"choices":{"fields":%s,"who":"all","day":"","filters":[],"sort":"displayName","down":true}}`, language, list))
	}
	first := ""
	// After an import, the two columns called "Comment" are still told apart.
	file := export("en")
	imported(ada, file, nil, "0+ 0~ 2= 0-; 2 Rosa Diaz same; 3 Mei Tanaka same")
	for i, language := range []string{"en", "de", "fr", "pt-BR", "he"} {
		file := export(language)
		columns := upload(ada, 200, "/columns", file, nil).at("suggestions").([]any)
		if first == "" {
			first = fmt.Sprint(columns)
			for _, to := range []string{"employeeNumber", "manager", "jobDate", "payDate", "statusDate", "payRate", "compensationComment", "employmentStatusComment", custom["Bonus"], custom["Notes"]} {
				if !slices.Contains(columns, any(to)) {
					t.Errorf("no column is matched with %s: %v", to, columns)
				}
			}
		}
		equal(t, "columns in "+language, fmt.Sprint(columns), first)
		equal(t, "nothing to ask in "+language, unclear(preview(ada, file, nil, "0+ 0~ 2= 0-; 2 Rosa Diaz same; 3 Mei Tanaka same")), "")

		// The same person under another name has all of it too.
		number := fmt.Sprint(100 + i)
		copied := strings.NewReplacer("007", number, "mei@", "mei"+number+"@", "Tanaka", "Copy"+number).Replace(file)
		r := upload(ada, 200, "/preview", copied, matched(ada, copied, nil))
		equal(t, "nothing to ask about someone new in "+language, unclear(r), "")
		var changes []string
		for _, p := range r.at("people").([]any) {
			if p := p.(map[string]any); p["what"] == "added" {
				for _, c := range p["changes"].([]any) {
					c := c.(map[string]any)
					changes = append(changes, fmt.Sprint(c["field"], ":", c["to"]))
				}
			}
			if problems := p.(map[string]any)["problems"].([]any); len(problems) > 0 {
				t.Errorf("problems in %s: %v", language, problems)
			}
		}
		all := strings.Join(changes, "|") + "|"
		for _, want := range []string{"payRate:52000.00 EUR", "payType:Salary", "paidPer:Year", "gender:Female", "division:North, East", "preferredName:=May", "middleName:-", "city:Köln; Süd",
			"employmentHistoryStatus:Full-Time", "compensationComment:First", "employmentStatusComment:Second", custom["Bonus"] + ":100.50 EUR", custom["Trained"] + ":true", custom["Notes"] + ":two\nlines"} {
			if !strings.Contains(all, want+"|") {
				t.Errorf("%s has no %q: %s", language, want, all)
			}
		}
	}
}

// Someone saves a person while the import runs, after the preview.
func TestImportMeanwhile(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","city":"Bonn"`)
	const file = "Employee #,City\n2,Berlin\n"
	with := matched(ada, file, nil)
	with["seen"] = preview(ada, file, with, "0+ 1~ 0= 0-; 2 Jonas Weber changed city:Bonn>Berlin").at("digest")
	tx, err := s.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "UPDATE employees SET city = 'Haifa' WHERE id = $1", jonas); err != nil {
		t.Fatal(err)
	}
	answer := make(chan reply)
	go func() {
		defer close(answer)
		answer <- upload(ada, 409, "", file, with)
	}()
	for waits := false; !waits; {
		if err := s.db.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waits); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, ok := <-answer
	if !ok {
		t.FailNow()
	}
	equal(t, "the new preview", told(reply{t, r.at("result")}), "0+ 1~ 0= 0-; 2 Jonas Weber changed city:Haifa>Berlin")
	equal(t, "kept", s.value(ada, jonas, "city"), "Haifa")
}

// A preview must not tell who has an address or a name to someone who may not see those.
func TestImportHiddenNames(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	s.addUser("lena@example.com", "Lena Koch", false)
	buddy := ada.want(201, "POST", "/api/serenehr/1/custom-fields", `{"label":"Buddy","type":"employee","group":"custom"}`).at("name").(string)
	s.hire(ada, "Rosalind", "Diaz", `,"employeeNumber":"9","workEmail":"rosa@example.com","preferredName":"Rosa"`)
	s.hire(ada, "Mei", "Tanaka", `,"employeeNumber":"1"`)
	grant := func(field, level string) string {
		return fmt.Sprintf(`{"scope":"everyone","field":%q,"level":%q}`, field, level)
	}
	s.role(ada, "Hiring", s.number(ada, "lena@example.com"), `"employees.add"`,
		strings.Join([]string{grant("employeeNumber", "edit"), grant("supervisor", "edit"), grant(buddy, "edit"), grant("firstName", "view"), grant("lastName", "view"), grant("preferredName", "view")}, ","))
	lena := s.signIn("lena@example.com")
	for text, known := range map[string]bool{"9": true, "Rosa Diaz": true, "rosa@example.com": false, "Rosalind Diaz": true, "nobody@example.com": false} {
		file := "Employee #,Manager,Buddy\n1," + text + ",\n"
		r := upload(lena, 200, "/preview", file, choices{"columns": []string{"employeeNumber", "manager", ""}})
		want := "0+ 0~ 1= 0-; 2 Mei Tanaka same !manager:managerUnknown:" + text
		if known {
			want = "0+ 1~ 0= 0-; 2 Mei Tanaka changed manager:<nil>>Rosa Diaz"
		}
		equal(t, "manager "+text, told(r), want)
		r = upload(lena, 200, "/preview", file[:len(file)-2]+","+text+"\n", choices{"columns": []string{"employeeNumber", "", buddy}})
		want = "0+ 0~ 0= 1-; 2 Mei Tanaka leftOut !" + buddy + ":nobody:" + text
		if known {
			want = "0+ 1~ 0= 0-; 2 Mei Tanaka changed " + buddy + ":<nil>>Rosa Diaz"
		}
		equal(t, "buddy "+text, told(r), want)
	}
	// Without the names, they aren't shown or found either.
	s.role(ada, "Hiring", s.number(ada, "lena@example.com"), `"employees.add"`, strings.Join([]string{grant("employeeNumber", "edit"), grant("supervisor", "edit")}, ","))
	r := upload(lena, 200, "/preview", "Employee #,Manager\n1,Rosa Diaz\n", choices{"columns": []string{"employeeNumber", "manager"}})
	equal(t, "without names", told(r), "0+ 0~ 1= 0-; 2  same !manager:managerUnknown:Rosa Diaz")
}

// What the preview doesn't say must not happen.
func TestImportSaysAll(t *testing.T) {
	t.Parallel()
	s, ada, _ := newImports(t)
	jonas := s.hire(ada, "Jonas", "Weber", `,"employeeNumber":"2","hireDate":"2020-01-01","employmentHistoryStatus":"Full-Time"`)
	const both = "Employee #,Employment status,Employment status since,Employment ended on\n2,Part-Time,2025-01-01,2026-05-31\n"
	imported(ada, both, nil, "0+ 1~ 0= 0-; 2 Jonas Weber changed employmentHistoryStatus:Full-Time>Part-Time statusDate:<nil>>2025-01-01 employmentHistoryStatus:Part-Time>Terminated terminationDate:<nil>>2026-05-31")
	equal(t, "both rows", s.rowsOf(ada, jonas, "employmentStatus", "employmentStatus"), "2020-01-01 Full-Time; 2025-01-01 Part-Time; 2026-05-31 Terminated")
	imported(ada, both, nil, "0+ 0~ 1= 0-; 2 Jonas Weber same")

	// A choice of someone who is left out isn't added. The next one who has it still gets it.
	add := map[string]any{"use": "", "add": true}
	with := choices{"values": map[string]any{"department": map[string]any{"Attic": add, "Cellar": add}}}
	const file = "Employee #,First name,Last name,Department,Work email\n21,A,One,Attic,no address\n22,B,Two,Cellar,not an address\n23,C,Three,Cellar,\n"
	imported(ada, file, with, "1+ 0~ 0= 2-; 2 A One leftOut !workEmail:wrong:no address; 3 B Two leftOut !workEmail:wrong:not an address; 4 C Three added")
	var names string
	if err := s.db.QueryRow(t.Context(), "SELECT string_agg(name, ' ' ORDER BY name) FROM list_options WHERE list = 'department'").Scan(&names); err != nil {
		t.Fatal(err)
	}
	equal(t, "departments", names, "Cellar")

	// Two of the same name change their numbers after the preview.
	sam, tom := s.hire(ada, "Sam", "Twin", `,"employeeNumber":"6"`), s.hire(ada, "Sam", "Twin", `,"employeeNumber":"7"`)
	for _, file := range []string{"Employee #,Manager\n2,6\n", "Employee #,City\n6,Bonn\n"} {
		with := matched(ada, file, nil)
		with["seen"] = upload(ada, 200, "/preview", file, with).at("digest")
		for _, change := range [][2]string{{sam, "60"}, {tom, "6"}, {sam, "7"}} {
			ada.want(200, "POST", people+"/"+change[0], fmt.Sprintf(`{"employeeNumber":%q}`, change[1]))
		}
		upload(ada, 409, "", file, with)
		sam, tom = tom, sam
	}
}

// Each column can be written in its own way.
func TestImportColumnsDiffer(t *testing.T) {
	t.Parallel()
	_, ada, _ := newImports(t)
	share := ada.want(201, "POST", "/api/serenehr/1/custom-fields", `{"label":"Share","type":"percentage","group":"custom"}`).at("name").(string)
	const file = "Employee #,First name,Last name,Hire date,Date of birth,Share,Pay,Kind of pay,Paid per\n1,Mei,Tanaka,12/31/2020,03/04/1990,12.50,52.000,Salary,Year\n"
	r := preview(ada, file, nil, "0+ 0~ 0= 1-; 2 Mei Tanaka leftOut !birthDate:unclear:03/04/1990 !payRate:unclear:52.000")
	equal(t, "asked", unclear(r), "dates  03/04/1990 1; decimal  52.000 1")
	r = preview(ada, file, choices{"dates": "dmy", "decimal": ","}, "1+ 0~ 0= 0-; 2 Mei Tanaka added")
	got := map[string]any{}
	for _, c := range r.at("people", 0, "changes").([]any) {
		c := c.(map[string]any)
		got[c["field"].(string)] = c["to"]
	}
	equal(t, "values", spaced(got["hireDate"], got["birthDate"], got[share], got["payRate"]), "2020-12-31 1990-04-03 12.50 52000.00 USD")
}
