package server

import (
	"fmt"
	"strings"
	"testing"
)

const roles = "/api/serenehr/1/roles"

// role changes one of the roles that are always there, or makes one for members.
func (s *site) role(ada *client, name, members, permissions, access string) string {
	s.t.Helper()
	body := fmt.Sprintf(`{"name":%q,"members":[%s],"permissions":[%s],"access":[%s]}`, name, members, permissions, access)
	for _, r := range ada.want(200, "GET", roles, "").at("roles").([]any) {
		if r := r.(map[string]any); r["name"] == name {
			ada.want(204, "PUT", roles+"/"+r["id"].(string), body)
			return r["id"].(string)
		}
	}
	return ada.want(201, "POST", roles, body).at("id").(string)
}

// number is an account's number, in quotes.
func (s *site) number(ada *client, email string) string {
	s.t.Helper()
	for id, u := range ada.want(200, "GET", "/api/v1/meta/users", "").body.(map[string]any) {
		if u.(map[string]any)["email"] == email {
			return `"` + id + `"`
		}
	}
	s.t.Fatalf("no account %s", email)
	return ""
}

// A shop: Rosa leads Mei and Jonas leads nobody. Mei leads Noa.
func TestRoles(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.options(ada, "department", "Workshop", "Shop")
	add := func(first, department, manager string) string {
		t.Helper()
		id := s.hire(ada, first, "Example", fmt.Sprintf(`,"hireDate":"2020-01-01","department":%q,"reportsTo":%q,"payRate":"100","payType":"Hourly","paidPer":"Hour","homePhone":"555-0100","compensationComment":"secret note"`, department, manager))
		return id
	}
	rosa := add("Rosa", "Shop", "")
	mei := add("Mei", "Workshop", rosa)
	noa := add("Noa", "Workshop", mei)
	jonas := add("Jonas", "Workshop", rosa)
	s.link(ada, mei, "mei@example.com")
	s.addUser("rosa@example.com", "Rosa Example", false)
	s.link(ada, rosa, "rosa@example.com")
	m, r := s.signIn("mei@example.com"), s.signIn("rosa@example.com")

	// ids says who someone sees, by every way there is.
	const wanted = "?fields=jobTitle,payRate,homePhone,compensationComment,displayName"
	ids := func(c *client) string {
		t.Helper()
		var all []string
		for _, e := range c.want(200, "GET", people, "").at("data").([]any) {
			all = append(all, e.(map[string]any)["employeeId"].(string))
		}
		seen := strings.Join(all, " ")
		for _, id := range []string{rosa, mei, noa, jonas} {
			status := 403
			if strings.Contains(" "+seen+" ", " "+id+" ") {
				status = 200
			}
			c.want(status, "GET", people+"/"+id+wanted, "")
			c.want(status, "GET", people+"/"+id+"/tables/jobInfo", "")
			c.want(status, "GET", "/api/serenehr/1/employees/"+id+"/profile", "")
			c.want(status, "GET", "/api/serenehr/1/employees/"+id+"/history", "")
			if status == 403 {
				c.want(status, "GET", "/api/serenehr/1/employees/"+id+"/time-off", "")
				c.want(status, "GET", "/api/v1/employees/"+id+"/time_off/calculator", "")
			}
		}
		equal(t, "changed", len(c.want(200, "GET", people+"/changed?since=2000-01-01", "").at("employees").(map[string]any)), len(all))
		rows := map[any]bool{}
		for _, row := range c.want(200, "GET", people+"/all/tables/jobInfo", "").body.([]any) {
			rows[row.(map[string]any)["employeeId"]] = true
		}
		equal(t, "rows", len(rows), len(all))
		return seen
	}
	equal(t, "Rosa sees everyone below", ids(r), strings.Join([]string{rosa, mei, noa, jonas}, " "))
	equal(t, "Mei sees", ids(m), mei+" "+noa)

	// Managers don't see pay, nor what is private. The own pay is seen, and not the comment.
	got := m.want(200, "GET", people+"/"+noa+wanted, "").body.(map[string]any)
	equal(t, "fields of a report", fmt.Sprintf("%d %v", len(got), got["displayName"]), "3 Noa Example")
	own := m.want(200, "GET", people+"/"+mei+wanted, "").body.(map[string]any)
	equal(t, "own pay", own["payRate"], "100.00 USD")
	if _, there := own["compensationComment"]; there {
		t.Error("the own record shows the comment about pay")
	}
	equal(t, "pay rows of a report", len(m.want(200, "GET", people+"/"+noa+"/tables/compensation", "").body.([]any)), 0)
	list := m.want(200, "GET", people+"?fields=payRate", "").at("data")
	equal(t, "restricted", list.([]any)[1].(map[string]any)["_restrictedFields"].([]any)[0], "payRate")
	// Nor by filtering or sorting.
	equal(t, "filter", m.want(200, "GET", people+"?filter[payRate]=100", "").at("meta", "total"), float64(1))
	equal(t, "filter by phone", m.want(200, "GET", people+"?filter[homePhone]=555", "").at("meta", "total"), float64(1))
	m.want(403, "POST", people+"/"+noa, `{"payRate":"1"}`)

	// Other reaches.
	s.role(ada, "Managers", "", "", `{"scope":"reports","field":"jobTitle","level":"view"}`)
	equal(t, "direct reports", ids(r), strings.Join([]string{rosa, mei, jonas}, " "))
	s.role(ada, "Managers", "", "", "")
	equal(t, "nothing", ids(r), rosa)
	team := s.role(ada, "Team", s.number(ada, "mei@example.com"), "", `{"scope":"department","field":"city","level":"edit"},{"scope":"department","field":"jobTitle","level":"view"}`)
	equal(t, "department", ids(m), strings.Join([]string{mei, noa, jonas}, " "))
	m.want(200, "POST", people+"/"+jonas, `{"city":"Portland"}`)
	m.want(403, "POST", people+"/"+mei, `{"city":"Portland"}`)
	m.want(403, "POST", people+"/"+jonas, `{"city":"Portland","state":"OR"}`)
	ada.want(204, "DELETE", roles+"/"+team, "")
	equal(t, "removed", ids(m), mei)

	// HR may do everything about people, but not about roles.
	hr := s.role(ada, "HR", s.number(ada, "rosa@example.com"), `"employees.add","lists.manage"`, `{"scope":"everyone","field":"*","level":"edit"}`)
	equal(t, "HR", ids(r), strings.Join([]string{rosa, mei, noa, jonas}, " "))
	equal(t, "comment", r.want(200, "GET", people+"/"+mei+wanted, "").at("compensationComment"), "secret note")
	r.want(200, "GET", "/api/v1/meta/lists", "")
	r.want(201, "POST", people, `{"firstName":"New","lastName":"Person","payRate":"1","payType":"Hourly","paidPer":"Hour"}`)
	for _, request := range [][2]string{{"GET", roles}, {"POST", roles}, {"PUT", roles + "/" + hr}, {"DELETE", roles + "/" + hr}, {"GET", "/api/v1/meta/users"}} {
		r.want(403, request[0], request[1], `{"name":"Mine"}`)
		s.anonymous().want(401, request[0], request[1], `{"name":"Mine"}`)
	}
	equal(t, "permissions", len(r.want(200, "GET", "/api/serenehr/1/access", "").at("permissions").([]any)), 2)
	equal(t, "no permissions", len(m.want(200, "GET", "/api/serenehr/1/access", "").at("permissions").([]any)), 0)
	// Adding people doesn't give access to pay.
	s.role(ada, "Reception", s.number(ada, "mei@example.com"), `"employees.add"`, "")
	m.want(201, "POST", people, `{"firstName":"Another","lastName":"Person"}`)
	m.want(403, "POST", people, `{"firstName":"Another","lastName":"Person","payRate":"1","payType":"Hourly","paidPer":"Hour"}`)

	// Whoever doesn't work here anymore keeps only their own record.
	ada.want(200, "POST", people+"/"+rosa, `{"employmentHistoryStatus":"Terminated"}`)
	equal(t, "left", ids(r), rosa)
	r.want(403, "POST", people, `{"firstName":"New","lastName":"Person"}`)

	for _, body := range []string{
		`{"name":""}`, `{"name":"hr"}`, `{"name":"X","permissions":["all"]}`, `{"name":"X","members":["999"]}`,
		`{"name":"X","access":[{"scope":"self","field":"shoes","level":"view"}]}`,
		`{"name":"X","access":[{"scope":"self","field":"displayName","level":"view"}]}`,
		`{"name":"X","access":[{"scope":"all","field":"*","level":"view"}]}`,
		`{"name":"X","access":[{"scope":"self","field":"*","level":"none"}]}`,
	} {
		ada.want(400, "POST", roles, body)
	}
	ada.want(404, "PUT", roles+"/999", `{"name":"X"}`)
	for _, r := range ada.want(200, "GET", roles, "").at("roles").([]any) {
		if r := r.(map[string]any); r["kind"] != "custom" {
			ada.want(404, "DELETE", roles+"/"+r["id"].(string), "")
			ada.want(400, "PUT", roles+"/"+r["id"].(string), `{"name":"X","members":[`+s.number(ada, "mei@example.com")+`]}`)
		}
	}
	equal(t, "disabled", len(ada.want(200, "GET", "/api/v1/meta/users?status=disabled", "").body.(map[string]any)), 0)
}
