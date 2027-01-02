package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func copyPath(id string) string { return recordsPath + "/people/" + id + "/copy" }

// unpacks gets somebody's copy, by the names of its files.
func unpacks(t *testing.T, c *client, id, language string) map[string]string {
	t.Helper()
	status, text := c.try("GET", copyPath(id)+"?language="+language, "")
	if status != 200 {
		t.Fatalf("the copy is %d %s", status, text)
	}
	archive, err := zip.NewReader(strings.NewReader(text), int64(len(text)))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, f := range archive.File {
		from, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(from)
		if err != nil {
			t.Fatal(err)
		}
		all[f.Name] = string(data)
	}
	return all
}

// leftOut tells what the page says isn't in the copy.
func leftOut(c *client, id string) string {
	c.site.t.Helper()
	all := []string{}
	for _, one := range c.want(200, "GET", copyPath(id)+"/left-out", "").at("leftOut").([]any) {
		one := one.(map[string]any)
		text := one["reason"].(string)
		if one["count"] != nil {
			text += fmt.Sprint(" ", one["count"])
		}
		all = append(all, text)
	}
	return strings.Join(all, ", ")
}

func TestRecordsCopy(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	ada, me := o.ada, people+"/"+o.mei
	a := &archive{site: o.site, adaC: ada}
	ada.want(200, "POST", me, `{"mobilePhone":"555-0100","city":"Porto","gender":"Female","workEmail":"mei.work@example.com"}`)
	ada.want(200, "POST", me+"/tables/compensation", `{"date":"2024-01-01","rate":"52000 EUR","type":"Salary","paidPer":"Year","comment":"Starts here"}`)
	ada.want(201, "POST", me+"/photo", inJSON(picture(t, 300, 300)))
	a.exec("INSERT INTO custom_fields (id, name, label, type, section_group) OVERRIDING SYSTEM VALUE VALUES (10901, 'custom_shoe', 'Shoe size', 'text', 'custom')")
	a.exec("INSERT INTO custom_field_values (employee_id, field_id, value) VALUES ($1::text::bigint, 10901, 'Size 38')", o.mei)
	a.exec("INSERT INTO custom_tables (id, name, label, kind) OVERRIDING SYSTEM VALUE VALUES (10902, 'custom_table_courses', 'Courses', 'grid')")
	a.exec("INSERT INTO custom_table_fields (id, table_id, name, alias, label, type) OVERRIDING SYSTEM VALUE VALUES (10903, 10902, 'custom_course', 'custom_course', 'Course', 'text')")
	a.exec(`INSERT INTO custom_table_rows (table_id, employee_id, "values") VALUES (10902, $1::text::bigint, '{"custom_course":"Welding"}')`, o.mei)
	a.exec("INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, note) SELECT $1::text::bigint, min(id), '2026-01-01', 'adjustment', 2, 'Two more days' FROM time_off_types", o.mei)
	a.exec("INSERT INTO goals (employee_id, title, due) VALUES ($1::text::bigint, 'Somebody else''s goal', '2026-12-31')", o.ben)
	a.exec("INSERT INTO goals (employee_id, title, due, aligns_with) SELECT $1::text::bigint, 'Learn to weld', '2026-12-31', id FROM goals", o.mei)
	a.exec("INSERT INTO goal_shares (goal_id, employee_id, shared_with) SELECT id, employee_id, $1::text::bigint FROM goals WHERE title = 'Learn to weld'", o.ben)
	a.exec("INSERT INTO goal_comments (goal_id, employee_id, author_id, text) SELECT g.id, g.employee_id, u.id, 'Going well' FROM goals g, users u WHERE g.title = 'Learn to weld' AND u.email = 'rosa@example.com'")

	// An open round with a note, and one that isn't open.
	round := o.reading()
	fills(o.meiC, paperPath(round, o.mei, "self"))
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	fills(o.rosa, paperPath(round, o.mei, "note"))
	finishes(o.rosa, paperPath(round, o.mei, "note"))
	fills(o.lena, paperPath(round, o.mei, "manager"))
	closed := unpacks(t, ada, o.mei, "en")
	equal(t, "not open yet", readings(closed["records.json"]), "mei")
	equal(t, "nor in the page", readings(closed["records.html"]), "mei")
	equal(t, "what isn't open", leftOut(ada, o.mei), "managerNotes 1, closedReviews 2, goalShares 1, enteredBy, log, signIn")
	finishes(o.lena, paperPath(round, o.mei, "manager"))

	files := "/api/serenehr/1/employees/" + o.mei + "/files"
	tax := categoryIDBySlug(t, ada, "tax")
	big := bytes.Repeat([]byte("0123456789abcde\n"), 25<<20/16)
	uploadMultipart(t, ada, files, tax, "big.bin", "yes", big, 201)
	uploadMultipart(t, ada, files, tax, "חוזה.pdf", "yes", []byte("one"), 201)
	uploadMultipart(t, ada, files, tax, "חוזה.pdf", "yes", []byte("two"), 201)
	uploadMultipart(t, ada, files, tax, "climbs.txt", "yes", []byte("climbs"), 201)
	uploadMultipart(t, ada, files, tax, "private.pdf", "no", []byte("not for Mei"), 201)
	a.exec("UPDATE employee_files SET name = '../../x' WHERE name = 'climbs.txt'")
	holds(ada, o.mei)
	a.exec("UPDATE goals SET title = 'Learn to weld well' WHERE title = 'Learn to weld'")

	got := unpacks(t, ada, o.mei, "en")
	names := []string{}
	for name := range got {
		names = append(names, name)
	}
	slices.Sort(names)
	category := a.text("SELECT name FROM employee_file_categories WHERE slug = 'tax'")
	equal(t, "files", strings.Join(names, "\n"), strings.ReplaceAll("files/TAX/big.bin\nfiles/TAX/x\nfiles/TAX/חוזה (2).pdf\nfiles/TAX/חוזה.pdf\nphoto.jpg\nrecords.html\nrecords.json", "TAX", category))
	equal(t, "a big file", got["files/"+category+"/big.bin"] == string(big), true)
	equal(t, "the photo", strings.HasPrefix(got["photo.jpg"], "\xff\xd8"), true)

	var read struct {
		Person  string                                 `json:"person"`
		Records map[string]map[string][]map[string]any `json:"records"`
	}
	if err := json.Unmarshal([]byte(got["records.json"]), &read); err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for kind := range read.Records {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	equal(t, "kinds", strings.Join(kinds, " "), "account custom file job pay profile reviews timeOff voluntary")
	equal(t, "whose", read.Person, "Mei Tanaka")
	equal(t, "pay", plainJSON(read.Records["pay"]["compensation"][0]["rate"]), `"52000.00 EUR"`)
	for _, in := range []string{"records.json", "records.html"} {
		text := got[in]
		for _, want := range []string{"555-0100", "Porto", "mei.work@example.com", "52000.00", "Starts here", "Shoe size", "Size 38", "Courses", "Welding", "Two more days", "Learn to weld well", "Going well", "Rosa Diaz", "big.bin", "mei@example.com", "Written by lena@example.com", "Written by mei@example.com"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s doesn't have %s", in, want)
			}
		}
		for _, no := range []string{"A note by", "Ben", "Somebody else", "private.pdf", "A claim", "A secret reason", "argon2", "$2a$"} {
			if strings.Contains(text, no) {
				t.Errorf("%s has %s", in, no)
			}
		}
	}
	equal(t, "left out", leftOut(ada, o.mei), "managerNotes 1, closedReviews 1, privateFiles 1, goalShares 1, holds 2, enteredBy, log, signIn")
	equal(t, "the log", a.text("SELECT string_agg(action || ' ' || subject || ' ' || label || ' ' || array_to_string(employees, ','), '; ') FROM log WHERE subject = 'records' AND action = 'export'"), "export records  "+o.mei+"; export records  "+o.mei)

	he := unpacks(t, ada, o.mei, "he")["records.html"]
	equal(t, "in Hebrew", strings.Contains(he, `<html lang="he" dir="rtl">`), true)
	ada.want(400, "GET", copyPath(o.mei)+"?language=xx", "")
	ada.want(400, "GET", copyPath(o.mei), "")
	ada.want(404, "GET", copyPath("999999")+"?language=en", "")
	ada.want(404, "GET", copyPath("999999")+"/left-out", "")
	for who, c := range map[string]*client{"the person": o.meiC, "the manager": o.rosa, "HR": o.lena} {
		equal(t, who, c.status("GET", copyPath(o.mei)+"?language=en", ""), 403)
		equal(t, who+", left out", c.status("GET", copyPath(o.mei)+"/left-out", ""), 403)
	}
}

