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

	ours := again[imports.Ours](t, r.at("ours"))
	names := func(all []imports.OurField) string {
		var text []string
		for _, f := range all {
			text = append(text, f.Name)
		}
		return " " + strings.Join(text, " ") + " "
	}
	equal(t, "ours", spaced(strings.Contains(names(ours.Fields), " firstName "), strings.Contains(names(ours.Fields), " payRate "), strings.Contains(names(ours.Columns), " payRate "),
		strings.Contains(names(ours.Columns), " supervisor "), strings.Contains(names(ours.Fields), " status ")), "true false true true false")
	equal(t, "our tables", spaced(ours.Tables[0].Name, ours.Tables[1].Columns[0]), "jobInfo {rate payRate}")

	account(ada, 400, "/report", nil, nil)
	equal(t, "nonsense", account(ada, 400, "/report", "{", nil).at("error", "fields", "reason"), "snapshot")
	account(ada, 413, "/report", strings.Repeat(" ", 32<<20+1), nil)
	mei := s.signIn("mei@example.com")
	account(mei, 403, "/report", read, nil)
	account(s.anonymous(), 401, "/report", read, nil)
}

// suggested are the choices that the report suggests, with every gap accepted.
func suggested(c *client, read any) *imports.AccountChoices {
	c.site.t.Helper()
	with := again[imports.AccountChoices](c.site.t, account(c, 200, "/report", read, nil).at("suggested"))
	with.Gaps = true
	return &with
}

// onlyPeople are the suggested choices without any table.
func onlyPeople(c *client, read any) *imports.AccountChoices {
	c.site.t.Helper()
	with := suggested(c, read)
	with.Tables = map[string]imports.TableChoice{}
	return with
}

// foresee checks what importing an account would do.
func foresee(c *client, read any, with *imports.AccountChoices, want string) reply {
	c.site.t.Helper()
	r := account(c, 200, "/preview", read, with)
	equal(c.site.t, "preview", told(r), want)
	return r
}

// bring previews an account and then imports it, which must do the same.
func bring(c *client, read any, with *imports.AccountChoices, want string) reply {
	c.site.t.Helper()
	with.Seen, _ = foresee(c, read, with, want).at("digest").(string)
	r := account(c, 200, "", read, with)
	equal(c.site.t, "import", told(r), want)
	return r
}

// add says that these choices of a field are new.
func add(with *imports.AccountChoices, field string, names ...string) {
	if with.Values == nil {
		with.Values = map[string]map[string]imports.Value{}
	}
	if with.Values[field] == nil {
		with.Values[field] = map[string]imports.Value{}
	}
	for _, name := range names {
		with.Values[field][name] = imports.Value{Add: true}
	}
}

// text reads one text from the database.
func (s *site) text(query string, args ...any) (text string) {
	s.t.Helper()
	if err := s.db.QueryRow(s.t.Context(), query, args...).Scan(&text); err != nil {
		s.t.Fatal(err)
	}
	return text
}

// person builds an object for the made-up account.
func person(id, first, last string, more object) object {
	one := object{"id": id, "firstName": first, "lastName": last, "status": "Active"}
	for name, value := range more {
		one[name] = value
	}
	return one
}

const customOf = `SELECT coalesce(string_agg(f.name || '=' || CASE WHEN f.type = 'list' THEN (SELECT name || CASE WHEN archived THEN ' (archived)' ELSE '' END FROM list_options WHERE id::text = v.value)
	WHEN f.type = 'multilist' THEN (SELECT string_agg(o.name, '+' ORDER BY n) FROM jsonb_array_elements_text(v.value::jsonb) WITH ORDINALITY x(id, n) JOIN list_options o ON o.id::text = x.id) ELSE v.value END, '; ' ORDER BY f.name), '')
	FROM custom_field_values v JOIN custom_fields f ON f.id = v.field_id JOIN employees e ON e.id = v.employee_id WHERE e.first_name = $1`

