package server

import (
	"fmt"
	"strings"
	"testing"
)

const people = "/api/v1/employees"

// hire adds an employee as Ada and returns the id.
func (s *site) hire(ada *client, first, last, more string) string {
	s.t.Helper()
	return ada.want(201, "POST", people, fmt.Sprintf(`{"firstName":%q,"lastName":%q%s}`, first, last, more)).at("id").(string)
}

// link makes an account the one of an employee.
func (s *site) link(ada *client, id, email string) {
	s.t.Helper()
	ada.want(204, "PUT", "/api/serenehr/1/employees/"+id+"/account", fmt.Sprintf(`{"email":%q}`, email))
}

func TestEmployees(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id := s.hire(ada, " Mei ", "Tanaka", `,"workEmail":"mei@example.com","dateOfBirth":"1990-02-28","maritalStatus":"married","employeeNumber":17,"photoUrl":"x"`)

	got := ada.want(200, "GET", people+"/"+id+"?fields=firstName,birthDate,marital,20,employeeNumber,homePhone,nothing,displayName", "")
	for name, want := range map[string]any{"id": id, "firstName": "Mei", "birthDate": "1990-02-28", "marital": "Married", "20": "mei@example.com", "employeeNumber": "17", "homePhone": nil, "displayName": "Mei Tanaka"} {
		equal(t, name, got.at(name), want)
	}
	if _, there := got.body.(map[string]any)["nothing"]; there {
		t.Error("a field that doesn't exist is in the answer")
	}
	equal(t, "without fields", len(ada.want(200, "GET", people+"/"+id, "").body.(map[string]any)), 1)

	// The names of the list work too, and only what was sent changes.
	equal(t, "updated", ada.want(200, "POST", people+"/"+id, `{"addressLine1":"1 Main St","preferredName":"May","employeeNumber":null}`).at("id"), id)
	got = ada.want(200, "GET", people+"/"+id+"?fields=address1,displayName,employeeNumber,workEmail", "")
	equal(t, "address", got.at("address1"), "1 Main St")
	equal(t, "display name", got.at("displayName"), "May Tanaka")
	equal(t, "number", got.at("employeeNumber"), nil)
	equal(t, "email", got.at("workEmail"), "mei@example.com")

	other := s.hire(ada, "Jonas", "Weber", "")
	for body, status := range map[string]int{
		`{"firstName":""}`:                               409,
		`{"workEmail":"MEI@example.com"}`:                409,
		`{"workEmail":"not an address"}`:                 409,
		`{"birthDate":"1990-02-30"}`:                     409,
		`{"gender":"x"}`:                                 409,
		`{"linkedinUrl":"javascript:x()"}`:               409,
		`{"city":"a\u0007b"}`:                            409,
		`{"city":["a"]}`:                                 409,
		`{"status":"Inactive"}`:                          400, // follows from the employment status
		`{"displayName":"x"}`:                            400, // made of other fields
		`{"shoeSize":"44"}`:                              400,
		`{"marital":"Single","maritalStatus":"Married"}`: 400,
		`{"photoUrl":"x"}`:                               400,
		`{}`:                                             400,
		`[]`:                                             400,
	} {
		if got := ada.want(status, "POST", people+"/"+other, body); got.at("error", "message") == "" {
			t.Errorf("%s: no message", body)
		}
	}
	ada.want(400, "POST", people, `{"firstName":"Noa"}`)
	ada.want(404, "GET", people+"/999", "")
	ada.want(404, "GET", people+"/x", "")
	ada.want(400, "GET", people+"/"+id+"?field=firstName", "")

	names := map[any]bool{}
	for _, f := range ada.want(200, "GET", "/api/v1/meta/fields", "").body.([]any) {
		names[f.(map[string]any)["alias"]] = true
	}
	equal(t, "fields", names["workEmail"] && names["hireDate"], true)
}

