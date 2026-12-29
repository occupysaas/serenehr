package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/approvals"
)

const (
	rulesPath    = "/api/serenehr/1/approval-rules"
	standInsPath = "/api/serenehr/1/stand-ins"
)

func TestApprovalRules(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	for _, c := range []*client{mei, s.anonymous()} {
		status := 403
		if c != mei {
			status = 401
		}
		c.want(status, "GET", rulesPath, "")
		c.want(status, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"manager","id":""}]}]}`)
	}
	kinds := ada.want(200, "GET", rulesPath, "").at("rules").([]any)
	equal(t, "kinds", len(kinds), len(approvals.Kinds))
	equal(t, "at first", ada.want(200, "GET", rulesPath, "").at("rules", 0, "steps", 0, "approvers", 0, "kind"), "manager")

	role := s.role(ada, "Office", s.number(ada, "mei@example.com"), "", "")
	person := `{"kind":"person","id":` + s.number(ada, "ada@example.com") + `}`
	office := `{"kind":"role","id":"` + role + `"}`
	ada.want(204, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"managersManager"}]},{"all":true,"approvers":[`+person+`,`+office+`]}]}`)
	got := ada.want(200, "GET", rulesPath, "")
	equal(t, "second step", got.at("rules", 0, "steps", 1, "all"), true)
	equal(t, "role", got.at("rules", 0, "steps", 1, "approvers", 1, "id"), role)
	equal(t, "name", got.at("roles", 1, "name"), "Office") // after HR
	// A role that approves something can't go.
	ada.want(409, "DELETE", roles+"/"+role, "")

	ada.want(404, "PUT", rulesPath+"/shoes", `{"steps":[{"approvers":[`+person+`]}]}`)
	builtIn := ""
	for _, r := range ada.want(200, "GET", roles, "").at("roles").([]any) {
		if r := r.(map[string]any); r["kind"] == "employees" {
			builtIn = r["id"].(string)
		}
	}
	for _, steps := range []string{"", `{"approvers":[]}`, `{"approvers":[` + person + `,` + person + `]}`, `{"approvers":[{"kind":"manager","id":"1"}]}`,
		`{"approvers":[{"kind":"person","id":"999"}]}`, `{"approvers":[{"kind":"role","id":"` + builtIn + `"}]}`, `{"approvers":[{"kind":"friend"}]}`} {
		ada.want(400, "PUT", rulesPath+"/timeOff", `{"steps":[`+steps+`]}`)
	}
	ada.want(204, "PUT", rulesPath+"/timeOff", `{"steps":[{"all":false,"approvers":[{"kind":"manager"}]}]}`)
	ada.want(204, "DELETE", roles+"/"+role, "")
}

func TestStandIns(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	hire := func(first string) string {
		id := s.hire(ada, first, "Example", "")
		if first != "Noa" {
			if first != "Mei" {
				s.addUser(first+"@example.com", first, false)
			}
			s.link(ada, id, first+"@example.com")
		}
		return id
	}
	mei, jonas, rosa, noa := hire("Mei"), hire("Jonas"), hire("Rosa"), hire("Noa")
	m, j, r := s.signIn("mei@example.com"), s.signIn("Jonas@example.com"), s.signIn("Rosa@example.com")
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	body := func(employee, standIn string, starts, ends int) string {
		return fmt.Sprintf(`{"employeeId":%q,"standInId":%q,"starts":%q,"ends":%q}`, employee, standIn, day(starts), day(ends))
	}
	id := m.want(201, "POST", standInsPath, body("", jonas, 2, 5)).at("id")
	// They see it, and who has nothing to do with it doesn't.
	for _, c := range []*client{m, j, ada} {
		got := c.want(200, "GET", standInsPath, "")
		equal(t, "who", got.at("results", 0, "employee", "name"), "Mei Example")
		equal(t, "stand-in", got.at("results", 0, "standIn", "name"), "Jonas Example")
	}
	equal(t, "others", len(r.want(200, "GET", standInsPath, "").at("results").([]any)), 0)

	m.want(409, "POST", standInsPath, body("", rosa, 5, 8))
	m.want(201, "POST", standInsPath, body(mei, rosa, 6, 8))
	m.want(403, "POST", standInsPath, body(jonas, rosa, 1, 2))
	ada.want(201, "POST", standInsPath, body(jonas, rosa, 1, 2))
	for _, bad := range []string{body("", mei, 10, 11), body("", noa, 10, 11), body("", "999", 10, 11), body("", "", 10, 11), body("", jonas, 11, 10), body("", jonas, -5, -3), body("", jonas, 10, 400)} {
		m.want(400, "POST", standInsPath, bad)
	}
	ada.want(400, "POST", standInsPath, body("", jonas, 10, 11)) // Ada isn't an employee
	ada.want(400, "POST", standInsPath, body("999", jonas, 10, 11))

	one := standInsPath + "/" + fmt.Sprint(id)
	for _, c := range []*client{j, r} {
		c.want(404, "DELETE", one, "")
	}
	m.want(204, "DELETE", one, "")
	m.want(404, "DELETE", one, "")
	equal(t, "in the log", ada.want(200, "GET", logPath, "").at("results", 0, "subject"), "standIn")

	// In parts.
	s.exec("INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) SELECT $1, $2, current_date + 100 + n, current_date + 100 + n / 2 * 2 + 1 FROM generate_series(1, 150) n", rosa, mei)
	seen, next := map[any]bool{}, standInsPath
	for next != "" {
		page := ada.want(200, "GET", next, "")
		for _, one := range page.at("results").([]any) {
			seen[one.(map[string]any)["id"]] = true
		}
		next, _ = page.at("_links", "next").(string)
	}
	equal(t, "all parts", len(seen), 152)

	s.anonymous().want(401, "GET", standInsPath, "")
	ada.want(200, "POST", people+"/"+mei, `{"employmentHistoryStatus":"terminated"}`)
	m.want(403, "GET", standInsPath, "")
	m.want(403, "POST", standInsPath, body("", jonas, 10, 11))
	r.want(400, "POST", standInsPath, body("", mei, 10, 11))
}