func TestAccountPeople(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Fields = append(fake.Fields, object{"id": 4345, "name": "Remote", "type": "bool", "alias": "customRemote"}, object{"id": 4346, "name": "Since", "type": "date", "alias": "customSince"},
		object{"id": 4347, "name": "Hologram", "type": "hologram", "alias": "customHologram"})
	fake.People[0]["customRemote"], fake.People[0]["customSince"] = "yes", "2021-02-03"
	s, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	const wrong = "3+ 0~ 0= 0-; 1 Noor Haddad added; 2 Ivo Marin added; 3 Pia Holm added"
	r := account(ada, 200, "/preview", read, with)
	equal(t, "unclear", unclear(r), "choice new:4342 Arabic 1; choice new:4342 Dutch, old 1")
	equal(t, "until it is clear", told(r), "2+ 0~ 0= 1-; 1 Noor Haddad leftOut !new:4342:unclear:Arabic, Dutch, old; 2 Ivo Marin added !new:4344:managerLeftOut:11; 3 Pia Holm added")
	add(with, "new:4342", "Arabic", "Dutch, old")
	before := s.tables()
	r = foresee(ada, read, with, wrong)
	equal(t, "a preview leaves nothing", s.tables(), before)
	equal(t, "new", plainJSON(r.at("made")), `[{"key":"new:4340","label":"Favorite Tea"},{"key":"new:4341.1","label":"Desk"},{"key":"new:4342","label":"Languages"},{"key":"new:4343","label":"Moving Budget"},{"key":"new:4344","label":"Buddy"},{"key":"new:4345","label":"Remote"},{"key":"new:4346","label":"Since"}]`)
	r = bring(ada, read, with, wrong)
	equal(t, "BambooHR's id", r.at("people", 0, "source"), "11")
	var changes []string
	for _, c := range again[[]imports.Change](t, r.at("people", 0, "changes")) {
		changes = append(changes, c.Field+":"+*c.To)
	}
	equal(t, "someone new", strings.Join(changes, "; "), "firstName:Noor; lastName:Haddad; employeeNumber:1; workEmail:noor@acme.example; hireDate:2020-01-06; address1:1 Quay St; birthDate:1990-02-03; "+
		"new:4340:Oolong; new:4342:Arabic, Dutch, old; new:4343:1200.50 EUR; new:4345:true; new:4346:2021-02-03")
	noor := s.idOf("1")
	equal(t, "values", spaced(s.value(ada, noor, "address1"), s.value(ada, noor, "hireDate"), s.value(ada, noor, "birthDate")), "1 Quay St 2020-01-06 1990-02-03")
	equal(t, "her own fields", s.text(customOf, "Noor"), "custom_favorite_tea=Oolong (archived); custom_languages=Arabic+Dutch, old; custom_moving_budget=1200.50 EUR; custom_remote=true; custom_since=2021-02-03")
	equal(t, "his own fields", s.text(customOf, "Ivo"), "custom_buddy="+noor+"; custom_desk=42")
	equal(t, "sensitive", s.text("SELECT string_agg(DISTINCT sensitive::text, ' ') FROM custom_fields"), "true")
	list := ada.want(200, "GET", importsPath, "").at("imports", 0).(map[string]any)
	equal(t, "the list", spaced(list["source"], list["added"]), "bamboohr 3")

	// Again: with new suggestions everything is known.
	with = onlyPeople(ada, read)
	equal(t, "known", with.Fields["4340"], "custom_favorite_tea")
	before = s.tables()
	r = foresee(ada, read, with, "0+ 0~ 3= 0-; 1 Noor Haddad same; 2 Ivo Marin same; 3 Pia Holm same")
	equal(t, "nothing new", plainJSON(r.at("made")), "null")
	equal(t, "nothing written", s.tables(), before)
	bring(ada, read, with, "0+ 0~ 3= 0-; 1 Noor Haddad same; 2 Ivo Marin same; 3 Pia Holm same")
	upload(ada, 200, "/columns", "First name\nNoor\n", nil)
}

