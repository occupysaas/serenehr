package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/retention"
)

// blocks says whether a request waits for what another transaction does, and lets both end.
func (a *archive) blocks(sql, id string, request func()) bool {
	a.t.Helper()
	tx, err := a.db.Begin(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := tx.Exec(a.t.Context(), sql, id); err != nil {
		a.t.Fatal(err)
	}
	done := make(chan bool)
	go func() { defer close(done); request() }()
	waits := false
	for end := time.Now().Add(20 * time.Second); !waits && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		select {
		case <-done:
			end = time.Now()
		default:
			waits = a.text("SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')::text") == "true"
		}
	}
	if err := tx.Commit(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	<-done
	return waits
}

func TestEraseMeanwhile(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	tax, general := categoryIDBySlug(t, ada, "tax"), categoryIDBySlug(t, ada, "general")

	// A file that comes into a category while it is deleted.
	dana := a.former("Dana")
	file := a.text("SELECT max(id)::text FROM employee_files")
	move := func(to string) {
		ada.want(204, "PATCH", "/api/serenehr/1/employees/"+dana+"/files/"+file, `{"categoryId":"`+to+`"}`)
	}
	equal(t, "moving waits for a deletion", a.blocks("SELECT FROM employees WHERE id = $1::text::bigint FOR UPDATE", dana, func() { move(general) }), true)

	// Only what the page showed is confirmed.
	confirm := recordsPath + "/files/" + file + "/category"
	seen := fmt.Sprintf(`{"category":%q,"earlier":[%q]}`, general, tax)
	medical := categoryIDBySlug(t, ada, "medical")
	move(medical)
	move(general)
	equal(t, "moved since", conflict(ada, "POST", confirm, seen), "changed")
	equal(t, "it still counts", a.text("SELECT cardinality(earlier)::text FROM employee_files WHERE id = $1::text::bigint", file), "2")
	ada.want(204, "POST", confirm, fmt.Sprintf(`{"category":%q,"earlier":[%q,%q]}`, general, medical, tax))
	equal(t, "confirmed", a.text("SELECT cardinality(earlier)::text FROM employee_files WHERE id = $1::text::bigint", file), "0")

	// A new request.
	body := a.removal(dana, a.all(dana), "")
	a.asks(dana, "2026-06-15", false)
	equal(t, "asked meanwhile", conflict(ada, "POST", recordsPath+"/delete", body), "changed")

	// A category becomes medical.
	rules := a.rulesOf("other", map[string][2]any{"log": {0, 99}})
	a.exec("UPDATE employee_file_categories SET is_medical = true WHERE id = $1::text::bigint", general)
	equal(t, "medical meanwhile", conflict(ada, "PUT", recordsPath+"/rules", rules), "changed")
}

func TestHoldEndsMeanwhile(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	dana := a.former("Dana")
	hold := holds(a.adaC, dana)
	a.blocks("UPDATE employees SET city = 'Porto' WHERE id = $1::text::bigint", dana, func() { a.adaC.want(204, "POST", hold+"/end", "") })
	equal(t, "nothing is kept without a hold", a.kept(dana), "")
}

func TestRecordsMade(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.us()
	// Somebody notes today that a person left long ago.
	dana := a.former("Dana")
	equal(t, "long ago", strings.Contains(a.dueOf(dana), "profile"), true)
	a.exec("UPDATE status_rows SET made_at = '2026-06-01' WHERE employee_id = $1::text::bigint", dana)
	equal(t, "written down this month", a.standing(dana, "profile"), "1 2029-06-01 2029-06-01")
	equal(t, "the rest", a.standing(dana, "job"), "2 2018-01-01 2018-01-01")

	// An adjustment of time off, whose writer is deleted.
	ivo := a.former("Ivo")
	kind := ada.want(201, "POST", "/api/serenehr/1/time-off/types", `{"name":"Vacation","units":"days"}`).at("id").(string)
	a.exec("INSERT INTO time_off_entries (employee_id, type_id, day, kind, amount, created_by, created_at) SELECT $1::text::bigint, $2::text::bigint, '2014-01-01', 'adjustment', 1, id, '2026-06-01' FROM users WHERE email = 'ada@example.com'", ivo, kind)
	before := a.standing(ivo, "timeOff")
	a.exec("UPDATE time_off_entries SET created_by = NULL")
	equal(t, "without its writer", a.standing(ivo, "timeOff"), before)
	equal(t, "three years", before, "1 2029-06-01 2029-06-01")

	// Somebody who is going to start again isn't due.
	kai := a.former("Kai")
	equal(t, "before", a.dueOf(kai) != "", true)
	ada.want(200, "POST", people+"/"+kai+"/tables/employmentStatus", `{"date":"2026-07-01","employmentStatus":"Full-Time"}`)
	equal(t, "starts next month", a.dueOf(kai), "")
	equal(t, "and can't go", a.refuses(kai, "pay", ""), "here")
}

func TestHoldIsNotTold(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	mei := a.hire(ada, "Mei", "Example", "")
	_, body := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+mei+"/files", categoryIDBySlug(t, ada, "general"), "x.pdf", "", []byte("made up"), 201)
	_ = body
	file := a.text("SELECT max(id)::text FROM employee_files")
	holds(ada, mei)
	for _, path := range []string{"/api/serenehr/1/employees/" + mei + "/files/" + file, people + "/" + mei + "/files/" + file} {
		status, text := ada.try("DELETE", path, "")
		if status != 409 || strings.Contains(strings.ToLower(text), "held") || strings.Contains(strings.ToLower(text), "hold") || !strings.Contains(text, `"reason":"stays"`) {
			t.Errorf("DELETE %s = %d %s", path, status, text)
		}
	}
}

