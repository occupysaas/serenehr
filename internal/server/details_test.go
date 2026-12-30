package server

import (
	"fmt"
	"strings"
	"testing"
)

const changes = "/api/serenehr/1/change-requests"

func detailsPath(id string) string { return "/api/serenehr/1/employees/" + id + "/details" }

// allowed tells what someone may do with fields of an employee: edit, ask or view.
func allowed(c *client, id string, names ...string) string {
	c.site.t.Helper()
	have := map[string]string{}
	for _, f := range c.want(200, "GET", "/api/serenehr/1/employees/"+id+"/profile", "").at("fields").([]any) {
		f := f.(map[string]any)
		level := "view"
		if f["asks"] == true {
			level = "ask"
		}
		if f["editable"] == true {
			level += "edit"
		}
		have[f["name"].(string)] = strings.TrimPrefix(level, "view")
		if level == "view" {
			have[f["name"].(string)] = level
		}
	}
	var all []string
	for _, name := range names {
		all = append(all, have[name])
	}
	return strings.Join(all, " ")
}

func TestAskLevel(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	equal(t, "own", allowed(o.meiC, o.mei, "mobilePhone", "gender", "lastName", "city", "birthDate", "workEmail", "jobTitle", "payRate"), "edit edit ask ask ask view view view")
	equal(t, "Rosa's view", allowed(o.rosa, o.mei, "mobilePhone", "lastName", "city"), "view view ")
	equal(t, "administrator", allowed(o.ada, o.mei, "mobilePhone", "lastName"), "edit edit")

	path := people + "/" + o.mei
	o.meiC.want(200, "POST", path, `{"mobilePhone":"555-0111"}`)
	o.meiC.want(403, "POST", path, `{"lastName":"Berg"}`)
	o.meiC.want(403, "POST", path, `{"mobilePhone":"555-0222","lastName":"Berg"}`)
	got := o.ada.want(200, "GET", path+"?fields=lastName,mobilePhone", "")
	equal(t, "saved", fmt.Sprint(got.at("lastName"), got.at("mobilePhone")), "Tanaka555-0111")

	number := o.number(o.ada, "mei@example.com")
	for _, wrong := range []string{`"scope":"reports","field":"city"`, `"scope":"everyone","field":"city"`, `"scope":"self","field":"*"`, `"scope":"self","field":"jobTitle"`, `"scope":"self","field":"timeOff"`, `"scope":"self","field":"photoUrl"`, `"scope":"self","field":"status"`} {
		o.ada.want(400, "POST", roles, `{"name":"X","access":[{`+wrong+`,"level":"ask"}]}`)
	}
	id := o.role(o.ada, "Asks", number, "", `{"scope":"self","field":"workEmail","level":"ask"},{"scope":"self","field":"mobilePhone","level":"ask"},{"scope":"self","field":"city","level":"edit"}`)
	equal(t, "highest of two roles", allowed(o.meiC, o.mei, "workEmail", "mobilePhone", "city"), "ask edit edit")
	o.ada.want(204, "PUT", roles+"/"+id, `{"name":"Asks","permissions":[],"members":[`+number+`],"access":[]}`)

	catalog := o.ada.want(200, "GET", roles, "").at("fields").([]any)
	for _, f := range catalog {
		f := f.(map[string]any)
		if want := map[string]bool{"city": true, "lastName": true, "workEmail": true}[f["name"].(string)]; want && f["askable"] != true {
			t.Error(f)
		} else if (f["group"] == "jobInfo" || f["name"] == "timeOff" || f["name"] == "status") && f["askable"] != false {
			t.Error(f)
		}
	}
}

// hrTeam is an office in which Lena is the only one in the role HR.
func hrTeam(t *testing.T) *office {
	t.Helper()
	o := newOffice(t)
	o.exec("DELETE FROM role_members")
	o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'lena@example.com'")
	return o
}

// asksFor sends changes of Mei by herself, and tells what happened to them.
func (o *office) asksFor(fields, note string) string {
	o.t.Helper()
	body := `{"fields":{` + fields + `}}`
	if note != "" {
		body = fmt.Sprintf(`{"fields":{%s},"note":%q}`, fields, note)
	}
	got := o.meiC.want(200, "POST", detailsPath(o.mei), body)
	return asJSON(got.at("changed")) + asJSON(got.at("asked"))
}