func TestAccountWho(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Tables, fake.Lists, fake.Fields = nil, nil, fake.Fields[:5]
	s, ada, _ := newAccount(t, fake)
	run := func(want string, people ...object) {
		t.Helper()
		fake.People = people
		read := readAll(ada)
		bring(ada, read, onlyPeople(ada, read), want)
	}
	s.hire(ada, "Mei", "Tanaka", `,"employeeNumber":"7","workEmail":"mei@example.com"`)
	jonas := s.hire(ada, "Jonas", "Weber", `,"workEmail":"jonas@example.com"`)
	number := func(n, email string) object { return object{"employeeNumber": n, "workEmail": email} }

	run("1+ 0~ 0= 0-; 1 Rosa Diaz added", person("1", "Rosa", "Diaz", nil))
	run("0+ 0~ 1= 0-; 1 Rosa Diaz same", person("1", "Rosa", "Diaz", nil))
	run("0+ 1~ 1= 0-; 1 Mei Tanaka same !workEmail:emptyThere:mei@example.com; 2 Jonas Weber changed employeeNumber:<nil>>8", person("2", "Mei", "Tanaka", number("7", "")), person("3", "Jonas", "Weber", number("8", "JONAS@example.com")))
	run("0+ 1~ 0= 0-; 1 Mei Tanaka changed employeeNumber:7>70 workEmail:mei@example.com>m@example.com", person("2", "Mei", "Tanaka", number("70", "m@example.com")))
	run("0+ 0~ 0= 1-; 1 Mei Tanaka leftOut !employeeNumber:twoPeople:8", person("2", "Mei", "Tanaka", number("8", "m@example.com")))
	run("0+ 0~ 0= 2-; 1 Mei Tanaka leftOut !employeeNumber:twice:70; 2 Mei Again leftOut !employeeNumber:twice:70", person("2", "Mei", "Tanaka", number("70", "")), person("4", "Mei", "Again", number("70", "")))
	run("0+ 0~ 0= 1-; 1 Rosa Diaz leftOut !lastName:sameName:Rosa Diaz", person("5", "Rosa", "Diaz", nil))
	run("0+ 1~ 0= 0-; 1 Rosa Marin changed lastName:Diaz>Marin", person("1", "Rosa", "Marin", nil))
	if _, err := s.db.Exec(t.Context(), "DELETE FROM employees WHERE id = $1", jonas); err != nil {
		t.Fatal(err)
	}
	run("1+ 0~ 0= 0-; 1 Jonas Weber added", person("3", "Jonas", "Weber", number("8", "")))
}

func TestAccountRenamed(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Tables = nil
	s, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	add(with, "new:4342", "Arabic", "Dutch, old")
	bring(ada, read, with, "3+ 0~ 0= 0-; 1 Noor Haddad added; 2 Ivo Marin added; 3 Pia Holm added")

	s.exec("INSERT INTO imported_files (site, source, size) VALUES ('acme', '501', 3)")

	fake.Fields[11]["name"] = "Best Drink"
	fake.Lists[0]["options"].([]object)[1]["name"] = "Milk Oolong"
	fake.People[0]["4340"] = "Milk Oolong"
	fake.Site = "acme-two"
	next := *read
	next.Site = "acme-two"
	next.Fields = append([]bamboohr.Field{}, read.Fields...)
	next.Fields[11].Label = "Best Drink"
	next.Fields[11].Options = []bamboohr.Option{{ID: "71", Name: "Green"}, {ID: "72", Name: "Milk Oolong", Archived: true}}
	next.People = again[[]bamboohr.Person](t, read.People)
	next.People[0].Values["4340"] = "Milk Oolong"
	r := account(ada, 200, "/report", &next, nil)
	equal(t, "another account", r.at("otherSite"), "acme")
	with = onlyPeople(ada, &next)
	equal(t, "asked", account(ada, 400, "/preview", &next, with).at("error", "fields", "sameSite") != nil, true)
	with.SameSite = "nobody"
	account(ada, 400, "/preview", &next, with)
	with.SameSite = "acme"
	bring(ada, &next, with, "0+ 0~ 3= 0-; 1 Noor Haddad same; 2 Ivo Marin same; 3 Pia Holm same")
	equal(t, "the ids moved", s.text("SELECT string_agg(DISTINCT site, ' ') FROM imported_ids"), "acme-two")
	equal(t, "files too", s.text("SELECT site FROM imported_files"), "acme-two")
	equal(t, "ours keeps its name", s.text("SELECT label FROM custom_fields WHERE name = 'custom_favorite_tea'"), "Favorite Tea")

	// Another company: its ids mean other people.
	next.Site = "globex"
	r = account(ada, 200, "/report", &next, object{"sameSite": "-", "fields": object{}, "tables": object{}, "values": object{}, "sameName": false, "gaps": false, "seen": ""})
	equal(t, "nothing is known", r.at("suggested", "fields", "4340"), "new")
	with = onlyPeople(ada, &next)
	with.SameSite = "-"
	with.Fields = map[string]string{"1": "firstName", "2": "lastName"}
	foresee(ada, &next, with, "0+ 0~ 0= 3-; 1 Noor Haddad leftOut !lastName:sameName:Noor Haddad; 2 Ivo Marin leftOut !lastName:sameName:Ivo Marin; 3 Pia Holm leftOut !lastName:sameName:Pia Holm")
}

