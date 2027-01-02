package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/mail/mailtest"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/retention"
)

const askedPath = recordsPath + "/requests"

// asks notes that somebody asked for something, and returns the request's id.
func (a *archive) asks(id, day string, deletion bool) string {
	a.t.Helper()
	return a.adaC.want(201, "POST", askedPath, fmt.Sprintf(`{"employeeId":%q,"copy":true,"deletion":%v,"askedOn":%q}`, id, deletion, day)).at("id").(string)
}

// open are the requests that wait, each with the day by which to answer.
func (a *archive) open() string {
	a.t.Helper()
	all := []string{}
	for _, one := range a.adaC.want(200, "GET", recordsPath, "").at("requests").([]any) {
		one := one.(map[string]any)
		all = append(all, fmt.Sprint(one["name"], " ", one["answerBy"]))
	}
	return strings.Join(all, ", ")
}

func TestRecordsRequests(t *testing.T) {
	t.Parallel()
	a := newArchive(t)
	ada := a.adaC
	a.day("2026-02-10")
	dana := a.former("Dana")
	for what, body := range map[string]string{
		"nothing":      `{"employeeId":"` + dana + `","copy":false,"deletion":false,"askedOn":"2026-02-01"}`,
		"tomorrow":     `{"employeeId":"` + dana + `","copy":true,"deletion":false,"askedOn":"2026-02-11"}`,
		"no day":       `{"employeeId":"` + dana + `","copy":true,"deletion":false,"askedOn":"2026-02-30"}`,
		"not a person": `{"employeeId":"999999","copy":true,"deletion":false,"askedOn":"2026-02-01"}`,
	} {
		t.Run(what, func(t *testing.T) { ada.want(400, "POST", askedPath, body) })
	}
	id := a.asks(dana, "2026-01-31", true)
	equal(t, "the last day of a shorter month", a.open(), "Dana Example 2026-02-28")
	one := ada.want(200, "GET", recordsPath+"/people/"+dana, "").at("requests", 0)
	equal(t, "the person's", plainJSON(one), `{"answerBy":"2026-02-28","askedOn":"2026-01-31","closed":null,"copy":true,"deletion":true,"extendedTo":"","extension":"","id":"`+id+`","mostUntil":"2026-04-30","name":"Dana Example","person":"`+dana+`"}`)
	extend := askedPath + "/" + id + "/extend"
	ada.want(400, "POST", extend, `{"until":"2026-04-30","reason":" "}`)
	ada.want(400, "POST", extend, `{"until":"2026-05-01","reason":"Much to look through"}`)
	ada.want(400, "POST", extend, `{"until":"2026-02-28","reason":"Much to look through"}`)
	ada.want(204, "POST", extend, `{"until":"2026-04-30","reason":"Much to look through"}`)
	equal(t, "extended", a.open(), "Dana Example 2026-04-30")
	equal(t, "only once", conflict(ada, "POST", extend, `{"until":"2026-04-30","reason":"Again"}`), "changed")
	ada.want(404, "POST", askedPath+"/999/extend", `{"until":"2026-04-30","reason":"x"}`)

	// What the law still asks for stays, and the rest goes although the company keeps it longer.
	a.old()
	a.exec("UPDATE goals SET created_at = '2014-01-01'")
	rules := map[string][2]any{}
	for _, one := range ada.want(200, "GET", recordsPath+"/rules", "").at("periods").([]any) {
		if kind := one.(map[string]any)["kind"].(string); kind != "log" {
			rules[kind] = [2]any{12, 1200}
		}
	}
	rules["pay"] = [2]any{1200, 1200}
	ada.want(204, "PUT", recordsPath+"/rules", a.rulesOf("other", rules))
	with := `,"request":"` + id + `"`
	equal(t, "required", a.refuses(dana, "pay", with), "required")
	equal(t, "without the request", a.refuses(dana, "reviews", ""), "kept")
	a.erases(dana, "reviews voluntary", with)
	ada.want(204, "POST", askedPath+"/"+id+"/close", "")
	equal(t, "closed", a.open(), "")
	equal(t, "closed already", conflict(ada, "POST", askedPath+"/"+id+"/close", ""), "changed")
	equal(t, "nothing more with it", a.refuses(dana, "job", with), "changed")
	equal(t, "said", ada.want(200, "GET", recordsPath+"/people/"+dana, "").at("requests", 0, "closed") != nil, true)
	equal(t, "the log", a.text("SELECT string_agg(action || ' ' || array_to_string(fields, ','), '; ' ORDER BY id) FROM log WHERE subject = 'record_requests'"), "add copy,deletion; change until; change closed")
	_, shown := ada.try("GET", "/api/serenehr/1/log", "")
	equal(t, "the log's page", strings.Contains(shown, `"subject":"recordRequest"`) && !strings.Contains(shown, "record_requests"), true)

	a.exec("UPDATE retention_periods SET required = 0, kept = 0 WHERE kind <> 'log'")
	a.erases(dana, a.all(dana), "")
	equal(t, "gone with the person", a.text("SELECT count(*)::text FROM record_requests"), "0")
}