func TestLogDeleteMeanwhile(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada, path := a.adaC, recordsPath+"/log/delete"
	a.day(a.text("SELECT (now() AT TIME ZONE 'UTC')::date::text"))
	dana, ivo := a.hire(ada, "Dana", "Example", ""), a.hire(ada, "Ivo", "Example", "")
	a.link(ada, dana, "mei@example.com")
	a.us()

	// What somebody on hold deleted keeps its reason.
	holds(ada, dana)
	a.exec("INSERT INTO erased (employee_id, kinds, whole, action, at, reason, by) SELECT 999, '{pay}', false, 'delete', now() - interval '85 months', 'Old', id FROM users WHERE email = 'mei@example.com'")
	a.logged(85, 1, ivo)
	equal(t, "deleted", ada.want(200, "POST", path, a.oldLog()).at("deleted"), 1.0)
	equal(t, "the reason", a.text("SELECT reason FROM erased"), "Old")

	// A hold that ends between two batches.
	a.logged(85, 10_001, ivo)
	a.logged(85, 7, dana)
	a.exec(`CREATE FUNCTION meanwhile() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN UPDATE holds SET ended_at = now(); RETURN NULL; END $$`)
	a.exec("CREATE TRIGGER meanwhile AFTER DELETE ON log FOR EACH STATEMENT EXECUTE FUNCTION meanwhile()")
	ada.want(200, "POST", path, a.oldLog())
	equal(t, "nobody confirmed these", a.text("SELECT count(*)::text FROM log WHERE employees = ARRAY[$1::text::bigint] AND at < now() - interval '84 months'", dana), "7")
}

// What somebody asked to change is voluntary too, also if nothing of it was ever there.
func TestEraseAskedOnly(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	a := &archive{site: o.site, adaC: o.ada}
	a.exec("UPDATE role_access SET level = 'ask' WHERE scope = 'self' AND field = 'homePhone'")
	a.exec("UPDATE employees SET (pronouns, marital_status, mobile_phone, home_phone, home_email, linkedin_url) = (NULL, NULL, NULL, NULL, NULL, NULL)")
	o.asksFor(`"homePhone":"555-0300"`, "")
	waits := o.detailsID()
	a.us()
	id := a.asks(o.mei, "2026-06-15", true)
	a.erases(o.mei, "voluntary", `,"request":"`+id+`"`)
	equal(t, "what waited", a.text("SELECT count(*)::text FROM approvals WHERE id = $1::text::bigint AND state = 'pending'", waits), "0")
	equal(t, "what it said", a.text("SELECT count(*)::text FROM change_requests WHERE fields::text LIKE '%555%'"), "0")
}

func TestTracesOfOthers(t *testing.T) {
	t.Parallel()
	a := newArchiveWith(t, retention.Settings{})
	ada := a.adaC
	a.us()
	dana, mei := a.former("Dana"), a.hire(ada, "Mei", "Tanaka", "")

	// Two tables have a column of the same name, and only one of them has employees in it.
	for name, kind := range map[string]string{"Mentors": "employee", "Sizes": "text"} {
		ada.want(201, "POST", "/api/v1/hris/custom-tables", fmt.Sprintf(`{"name":%q,"type":"grid","tab":1,"columns":[{"name":"Value","type":%q}]}`, name, kind))
	}
	a.exec("INSERT INTO kept_versions (employee_id, source, was, removed) SELECT $1::text::bigint, 'custom_table_rows', jsonb_build_object('table_id', id, 'values', jsonb_build_object('value', $2::text)), false FROM custom_tables", mei, dana)

	// A list that Dana shared looks for their address and for everybody's.
	a.link(ada, dana, "mei@example.com")
	a.exec("UPDATE employees SET work_email = 'dana@example.com' WHERE id = $1::text::bigint", dana)
	a.exec(`INSERT INTO saved_lists (owner_id, name, shared, choices) SELECT user_id, 'Mine', true, '{"who":"all","fields":["displayName"],"filters":[{"field":"workEmail","contains":" Dana@Example.com"},{"field":"workEmail","contains":"example.com"},{"field":"lastName","contains":"dana"}]}' FROM employees WHERE id = $1::text::bigint`, dana)
	a.erases(dana, a.all(dana), "")
	equal(t, "versions", a.text("SELECT string_agg(t.name || ' ' || (k.was -> 'values' ->> 'value'), ', ' ORDER BY t.name) FROM kept_versions k JOIN custom_tables t ON t.id = (k.was ->> 'table_id')::bigint"),
		strings.Join([]string{a.text("SELECT name FROM custom_tables WHERE label = 'Mentors'") + " [Redacted]", a.text("SELECT name FROM custom_tables WHERE label = 'Sizes'") + " " + dana}, ", "))
	equal(t, "the shared list", a.text("SELECT string_agg(f ->> 'contains', ', ') FROM saved_lists, jsonb_array_elements(choices -> 'filters') f"), "[Redacted], example.com, [Redacted]")
}