func TestAccountGaps(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Tables, fake.Lists, fake.Fields = nil, nil, fake.Fields[:9]
	fake.People = fake.People[:2]
	s, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	bring(ada, read, with, "2+ 0~ 0= 0-; 1 Noor Haddad added; 2 Ivo Marin added")

	fake.Hide("11", "addressLine1")
	fake.People[0]["birthDate"] = nil
	fake.Hide("12", "lastName")
	fake.People[1]["preferredName"] = "Vo"
	read = readAll(ada)
	with = onlyPeople(ada, read)
	with.Gaps = false
	for _, step := range []string{"/preview", ""} {
		equal(t, "without the tick", account(ada, 400, step, read, with).at("error", "fields", "gaps") != nil, true)
	}
	with.Gaps = true
	bring(ada, read, with, "0+ 0~ 1= 1-; 1 Noor Haddad same !birthDate:emptyThere:1990-02-03; 2 Ivo Marin leftOut !lastName:nameHidden:")
	noor := s.idOf("1")
	equal(t, "kept", spaced(s.value(ada, noor, "address1"), s.value(ada, noor, "birthDate")), "1 Quay St 1990-02-03")
	equal(t, "his name", s.text("SELECT preferred_name FROM employees WHERE first_name = 'Ivo'"), "Ivi")
}

func TestAccountPreview(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Tables = nil
	s, ada, _ := newAccount(t, fake)
	noor := s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1","address1":"Old St"`)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	add(with, "new:4342", "Arabic", "Dutch, old")
	r := account(ada, 200, "/preview", read, with)
	with.Seen = r.at("digest").(string)
	account(ada, 200, "/preview", read, with)
	equal(t, "the same twice", account(ada, 200, "/preview", read, with).at("digest"), with.Seen)
	ada.want(200, "POST", people+"/"+noor, `{"address1":"Middle St"}`)
	before := s.text("SELECT count(*)::text FROM custom_fields")
	r = account(ada, 409, "", read, with)
	equal(t, "the new preview", strings.Contains(told(reply{t, r.at("result")}), "address1:Middle St>1 Quay St"), true)
	equal(t, "nothing written", s.text("SELECT count(*)::text FROM custom_fields"), before)
	with.Seen = r.at("result", "digest").(string)
	account(ada, 200, "", read, with)
	account(ada, 409, "", read, with)
	equal(t, "people", len(ada.want(200, "GET", people, "").at("data").([]any)), 3)
}