func TestRecordsCopyOfLittle(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	id := a.hire(a.adaC, "<b>Dana</b>", "Example", "")
	for _, language := range []string{"en", "de", "fr", "pt-BR", "he"} {
		got := unpacks(t, a.adaC, id, language)
		equal(t, "files", len(got), 2)
		equal(t, "the name is text", strings.Contains(got["records.html"], "&lt;b&gt;Dana&lt;/b&gt;") && !strings.Contains(got["records.html"], "<b>Dana"), true)
	}
	equal(t, "left out", leftOut(a.adaC, id), "enteredBy, log, signIn")
}

// A file can be deleted while the copy is on its way. Then the download fails, and nobody gets a
// file that looks whole.
func TestRecordsCopyEndsEarly(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	id := a.hire(a.adaC, "Dana", "Example", "")
	uploadMultipart(t, a.adaC, "/api/serenehr/1/employees/"+id+"/files", categoryIDBySlug(t, a.adaC, "tax"), "x.pdf", "yes", []byte("made up"), 201)
	a.exec("DELETE FROM employee_file_blobs")
	req, err := http.NewRequestWithContext(t.Context(), "GET", a.url+copyPath(id)+"?language=en", nil)
	if err != nil {
		t.Fatal(err)
	}
	// An error can come before the headers too, if nothing was sent yet.
	if res, err := a.adaC.http.Do(req); err == nil {
		text, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err == nil {
			t.Errorf("the download ended as if it was whole, with %d %d bytes", res.StatusCode, len(text))
		}
	}
	// The place for files is free again.
	a.exec("DELETE FROM employee_files")
	for range 5 {
		equal(t, "the next ones", len(unpacks(t, a.adaC, id, "en")), 2)
	}
}