func TestRecordsRequestsHere(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	a := &archive{site: o.site, adaC: o.ada}
	ada, me := o.ada, people+"/"+o.mei
	ada.want(200, "POST", me, `{"mobilePhone":"555-0100","city":"Porto"}`)
	ada.want(201, "POST", me+"/photo", inJSON(picture(t, 300, 300)))
	a.exec("UPDATE role_access SET level = 'ask' WHERE scope = 'self' AND field IN ('mobilePhone', 'homePhone')")
	o.asksFor(`"mobilePhone":"555-0200","city":"Bergen"`, "")
	a.exec("UPDATE approvals SET state = 'approved' WHERE kind = 'details'")
	o.asksFor(`"homePhone":"555-0300","city":"Lyon"`, "")
	waits := o.detailsID()
	a.us()
	equal(t, "without a request", a.refuses(o.mei, "voluntary", ""), "here")
	id := a.asks(o.mei, "2026-06-15", true)
	with := `,"request":"` + id + `"`
	equal(t, "the rest is needed", a.refuses(o.mei, "job", with), "here")
	hold := holds(ada, o.mei)
	equal(t, "on hold", a.refuses(o.mei, "voluntary", with), "held")
	ada.want(204, "POST", hold+"/end", "")
	a.erases(o.mei, "voluntary", with)
	equal(t, "gone", spaced(o.value(ada, o.mei, "mobilePhone"), o.value(ada, o.mei, "city"), a.text("SELECT count(*)::text FROM photos")), "<nil> Porto 0")
	equal(t, "what was asked for earlier", a.text("SELECT string_agg(fields::text, ' ' ORDER BY approval_id) FROM change_requests"), `{"city": "Bergen"} {"city": "Lyon"}`)
	equal(t, "what waited", a.text("SELECT state FROM approvals WHERE id = $1::text::bigint", waits), "cancelled")
	equal(t, "nobody is asked to approve it", a.text("SELECT count(*)::text FROM notification_deliveries WHERE status = 'pending' AND approval_id = $1::text::bigint", waits), "0")
}

// postman sends messages about records.
type postman struct {
	*archive
	smtp *mailtest.Server
	read int
}

// mails are the emails that a server that just started sends at a time.
func (p *postman) mails(at string) string {
	p.t.Helper()
	p.clock.set(p.t, at)
	ours := &company.Company{Now: func() time.Time { return *p.clock.at.Load() }}
	sender, err := mail.New(mail.Config{Addr: p.smtp.Addr, From: "SereneHR <hr@example.com>", TLS: "off"}, "https://hr.example.com")
	if err != nil {
		p.t.Fatal(err)
	}
	records := &retention.Service{DB: p.db, Company: ours}
	worker := &notifications.Service{DB: p.db, Company: ours, Mail: sender, Site: "https://hr.example.com", Now: ours.Now, Sources: []notifications.Source{records}}
	if _, err := worker.ProcessOnce(p.t.Context()); err != nil {
		p.t.Fatal(err)
	}
	all, messages := []string{}, p.smtp.Messages()
	for _, m := range messages[p.read:] {
		_, text, _ := mailtest.Read(p.t, m.Data)
		text = strings.Join(strings.Fields(text), " ")
		if strings.Contains(text, "Dana") || !strings.Contains(text, "https://hr.example.com/records") {
			p.t.Errorf("an email says %s", text)
		}
		kind := "?"
		for _, k := range []string{"recordsDue", "recordsRequestDue"} {
			for _, language := range []string{"en", "de", "fr", "pt-BR", "he"} {
				if strings.Contains(text, mail.Translate(language, "email."+k)) {
					kind = k + " " + language
				}
			}
		}
		all = append(all, strings.TrimSuffix(m.To, "@example.com")+" "+kind)
	}
	p.read = len(messages)
	slices.Sort(all)
	return strings.Join(all, ", ")
}

