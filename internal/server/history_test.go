package server

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

// clock is a time that a test can move.
type clock struct{ at atomic.Pointer[time.Time] }

func (c *clock) set(t *testing.T, text string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	c.at.Store(&at)
}

func (s *site) options(ada *client, field string, names ...string) {
	s.t.Helper()
	for _, name := range names {
		ada.want(200, "PUT", "/api/v1/meta/lists/"+field, `{"options":[{"value":"`+name+`"}]}`)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	s := newSiteOf(t, &company.Company{Zone: denver, Currency: "EUR", Now: func() time.Time { return *now.at.Load() }})
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	s.options(ada, "jobTitle", "Mechanic", "Workshop lead")
	s.options(ada, "department", "Workshop", "Shop")
	boss := s.hire(ada, "Ada", "Bello", "")
	id := s.hire(ada, "Mei", "Tanaka", `,"hireDate":"2024-05-01","jobTitle":"mechanic","department":"Workshop","reportsTo":"Ada Bello","payRate":"41000","payType":"Salary","paidPer":"Year","employmentHistoryStatus":"Full-Time"`)
	s.link(ada, id, "mei@example.com")
	const now6 = "?fields=jobTitle,department,supervisor,supervisorEid,payRate,employmentHistoryStatus,status,terminationDate,jobInformationEffectiveDate"
	read := func(c *client) reply { t.Helper(); return c.want(200, "GET", people+"/"+id+now6, "") }
	got := read(ada)
	for name, want := range map[string]any{"jobTitle": "Mechanic", "supervisor": "Ada Bello", "supervisorEid": boss, "payRate": "41000.00 EUR", "status": "Active", "terminationDate": nil, "jobInformationEffectiveDate": "2024-05-01"} {
		equal(t, name, got.at(name), want)
	}
	equal(t, "pay in the list", ada.want(200, "GET", people+"?fields=payRate&filter[jobTitle]=mech", "").at("data", 0, "payRate", "amount"), "41000.00")

	// A change in the future counts from midnight in the company's time zone.
	job, status := people+"/"+id+"/tables/jobInfo", people+"/"+id+"/tables/employmentStatus"
	ada.want(200, "POST", "/api/v1_1/employees/"+id+"/tables/jobInfo", `{"date":"2026-07-01","jobTitle":"Workshop lead","department":"Workshop","reportsTo":"`+boss+`"}`)
	ada.want(200, "POST", status, `{"date":"2026-08-01","employmentStatus":"Terminated","terminationType":"voluntary","comment":"Moves away"}`)
	equal(t, "rows", len(ada.want(200, "GET", job, "").body.([]any)), 2)
	// Mei doesn't learn from her own record what is planned.
	equal(t, "own rows", len(mei.want(200, "GET", job, "").body.([]any)), 1)
	equal(t, "own status", len(mei.want(200, "GET", status, "").body.([]any)), 1)
	own := mei.want(200, "GET", "/api/serenehr/1/employees/"+id+"/history", "")
	equal(t, "own history", len(own.at("tables", 0, "rows").([]any)), 1)
	equal(t, "own editing", own.at("tables", 0, "canAdd"), false)
	now.set(t, "2026-07-01T05:59:59Z")
	equal(t, "just before", read(ada).at("jobTitle"), "Mechanic")
	now.set(t, "2026-07-01T06:00:00Z")
	equal(t, "midnight", read(ada).at("jobTitle"), "Workshop lead")
	equal(t, "own rows now", len(mei.want(200, "GET", job, "").body.([]any)), 2)
	now.set(t, "2026-08-01T12:00:00Z")
	equal(t, "status", read(ada).at("status"), "Inactive")
	equal(t, "termination", read(ada).at("terminationDate"), "2026-08-01")

	// Correcting a row keeps what it said.
	row := ada.want(200, "GET", job, "").at(1, "id").(string)
	ada.want(200, "POST", job+"/"+row, `{"department":"Shop"}`)
	ada.want(200, "POST", job+"/"+row, `{"department":"Shop"}`) // no difference
	equal(t, "corrected", read(ada).at("department"), "Shop")
	// Mei left, so the company's rules decide.
	equal(t, "without rules", conflict(ada, "DELETE", job+"/"+row, ""), "rules")
	s.exec("INSERT INTO retention_periods (kind, required, kept) VALUES ('job', 0, 0)")
	s.exec("UPDATE retention_settings SET confirmed_at = now(), preset = 'other'")
	s.exec("UPDATE job_rows SET made_at = NULL") // the database has its own clock
	equal(t, "removed", ada.want(200, "DELETE", job+"/"+row, "").at("success"), true)
	equal(t, "after removing", read(ada).at("jobTitle"), "Mechanic")
	h := ada.want(200, "GET", "/api/serenehr/1/employees/"+id+"/history", "")
	equal(t, "changes", len(h.at("tables", 0, "changes").([]any)), 2)
	equal(t, "removed", h.at("tables", 0, "changes", 0, "before", "department"), "Shop")
	equal(t, "before", h.at("tables", 0, "changes", 1, "before", "department"), "Workshop")
	equal(t, "by", h.at("tables", 0, "changes", 1, "by"), "Ada Bello")
	equal(t, "current", h.at("tables", 2, "rows", 0, "state"), "current")
	equal(t, "own changes", len(mei.want(200, "GET", "/api/serenehr/1/employees/"+id+"/history", "").at("tables", 0, "changes").([]any)), 0)

	// Setting a status on the employee adds a row, and the same one again doesn't.
	for range 2 {
		ada.want(200, "POST", people+"/"+id, `{"employmentHistoryStatus":"Part-Time","hireDate":"2024-05-01"}`)
	}
	rows := ada.want(200, "GET", status, "").body.([]any)
	equal(t, "status rows", len(rows), 3)
	equal(t, "date", rows[2].(map[string]any)["date"], "2026-08-01")
	equal(t, "status", read(ada).at("status"), "Active")
	ada.want(200, "POST", people+"/"+id, `{"employmentHistoryStatus":"Contractor","employeeStatusDate":"2025-01-01"}`)
	equal(t, "in the past", read(ada).at("employmentHistoryStatus"), "Part-Time")

	pay := people + "/" + id + "/tables/compensation"
	ada.want(200, "POST", pay, `{"date":"2026-08-01","rate":{"value":"15.625","currency":"usd"},"type":"Hourly","paidPer":"Hour"}`)
	equal(t, "pay", read(ada).at("payRate"), "15.625 USD")
	for body, code := range map[string]int{
		`{"date":"2026-08-01"}`: 406,
		`{"date":"2026-02-30","rate":1,"type":"Hourly","paidPer":"Hour"}`:                       406,
		`{"date":"2026-08-01","rate":-1,"type":"Hourly","paidPer":"Hour"}`:                      406,
		`{"date":"2026-08-01","rate":"1","payRate":"2","type":"Hourly","paidPer":"Hour"}`:       406,
		`{"date":"2026-08-01","rate":1,"type":"Weekly","paidPer":"Hour"}`:                       406,
		`{"date":"2026-08-01","rate":1,"type":"Hourly","paidPer":"Hour","jobTitle":"Mechanic"}`: 406,
		`{}`: 400,
	} {
		ada.want(code, "POST", pay, body)
	}
	for _, body := range []string{`{"date":"2026-08-01","reportsTo":"` + id + `"}`, `{"date":"2026-08-01","reportsTo":"Nobody Here"}`, `{"date":"2026-08-01","jobTitle":"Juggler"}`} {
		ada.want(406, "POST", job, body)
	}
	ada.want(406, "POST", people+"/"+boss+"/tables/jobInfo", `{"date":"2026-08-01","reportsTo":"`+id+`"}`) // a circle
	ada.want(404, "GET", people+"/"+id+"/tables/shoes", "")
	ada.want(404, "POST", people+"/"+boss+"/tables/jobInfo/"+rows[0].(map[string]any)["id"].(string), `{"department":"Shop"}`)
	ada.want(409, "POST", people, `{"firstName":"A","lastName":"B","payRate":"5"}`)
	equal(t, "nobody was added", ada.want(200, "GET", people, "").at("meta", "total"), float64(2))

	// Someone else sees and changes nothing.
	jonas := s.hire(ada, "Jonas", "Weber", `,"payRate":"1","payType":"Hourly","paidPer":"Hour"`)
	for _, table := range []string{"jobInfo", "compensation", "employmentStatus"} {
		mei.want(403, "GET", people+"/"+jonas+"/tables/"+table, "")
		mei.want(403, "POST", people+"/"+jonas+"/tables/"+table, `{"date":"2026-08-01"}`)
		mei.want(403, "POST", people+"/"+id+"/tables/"+table, `{"date":"2026-08-01"}`)
		mei.want(403, "DELETE", people+"/"+id+"/tables/"+table+"/1", "")
		for _, row := range mei.want(200, "GET", people+"/all/tables/"+table, "").body.([]any) {
			equal(t, table, row.(map[string]any)["employeeId"], id)
		}
		s.anonymous().want(401, "GET", people+"/all/tables/"+table, "")
	}
	mei.want(403, "GET", "/api/serenehr/1/employees/"+jonas+"/history", "")
	mei.want(403, "POST", people+"/"+id, `{"payRate":"99999"}`)
	mei.want(403, "GET", "/api/v1/meta/lists", "")
	mei.want(403, "PUT", "/api/v1/meta/lists/jobTitle", `{"options":[{"value":"Queen"}]}`)
}

func TestChangedEmployees(t *testing.T) {
	t.Parallel()
	now := &clock{}
	now.set(t, "2026-06-15T12:00:00Z")
	s := newSiteOf(t, &company.Company{Now: func() time.Time { return *now.at.Load() }})
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	id, other := s.hire(ada, "Mei", "Tanaka", ""), s.hire(ada, "Jonas", "Weber", "")
	s.link(ada, id, "mei@example.com")
	ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"2026-07-01","employmentStatus":"Part-Time"}`)
	s.exec("UPDATE employees SET created_at = '2026-01-01', changed_at = '2026-06-10'")
	s.exec("UPDATE employees SET changed_at = '2026-06-12' WHERE id = " + other)
	changed := func(c *client, query string) map[string]any {
		t.Helper()
		return c.want(200, "GET", people+"/changed?since="+query, "").at("employees").(map[string]any)
	}
	equal(t, "since the change", len(changed(ada, "2026-06-11T00:00:00%2B00:00")), 1)
	equal(t, "a plus that isn't encoded", len(changed(ada, "2026-06-11T00:00:00+00:00")), 1)
	equal(t, "everyone", len(changed(ada, "2026-06-01")), 2)
	equal(t, "added", len(changed(ada, "2025-01-01&type=inserted")), 2)
	equal(t, "deleted", len(changed(ada, "2025-01-01&type=deleted")), 0)
	equal(t, "only the own", len(changed(mei, "2025-01-01")), 1)
	// The row takes effect without anybody doing something.
	now.set(t, "2026-07-01T00:00:01Z")
	got := ada.want(200, "GET", people+"/changed?since=2026-06-20T00:00:00Z", "")
	equal(t, "took effect", got.at("latest"), "2026-07-01T00:00:00Z")
	equal(t, "action", got.at("employees", id, "action"), "Updated")
	table := ada.want(200, "GET", people+"/changed/tables/employmentStatus?since=2026-06-01", "")
	equal(t, "rows", table.at("employees", id, "rows", 0, "employmentStatus"), "Part-Time")
	equal(t, "without rows", len(table.at("employees").(map[string]any)), 1)
	ada.want(400, "GET", people+"/changed", "")
	ada.want(400, "GET", people+"/changed?since=yesterday", "")
	ada.want(404, "GET", people+"/changed/tables/shoes?since=2026-06-01", "")
}

func TestLists(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	const list = "/api/v1/meta/lists/50"
	option := ada.want(200, "PUT", list, `{"options":[{"value":"Mechanic"},{"value":"Seller"}]}`).at("options", 0)
	id := option.(map[string]any)["id"]
	number := fmt.Sprintf("%.0f", id)
	mei := s.hire(ada, "Mei", "Tanaka", `,"jobTitle":"Mechanic"`)
	ada.want(409, "PUT", list, `{"options":[{"value":"mechanic"}]}`)
	got := ada.want(200, "PUT", list, `{"options":[{"id":`+number+`,"value":"Bike mechanic","archived":"yes"}]}`)
	equal(t, "archived", got.at("options", 0, "archived"), "yes")
	equal(t, "renamed everywhere", ada.want(200, "GET", people+"/"+mei+"?fields=jobTitle", "").at("jobTitle"), "Bike mechanic")
	ada.want(409, "POST", people, `{"firstName":"A","lastName":"B","jobTitle":"Bike mechanic"}`)
	// Whoever has it keeps it when something else is corrected.
	row := ada.want(200, "GET", people+"/"+mei+"/tables/jobInfo", "").at(0, "id").(string)
	ada.want(200, "POST", people+"/"+mei+"/tables/jobInfo/"+row, `{"date":"2020-01-01","jobTitle":"Bike mechanic"}`)
	ada.want(404, "PUT", list, `{"options":[{"id":999999,"value":"x"}]}`)
	ada.want(404, "PUT", "/api/v1/meta/lists/firstName", `{"options":[{"value":"x"}]}`)
	ada.want(405, "PUT", "/api/v1/meta/lists/gender", `{"options":[{"value":"x"}]}`)
	ada.want(400, "PUT", list, `{"options":[{"value":""}]}`)
	equal(t, "tables", ada.want(200, "GET", "/api/v1/meta/tables", "").at(0, "alias"), "jobInfo")
	if len(ada.want(200, "GET", "/api/v1/meta/lists?format=json", "").body.([]any)) < 8 {
		t.Error("lists are missing")
	}
}