func TestListEmployees(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	for _, name := range []string{"Mei", "jonas", "Noa", "Rosa", "Ada"} {
		s.hire(ada, name, "Example", "")
	}
	ada.want(200, "POST", people+"/4", `{"employmentHistoryStatus":"terminated","city":"Portland"}`)
	names := func(query string) string {
		t.Helper()
		var all []string
		for _, e := range ada.want(200, "GET", people+"?"+query, "").at("data").([]any) {
			all = append(all, e.(map[string]any)["firstName"].(string))
		}
		return strings.Join(all, " ")
	}
	for query, want := range map[string]string{
		"":                         "Mei jonas Noa Rosa Ada",
		"sort=firstName":           "Ada jonas Mei Noa Rosa",
		"sort=-status,-employeeId": "Rosa Ada Noa jonas Mei",
		"filter%5BfirstName%5D=O":  "jonas Noa Rosa",
		"filter[status]=active&filter[displayName]=a":  "Mei jonas Noa Ada",
		"filter[city]=port":                            "Rosa",
		"filter[ids]=3,1":                              "Mei Noa",
		"filter[ids][]=3&filter[ids][]=2":              "jonas Noa",
		`filter={"status":"active","displayName":"a"}`: "Mei jonas Noa Ada",
		`filter={"ids":[3,1],"city":null}`:             "Mei Noa",
	} {
		equal(t, query, names(query), want)
	}
	for _, query := range []string{"sort=city", "filter[shoe]=1", "page[limit]=0", "page[after]=x", "limit=3", "filter[ids]=a", "filter=x", "filter=null", `filter={"shoe":"1"}`, `filter={"city":{}}`, `filter={"city":"a"}&filter[city]=b`, `page={"limit":0}`} {
		ada.want(400, "GET", people+"?"+query, "")
	}

	// Forward to the end and back again, with someone leaving the list on the way.
	seen, next := []string{}, people+`?sort=firstName&page={"limit":2}&fields=city,nothing`
	var back string
	for next != "" {
		page := ada.want(200, "GET", next, "")
		equal(t, "total", page.at("meta", "total"), float64(5))
		for _, e := range page.at("data").([]any) {
			seen = append(seen, e.(map[string]any)["firstName"].(string))
		}
		links := page.at("_links").(map[string]any)
		next = ""
		if link, ok := links["next"].(map[string]any); ok {
			next = link["href"].(string)
		}
		if link, ok := links["prev"].(map[string]any); ok {
			back = link["href"].(string)
		}
	}
	equal(t, "pages", strings.Join(seen, " "), "Ada jonas Mei Noa Rosa")
	equal(t, "back", ada.want(200, "GET", back, "").at("data", 0, "firstName"), "Mei")
	s.exec("DELETE FROM employees WHERE id = 4")
	equal(t, "back from someone who is gone", ada.want(200, "GET", back, "").at("data", 1, "firstName"), "Noa")
}

// What someone may see who isn't an administrator: their own record, and nothing else.
func TestEmployeesAreHidden(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	own := s.hire(ada, "Mei", "Tanaka", `,"birthDate":"1990-02-28"`)
	other := s.hire(ada, "Jonas", "Weber", `,"birthDate":"1985-07-01"`)
	profile := func(id string) string { return "/api/serenehr/1/employees/" + id + "/profile" }

	equal(t, "nobody's record", len(mei.want(200, "GET", people, "").at("data").([]any)), 0)
	equal(t, "without an employee", mei.want(200, "GET", people+"/0?fields=firstName", "").at("id"), "0")
	s.link(ada, own, "MEI@example.com")
	equal(t, "own record", mei.want(200, "GET", people+"/0?fields=birthDate", "").at("birthDate"), "1990-02-28")
	list := mei.want(200, "GET", people+"?fields=birthDate", "")
	equal(t, "total", list.at("meta", "total"), float64(1))
	equal(t, "own", list.at("data", 0, "employeeId"), own)
	equal(t, "search", mei.want(200, "GET", people+"?filter[birthDate]=1985-07-01", "").at("meta", "total"), float64(0))
	equal(t, "by id", mei.want(200, "GET", people+"?filter[ids]="+other, "").at("meta", "total"), float64(0))
	mei.want(403, "GET", people+"/"+other+"?fields=firstName", "")
	mei.want(403, "GET", people+"/999", "") // says nothing about who exists
	mei.want(403, "GET", profile(other), "")
	mei.want(403, "POST", people, `{"firstName":"A","lastName":"B"}`)
	mei.want(403, "POST", people+"/"+other, `{"city":"x"}`)
	mei.want(403, "POST", people+"/"+own, `{"city":"x"}`)
	mei.want(403, "PUT", "/api/serenehr/1/employees/"+other+"/account", `{"email":"mei@example.com"}`)
	s.anonymous().want(401, "GET", people, "")
	s.anonymous().want(401, "GET", profile(own), "")

	p := mei.want(200, "GET", profile(own), "")
	equal(t, "own", p.at("own"), true)
	equal(t, "account", p.at("account"), nil)
	equal(t, "editable", p.at("fields", 0, "editable"), false)
	equal(t, "account for an administrator", ada.want(200, "GET", profile(own), "").at("account", "email"), "mei@example.com")

	ada.want(400, "PUT", "/api/serenehr/1/employees/"+other+"/account", `{"email":"mei@example.com"}`)
	ada.want(400, "PUT", "/api/serenehr/1/employees/"+other+"/account", `{"email":"nobody@example.com"}`)
	ada.want(204, "PUT", "/api/serenehr/1/employees/"+own+"/account", `{"email":null}`)
	mei.want(403, "GET", people+"/"+own, "")
}
