package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Two people answer about the same category, and not the same.
func TestFilesAnsweredTwice(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	general := categoryIDBySlug(t, f.ada, "general")
	answer := func(status int, to string) reply {
		t.Helper()
		return f.ada.want(status, "POST", filesPath+"/categories", `{"site":"acme","categories":{"32":`+to+`}}`)
	}
	ordinary := `{"to":"` + general + `","name":"Health","medical":false}`
	answer(200, ordinary)
	equal(t, "medical after that", answer(409, `{"to":"new","name":"Health","medical":true}`).at("error", "fields", "reason"), "answered")
	equal(t, "somewhere else", answer(409, `{"to":"`+categoryIDBySlug(t, f.ada, "medical")+`","name":"Health","medical":false}`).at("error", "fields", "reason"), "answered")
	equal(t, "the same again", answer(200, ordinary).at("categories", "32"), general)
}

// Protection ends after a copy has looked, and before it stores.
func TestFilesProtectionEnds(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	f.match()
	surgery := f.listed("11")[2]
	tx, err := f.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "UPDATE employee_file_categories SET is_medical = false WHERE id = $1::text::bigint", f.health); err != nil {
		t.Fatal(err)
	}
	got := make(chan reply, 1)
	go func() {
		defer close(got)
		req, _ := http.NewRequestWithContext(t.Context(), "POST", f.url+filesPath+"/copy", strings.NewReader(plainJSON(object{"site": "acme", "key": theKey, "person": "11", "file": surgery})))
		req.Header = f.ada.header.Clone()
		res, err := f.ada.http.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = res.Body.Close() }()
		var body any
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != 422 {
			t.Errorf("the copy answers %d %v: %v", res.StatusCode, body, err)
			return
		}
		got <- reply{t, body}
	}()
	for range 200 {
		if f.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if told, ok := <-got; ok {
		equal(t, "it is refused", told.at("error", "fields", "reason"), "category")
	}
	equal(t, "nothing is stored", f.stored(), "")
}

// What came as a record for somebody without a policy comes back once a balance has it.
func TestAwayRecordThenBalance(t *testing.T) {
	t.Parallel()
	fake := resting()
	m := newMoving(t, fake)
	m.bring(nil)
	fake.Assigned["13"] = []object{{"timeOffPolicyId": 8, "timeOffTypeId": 78}}
	fake.Balances["13"] = []object{balance(78, "days", "10", "0", "manual")}
	m.bring(nil)
	equal(t, "Pia", m.has(m.pia, m.day), "Vacation 10.0000 0.0000")
	m.ada.want(200, "PUT", statusPath(m.text("SELECT id::text FROM time_off_requests WHERE starts = '2022-03-01'")), `{"status":"canceled"}`)
	equal(t, "after canceling", m.has(m.pia, m.day), "Vacation 11.0000 0.0000")
}

// Whoever may only import holidays needs a key that sees only those.
func TestAwayOnlyHolidayKey(t *testing.T) {
	t.Parallel()
	fake := resting()
	s, ada, _ := movedIn(t, fake)
	s.addUser("rosa@example.com", "Rosa Diaz", false)
	s.role(ada, "Holidays", s.number(ada, "rosa@example.com"), `"employees.add","holidays.manage"`, "")
	before, _ := fake.Asked()
	r := ask(s.signIn("rosa@example.com"), 200, "time-off/layout", nil)
	equal(t, "no categories", plainJSON([]any{r.at("types"), r.at("policies")}), "[[],[]]")
	now, _ := fake.Asked()
	if len(now) == len(before) || slices.ContainsFunc(now[len(before):], func(path string) bool { return strings.Contains(path, "time_off") }) {
		t.Errorf("asked for %v", now[len(before):])
	}
}

func TestFilesNameOnce(t *testing.T) {
	t.Parallel()
	f := newFiling(t)
	uploadMultipart(t, f.ada, "/api/v1/employees/"+f.noor+"/files", categoryIDBySlug(t, f.ada, "general"), ". .report.pdf", "no", []byte("x"), 201)
	equal(t, "cleaned once", f.text("SELECT name FROM employee_files"), ".report.pdf")
}