func TestAccountAccess(t *testing.T) {
	t.Parallel()
	fake := acme()
	fake.Tables, fake.Lists = nil, nil
	fake.Fields = fake.Fields[:12]
	s, ada, _ := newAccount(t, fake)
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	noor := s.hire(ada, "Noor", "Haddad", `,"employeeNumber":"1","birthDate":"1980-01-01"`)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	mei := s.signIn("mei@example.com")
	for _, step := range []string{"/preview", ""} {
		account(mei, 403, step, read, with)
		account(s.anonymous(), 401, step, read, with)
	}
	if _, err := s.db.Exec(t.Context(), `WITH u AS (SELECT id FROM users WHERE email = 'rosa@example.com')
		INSERT INTO role_members (role_id, user_id) SELECT r.id, u.id FROM roles r, u WHERE r.name = 'HR'`); err != nil {
		t.Fatal(err)
	}
	rosa := s.signIn("rosa@example.com")
	account(rosa, 403, "/preview", read, with)
	hers := onlyPeople(rosa, read)
	equal(t, "nothing new for HR", hers.Fields["4340"], "")
	const want = "2+ 1~ 0= 0-; 1 Noor Haddad changed workEmail:<nil>>noor@acme.example hireDate:2026-06-15>2020-01-06 address1:<nil>>1 Quay St birthDate:1980-01-01>1990-02-03; 2 Ivo Marin added; 3 Pia Holm added"
	r := account(rosa, 200, "/preview", read, hers)
	if told(r) != want && told(r) != strings.Replace(want, "hireDate:2026-06-15", "hireDate:<nil>", 1) {
		t.Errorf("HR sees %s", told(r))
	}
	entry := ada.want(200, "GET", logPath+"?employee="+noor, "").at("results", 0).(map[string]any)
	equal(t, "opened", spaced(entry["by"], entry["action"], strings.Contains(fmt.Sprint(entry["fields"]), "birthDate")), "Rosa Diaz view true")
	if _, err := s.db.Exec(t.Context(), "UPDATE role_access SET level = 'view' WHERE field = 'birthDate'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(t.Context(), `DELETE FROM role_access WHERE field = '*'`); err != nil {
		t.Fatal(err)
	}
	account(rosa, 403, "/preview", read, hers)

	forged := *read
	forged.People = again[[]bamboohr.Person](t, read.People)
	forged.People[0].Values["ssn"] = "000-12-3456"
	account(ada, 400, "/preview", &forged, with)
	for name, change := range map[string]func(*imports.AccountChoices){
		"never":            func(c *imports.AccountChoices) { c.Fields["12"] = "new" },
		"follows":          func(c *imports.AccountChoices) { c.Fields["11"] = "new" },
		"unknown":          func(c *imports.AccountChoices) { c.Fields["999"] = "new" },
		"no target":        func(c *imports.AccountChoices) { c.Fields["8"] = "nothingOfOurs" },
		"twice":            func(c *imports.AccountChoices) { c.Fields["8"] = "firstName" },
		"without names":    func(c *imports.AccountChoices) { c.Fields["1"] = "" },
		"part of a table":  func(c *imports.AccountChoices) { c.Fields["8"] = "department" },
		"an unknown table": func(c *imports.AccountChoices) { c.Tables["jobInfo"] = imports.TableChoice{To: "jobInfo"} },
	} {
		wrong := again[imports.AccountChoices](t, with)
		change(&wrong)
		t.Log(name)
		account(ada, 400, "/preview", read, &wrong)
	}
	account(ada, 400, "/preview", read, nil)
}

func TestAccountLong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("Wide ", 40)
	fake := acme()
	fake.Tables, fake.Lists = nil, nil
	fake.Fields = []object{fake.Fields[0], fake.Fields[1], {"id": 1000, "name": long + "\u0007", "type": "list", "alias": "customWide"}, {"id": 1001, "name": "Hidden", "type": "text", "alias": "customText"}}
	fake.People = []object{person("1", "Noor", "Hidden", object{"customWide": long, "customText": strings.Repeat("x", 600)}), person("2", "Ivo", "Marin", object{"customWide": "Narrow", "customText": "No access"})}
	s, ada, _ := newAccount(t, fake)
	read := readAll(ada)
	with := onlyPeople(ada, read)
	add(with, "new:1000", long, strings.TrimSpace(long), "Narrow")
	r := account(ada, 200, "/preview", read, with)
	equal(t, "who", spaced(r.at("people", 0, "what"), r.at("people", 0, "name"), r.at("people", 1, "what")), "leftOut Noor Hidden added")
	equal(t, "why", spaced(r.at("people", 0, "problems", 0, "code"), r.at("people", 0, "problems", 1, "code")), "tooLong tooLong")
	with.Seen = r.at("digest").(string)
	account(ada, 200, "", read, with)
	equal(t, "the label", s.text("SELECT length(label)::text FROM custom_fields WHERE type = 'list'"), "99")
	equal(t, "our word for hidden is only a word here", s.text("SELECT value FROM custom_field_values v JOIN custom_fields f ON f.id = v.field_id WHERE f.type = 'text'"), "No access")
}