// detailsFor tells what waits for someone: each request with the values now and asked for.
func detailsFor(c *client) string {
	c.site.t.Helper()
	var all []string
	for _, one := range c.want(200, "GET", changes+"/waiting", "").at("requests").([]any) {
		one := one.(map[string]any)
		text := one["name"].(string)
		for _, f := range one["fields"].([]any) {
			f := f.(map[string]any)
			text += fmt.Sprintf(" %v:%v>%v", f["name"], f["now"], f["asked"])
		}
		all = append(all, text+" "+one["note"].(string))
	}
	return strings.Join(all, "; ")
}

func (o *office) detailsID() string {
	o.t.Helper()
	return o.meiC.want(200, "GET", detailsPath(o.mei), "").at("request", "id").(string)
}

func (o *office) meiHas(names ...string) string {
	o.t.Helper()
	got := o.ada.want(200, "GET", people+"/"+o.mei+"?fields="+strings.Join(names, ","), "")
	var all []string
	for _, name := range names {
		all = append(all, fmt.Sprint(got.at(name)))
	}
	return strings.Join(all, " ")
}

func TestAskForDetails(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	path := detailsPath(o.mei)
	equal(t, "nothing yet", asJSON(o.meiC.want(200, "GET", path, "").body), `{"request":null}`)
	equal(t, "both kinds", o.asksFor(`"mobilePhone":"555-0111","lastName":" Berg "`, "I married"), `["mobilePhone"]["lastName"]`)
	equal(t, "saved", o.meiHas("mobilePhone", "lastName"), "555-0111 Tanaka")
	equal(t, "waits", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Berg I married")
	own := o.meiC.want(200, "GET", path, "").at("request").(map[string]any)
	equal(t, "own", asJSON([]any{own["state"], own["fields"], own["note"], own["waitingFor"], own["canCancel"]}), `["pending",[{"asked":"Berg","name":"lastName","now":"Tanaka","type":"text"}],"I married",["Lena Koch"],true]`)

	// More joins what waits, and the old request is over.
	old := o.detailsID()
	equal(t, "more", o.asksFor(`"city":"Porto","lastName":"Bergen"`, ""), `[]["city","lastName"]`)
	equal(t, "joined", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Bergen city:<nil>>Porto I married")
	o.lena.want(409, "PUT", changes+"/"+old, `{"status":"approved"}`)
	// Back to what counts.
	equal(t, "back", o.asksFor(`"lastName":"Tanaka"`, "Only the city"), `[][]`)
	equal(t, "without the name", detailsFor(o.lena), "Mei Tanaka city:<nil>>Porto Only the city")
	equal(t, "all back", o.asksFor(`"city":""`, ""), `[][]`)
	equal(t, "nothing waits", detailsFor(o.lena), "")
	equal(t, "nothing of it", asJSON(o.meiC.want(200, "GET", path, "").body), `{"request":null}`)
	equal(t, "what already counts", o.asksFor(`"lastName":"Tanaka","mobilePhone":"555-0112"`, ""), `["mobilePhone"][]`)
	equal(t, "still nothing", detailsFor(o.lena), "")

	for body, want := range map[string]string{
		`{"fields":{"mobilePhone":"1","lastName":""}}`:                           "lastName",
		`{"fields":{"mobilePhone":"1","birthDate":"yesterday"}}`:                 "birthDate",
		`{"fields":{"mobilePhone":"1","shoes":"42"}}`:                            "shoes",
		`{"fields":{"mobilePhone":"1","addressLine1":"A","address1":"B"}}`:       "address1",
		`{"fields":{"mobilePhone":"1","jobTitle":"Boss"}}`:                       "jobTitle",
		`{"fields":{"mobilePhone":[7]}}`:                                         "mobilePhone",
		`{"fields":{"city":"Porto"},"note":"` + strings.Repeat("x", 1001) + `"}`: "note",
		`{"fields":{}}`: "fields",
	} {
		if got := o.meiC.want(400, "POST", path, body).at("error", "fields").(map[string]any); got[want] == nil {
			t.Error(body, got)
		}
	}
	o.meiC.want(403, "POST", path, `{"fields":{"mobilePhone":"1","workEmail":"boss@example.com"}}`)
	equal(t, "nothing was saved", o.meiHas("mobilePhone"), "555-0112")
	equal(t, "nothing was asked", detailsFor(o.lena), "")

	// Only for oneself. Others change what they may, and nobody asks for someone else.
	o.jonas.want(403, "POST", path, `{"fields":{"city":"Porto"}}`)
	o.rosa.want(403, "POST", path, `{"fields":{"city":"Porto"}}`)
	o.jonas.want(403, "GET", path, "")
	o.anonymous().want(401, "POST", path, `{"fields":{"city":"Porto"}}`)
	equal(t, "by HR", asJSON(o.lena.want(200, "POST", path, `{"fields":{"city":"Porto"}}`).at("changed")), `["city"]`)
}

func TestDecideOnDetails(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	count := func(c *client) float64 {
		t.Helper()
		return c.want(200, "GET", "/api/serenehr/1/approvals/waiting/count", "").at("count").(float64)
	}
	put := func(c *client, want int, body string) {
		t.Helper()
		c.want(want, "PUT", changes+"/"+o.detailsID(), body)
	}
	o.asksFor(`"lastName":"Berg","city":"Porto"`, "")
	equal(t, "HR", count(o.lena), 1.0)
	equal(t, "manager", fmt.Sprintf("%v %s", count(o.rosa), detailsFor(o.rosa)), "0 ")
	put(o.rosa, 403, `{"status":"approved"}`)
	put(o.jonas, 403, `{"status":"cancelled"}`)
	put(o.meiC, 403, `{"status":"approved"}`)
	put(o.ada, 403, `{"status":"approved"}`) // it isn't their turn
	put(o.lena, 400, `{"status":"refused"}`)
	put(o.lena, 400, `{"status":"maybe"}`)
	put(o.lena, 403, `{"status":"cancelled"}`)
	equal(t, "unchanged", o.meiHas("lastName", "city"), "Tanaka <nil>")
	put(o.lena, 200, `{"status":"refused","note":"Send the certificate"}`)
	refused := o.meiC.want(200, "GET", detailsPath(o.mei), "").at("request").(map[string]any)
	equal(t, "refused", asJSON([]any{refused["state"], refused["answer"], refused["canCancel"], refused["waitingFor"]}), `["refused","Send the certificate",false,[]]`)
	equal(t, "only told to Mei", asJSON(o.lena.want(200, "GET", detailsPath(o.mei), "").body), `{"request":null}`)
	put(o.lena, 409, `{"status":"approved"}`)

	// The value changed meanwhile: HR sees what counts now, and sets what was asked for.
	o.asksFor(`"lastName":"Berg","city":"Porto"`, "")
	o.ada.want(200, "POST", people+"/"+o.mei, `{"city":"Bergen"}`)
	equal(t, "now", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Berg city:Bergen>Porto ")
	put(o.lena, 200, `{"status":"approved","note":"Congratulations"}`)
	equal(t, "approved", o.meiHas("lastName", "city"), "Berg Porto")
	over := o.meiC.want(200, "GET", detailsPath(o.mei), "").at("request").(map[string]any)
	equal(t, "over", fmt.Sprint(over["state"], " ", over["answer"]), "approved Congratulations")
	o.exec("UPDATE approval_decisions SET created_at = created_at - interval '31 days'")
	equal(t, "a month later", asJSON(o.meiC.want(200, "GET", detailsPath(o.mei), "").body), `{"request":null}`)

	// Taken back.
	o.asksFor(`"city":"Oslo"`, "")
	put(o.meiC, 200, `{"status":"cancelled"}`)
	equal(t, "taken back", fmt.Sprint(detailsFor(o.lena), o.meiHas("city"), count(o.lena)), "Porto0")

	// Someone else got the address first.
	o.exec("INSERT INTO role_access SELECT id, 'self', 'workEmail', 'ask' FROM roles WHERE kind = 'employees' ON CONFLICT (role_id, scope, field) DO UPDATE SET level = 'ask'")
	o.asksFor(`"workEmail":"new@example.com"`, "")
	o.hire(o.ada, "Kai", "Berg", `,"workEmail":"new@example.com"`)
	put(o.lena, 400, `{"status":"approved"}`)
	equal(t, "still waits", count(o.lena), 1.0)
	put(o.meiC, 200, `{"status":"cancelled"}`)

	// Two answers at once.
	for range 5 {
		o.asksFor(`"city":"Oslo"`, "")
		path := changes + "/" + o.detailsID()
		o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'jonas@example.com' ON CONFLICT DO NOTHING")
		a, b := atOnce(func() int { return o.lena.status("PUT", path, `{"status":"approved"}`) }, func() int { return o.jonas.status("PUT", path, `{"status":"refused","note":"No"}`) })
		if min(a, b) != 200 || max(a, b) != 409 {
			t.Error(a, b)
		}
		o.ada.want(200, "POST", people+"/"+o.mei, `{"city":"Porto"}`)
	}

	// Papers are still sent to who left.
	o.asksFor(`"city":"Oslo"`, "")
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/employmentStatus", `{"date":"2026-06-01","employmentStatus":"Terminated"}`)
	equal(t, "left, asks", o.asksFor(`"state":"Oslo"`, ""), `[]["state"]`)
	put(o.lena, 200, `{"status":"approved"}`)
	equal(t, "left, approved", o.meiHas("city", "state"), "Oslo Oslo")
}

// Whoever is in HR changes other records at once, and their own as well. With another rule
// they still can't approve what they asked for.
func TestNobodyApprovesTheirDetails(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	o.ada.want(204, "PUT", "/api/serenehr/1/approval-rules/details", `{"steps":[{"all":false,"approvers":[{"kind":"person","id":`+o.number(o.ada, "mei@example.com")+`}]}]}`)
	o.asksFor(`"city":"Oslo"`, "")
	equal(t, "Mei", detailsFor(o.meiC), "")
	o.meiC.want(403, "PUT", changes+"/"+o.detailsID(), `{"status":"approved"}`)
	equal(t, "administrators", detailsFor(o.ada), "Mei Tanaka city:<nil>>Oslo ")
}

func TestDetailsAreHidden(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	o.asksFor(`"lastName":"Verysecret","city":"Porto"`, "Hushhush")
	id := o.detailsID()
	// Jonas approves, and may see nothing of Mei otherwise.
	jonas := o.number(o.ada, "jonas@example.com")
	o.exec("UPDATE approvals SET steps = $1::text::jsonb WHERE kind = 'details'", `[{"all":false,"approvers":[{"kind":"person","id":`+jonas+`}]},{"all":false,"approvers":[{"kind":"person","id":`+o.number(o.ada, "lena@example.com")+`}]}]`)
	equal(t, "approver", detailsFor(o.jonas), "Mei Tanaka lastName:Tanaka>Verysecret city:<nil>>Porto Hushhush")
	o.jonas.want(403, "GET", people+"/"+o.mei+"?fields=city", "")
	o.jonas.want(403, "GET", detailsPath(o.mei), "")
	equal(t, "lena's turn comes later", detailsFor(o.lena), "")
	o.lena.want(403, "PUT", changes+"/"+id, `{"status":"approved"}`)
	o.jonas.want(200, "PUT", changes+"/"+id, `{"status":"approved"}`)
	equal(t, "after the answer", detailsFor(o.jonas), "")
	equal(t, "next step", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Verysecret city:<nil>>Porto Hushhush")

	// Rosa sees names and no addresses, so she learns only of the name, and not the note.
	seen := o.rosa.want(200, "GET", detailsPath(o.mei), "").at("request").(map[string]any)
	equal(t, "Rosa", asJSON([]any{seen["fields"], seen["note"], seen["canCancel"]}), `[[{"asked":"Verysecret","name":"lastName","now":"Tanaka","type":"text"}],"",false]`)
	o.asksFor(`"lastName":"Tanaka"`, "")
	equal(t, "nothing for Rosa", asJSON(o.rosa.want(200, "GET", detailsPath(o.mei), "").body), `{"request":null}`)

	var log string
	if err := o.db.QueryRow(t.Context(), "SELECT string_agg(l::text, ' ') FROM log l").Scan(&log); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"Verysecret", "Porto", "Hushhush"} {
		if strings.Contains(log, word) {
			t.Error("the log has", word)
		}
	}
	entries := asJSON(o.ada.want(200, "GET", "/api/serenehr/1/log?employee="+o.mei, "").at("results"))
	for _, want := range []string{`"action":"view"`, `"subject":"changeRequest"`, `"fields":["city","lastName"]`} {
		if !strings.Contains(entries, want) {
			t.Errorf("the log has no %s: %s", want, entries)
		}
	}
	o.anonymous().want(401, "GET", changes+"/waiting", "")
	o.anonymous().want(401, "PUT", changes+"/"+id, `{"status":"approved"}`)
	o.jonas.want(403, "PUT", changes+"/999999", `{"status":"approved"}`)
	o.ada.want(404, "PUT", changes+"/999999", `{"status":"approved"}`)
}

// What people write to each other about a request is for them, not for everyone who may see
// the fields.
func TestDetailsNotesArePrivate(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	texts := func(c *client) string {
		t.Helper()
		got := c.want(200, "GET", detailsPath(o.mei), "")
		return fmt.Sprint(got.at("request", "note"), "|", got.at("request", "answer"))
	}
	rosa, lena := o.number(o.ada, "rosa@example.com"), o.number(o.ada, "lena@example.com")
	jonas := `{"all":false,"approvers":[{"kind":"person","id":` + o.number(o.ada, "jonas@example.com") + `}]}`
	o.ada.want(204, "PUT", "/api/serenehr/1/approval-rules/details", `{"steps":[`+jonas+`,{"all":false,"approvers":[{"kind":"person","id":`+lena+`}]}]}`)
	o.asksFor(`"lastName":"Berg"`, "Private")
	equal(t, "manager", texts(o.rosa), "|")
	equal(t, "not Lena's turn", texts(o.lena), "|")
	o.jonas.want(200, "PUT", changes+"/"+o.detailsID(), `{"status":"approved","note":"I saw the certificate"}`)
	equal(t, "manager after the first step", texts(o.rosa), "|")
	equal(t, "next approver", texts(o.lena), "Private|I saw the certificate")
	equal(t, "Mei", texts(o.meiC), "Private|I saw the certificate")

	// A manager who approves reads them.
	o.ada.want(204, "PUT", "/api/serenehr/1/approval-rules/details", `{"steps":[{"all":false,"approvers":[{"kind":"person","id":`+rosa+`}]}]}`)
	o.asksFor(`"lastName":"Bergen"`, "For Rosa")
	equal(t, "Rosa approves", texts(o.rosa), "For Rosa|")
}

func TestDetailsOfOthersStay(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	o.asksFor(`"lastName":"Berg","city":"Porto"`, "I moved")
	id := o.detailsID()
	o.lena.want(200, "POST", detailsPath(o.mei), `{"fields":{"city":"Porto"}}`)
	equal(t, "still the same", o.detailsID(), id)
	equal(t, "still Lena's", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Berg city:Porto>Porto I moved")

	// An empty note takes the old one away, and no note leaves it.
	o.meiC.want(200, "POST", detailsPath(o.mei), `{"fields":{"state":"Norte"},"note":""}`)
	equal(t, "emptied", detailsFor(o.lena), "Mei Tanaka lastName:Tanaka>Berg city:Porto>Porto state:<nil>>Norte ")
}

func TestDetailsWithoutAccessAnymore(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	o.asksFor(`"marital":"Married","city":"Porto"`, "")
	o.exec("DELETE FROM role_access a USING roles r WHERE r.id = a.role_id AND r.kind = 'employees' AND a.field = 'marital'")
	o.ada.want(200, "POST", people+"/"+o.mei, `{"marital":"Single"}`)
	own := asJSON(o.meiC.want(200, "GET", detailsPath(o.mei), "").at("request", "fields"))
	if strings.Contains(own, "marital") || !strings.Contains(own, "Porto") {
		t.Error(own)
	}
	o.asksFor(`"state":"Norte"`, "")
	equal(t, "joined without it", detailsFor(o.lena), "Mei Tanaka city:<nil>>Porto state:<nil>>Norte ")
}

func TestDetailsAnswerStays(t *testing.T) {
	t.Parallel()
	o := hrTeam(t)
	o.asksFor(`"city":"Porto"`, "")
	o.lena.want(200, "PUT", changes+"/"+o.detailsID(), `{"status":"refused","note":"Send the lease"}`)
	o.asksFor(`"city":"Porto"`, "")
	o.meiC.want(200, "PUT", changes+"/"+o.detailsID(), `{"status":"cancelled"}`)
	equal(t, "answer", o.meiC.want(200, "GET", detailsPath(o.mei), "").at("request", "answer"), "Send the lease")
}