func TestRecordsTell(t *testing.T) {
	t.Parallel()
	p := &postman{archive: newArchive(t), smtp: mailtest.New(t)}
	p.addUser("noor@example.com", "Noor Haddad", true)
	p.exec("INSERT INTO notification_preferences (user_id, email, language) SELECT id, true, 'de' FROM users WHERE email = 'noor@example.com'")
	dana := p.hire(p.adaC, "Dana", "Example", `,"hireDate":"2010-01-01"`)
	p.leaves(dana, "2015-01-01")
	equal(t, "without rules", p.mails("2026-03-01T12:00:00Z"), "")
	p.us()
	equal(t, "too early in the day", p.mails("2026-04-01T08:59:00Z"), "")
	both := "ada recordsDue en, noor recordsDue de"
	equal(t, "the first", p.mails("2026-04-01T09:00:00Z"), both)
	equal(t, "twice in a month", p.mails("2026-04-20T09:00:00Z"), "")
	equal(t, "after the server was down", p.mails("2026-05-03T09:00:00Z"), both)
	hold := holds(p.adaC, dana)
	equal(t, "nothing due", p.mails("2026-06-01T09:00:00Z"), "")
	p.adaC.want(204, "POST", hold+"/end", "")
	equal(t, "later in the month", p.mails("2026-06-12T09:00:00Z"), both)
	equal(t, "in the app", p.adaC.want(200, "GET", "/api/serenehr/1/notifications", "").at("results", 0, "link"), "/records")

	// It was done before the email was sent.
	p.exec("UPDATE retention_settings SET told = NULL")
	p.exec("CREATE FUNCTION done() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO holds (name, everybody) VALUES ('Done', true); RETURN NULL; END $$")
	p.exec("CREATE TRIGGER done AFTER UPDATE OF told ON retention_settings FOR EACH STATEMENT EXECUTE FUNCTION done()")
	equal(t, "done already", p.mails("2026-07-01T09:00:00Z"), "")
	p.exec("DROP TRIGGER done ON retention_settings")

	request := func(day string) string { p.clock.set(t, day+"T07:00:00Z"); return p.asks(dana, day, false) }
	both = "ada recordsRequestDue en, noor recordsRequestDue de"
	id := request("2026-07-10")
	equal(t, "8 days before", p.mails("2026-08-02T12:00:00Z"), "")
	equal(t, "7 days before", p.mails("2026-08-03T09:00:00Z"), both)
	equal(t, "once", p.mails("2026-08-05T09:00:00Z"), "")
	equal(t, "on the day", p.mails("2026-08-10T09:00:00Z"), both)
	equal(t, "once", p.mails("2026-08-12T09:00:00Z"), "")
	p.adaC.want(204, "POST", askedPath+"/"+id+"/extend", `{"until":"2026-10-10","reason":"Much to look through"}`)
	equal(t, "moved", p.mails("2026-09-30T09:00:00Z"), "")
	equal(t, "only the newest", p.mails("2026-10-11T09:00:00Z"), both)
	p.adaC.want(204, "POST", askedPath+"/"+id+"/close", "")
	id = request("2026-11-01")
	p.adaC.want(204, "POST", askedPath+"/"+id+"/close", "")
	equal(t, "closed", p.mails("2026-12-01T09:00:00Z"), "")
	request("2026-12-02")
	p.exec("UPDATE users SET active = false WHERE email = 'noor@example.com'")
	equal(t, "only active ones", p.mails("2027-01-02T09:00:00Z"), "ada recordsRequestDue en")
}
