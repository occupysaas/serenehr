package server

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/mail/mailtest"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/reviews"
)

// post is the crew with a mail server.
type post struct {
	*crew
	smtp   *mailtest.Server
	sender *mail.Sender
	read   int
}

func newPost(t *testing.T) *post {
	t.Helper()
	p := &post{crew: newCrew(t), smtp: mailtest.New(t)}
	sender, err := mail.New(mail.Config{Addr: p.smtp.Addr, From: "SereneHR <hr@example.com>", TLS: "off"}, "https://hr.example.com")
	if err != nil {
		t.Fatal(err)
	}
	p.sender = sender
	return p
}

// worker is what runs beside a server, and knows nothing of an earlier one.
func (p *post) worker() *notifications.Service {
	ours := &company.Company{Now: func() time.Time { return *p.now.at.Load() }}
	rounds := &reviews.Service{DB: p.db, Company: ours}
	return &notifications.Service{DB: p.db, Company: ours, Mail: p.sender, Site: "https://hr.example.com", Now: ours.Now, Before: rounds.Tell, Still: rounds.Still}
}

// works sends at a time what is to be sent, as a server that just started.
func (p *post) works(at string) {
	p.t.Helper()
	p.now.set(p.t, at)
	// What opens is written down with the real time, and not with the one of the test.
	p.exec("UPDATE notification_deliveries SET scheduled_for = $1::text::timestamptz WHERE kind = 'reviewOpen' AND attempts = 0 AND status = 'pending'", at)
	if _, err := p.worker().ProcessOnce(p.t.Context()); err != nil {
		p.t.Fatal(err)
	}
}

// fresh tells which emails came since the last time, each with its reader and kind.
func (p *post) fresh() string {
	p.t.Helper()
	all := []string{}
	messages := p.smtp.Messages()
	for _, m := range messages[p.read:] {
		_, text, _ := mailtest.Read(p.t, m.Data)
		kind := "?"
		for _, k := range []string{"reviewToWrite", "reviewDue", "reviewOpen", "reviewsLate"} {
			if strings.Contains(strings.Join(strings.Fields(text), " "), mail.Translate("en", "email."+k)) {
				kind = k
			}
		}
		all = append(all, strings.TrimSuffix(m.To, "@example.com")+" "+kind)
	}
	p.read = len(messages)
	slices.Sort(all)
	return strings.Join(all, ", ")
}

func (p *post) mails(at string) string {
	p.t.Helper()
	p.works(at)
	return p.fresh()
}

// started is a round for Mei and Ben, and more people, whose first messages were sent.
func (p *post) started(more ...string) string {
	p.t.Helper()
	round := p.workshop("Workshop")
	for _, id := range more {
		p.decides(round, id, map[string]string{p.omar: "Omar", p.noa: "Noa"}[id], "add", "")
	}
	goes(p.ada, round, "start")
	p.mails("2026-06-15T13:00:00Z")
	return round
}

func TestReviewMessagesStart(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.workshop("Workshop")
	p.decides(round, p.omar, "Omar", "add", "")
	equal(t, "a draft", p.mails("2026-06-15T12:00:00Z"), "")
	goes(p.ada, round, "start")
	equal(t, "at any hour, and Rosa once for two", p.mails("2026-06-16T03:00:00Z"), "ben reviewToWrite, lena reviewToWrite, mei reviewToWrite, omar reviewToWrite, rosa reviewToWrite")
	equal(t, "only once", p.mails("2026-06-17T12:00:00Z"), "")
	p.moves(p.ben, "2026-06-18", `"reportsTo":"`+p.other+`","department":"Workshop"`)
	equal(t, "a new manager", p.mails("2026-06-18T12:00:00Z"), "jonas reviewToWrite")
	p.decides(round, p.mei, "Mei", "choose", by(p.noa))
	equal(t, "a chosen writer", p.mails("2026-06-19T12:00:00Z"), "noa reviewToWrite")
	kim, _ := p.member("Kim", `"reportsTo":"`+p.boss+`"`)
	zoe := p.hire(p.ada, "Zoe", "Lind", `,"hireDate":"2020-01-01"`)
	p.decides(round, kim, "Kim", "add", "")
	p.decides(round, zoe, "Zoe", "add", "")
	equal(t, "somebody who was added, and nobody without an account", p.mails("2026-06-20T12:00:00Z"), "kim reviewToWrite")
}

func TestReviewMessagesDue(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started()
	equal(t, "before 9", p.mails("2027-01-08T08:59:00Z"), "")
	equal(t, "7 days", p.mails("2027-01-08T09:00:00Z"), "ben reviewDue, mei reviewDue")
	equal(t, "the day after", p.mails("2027-01-09T12:00:00Z"), "")
	finishes(p.meiC, paperPath(round, p.mei, "self"))
	equal(t, "2 days, and nothing for who is done", p.mails("2027-01-13T12:00:00Z"), "ben reviewDue")
	p.decides(round, p.ben, "Ben", "moreTime", `,"selfDue":"2027-01-20"`)
	equal(t, "more time", p.mails("2027-01-15T12:00:00Z"), "ben reviewDue")
	equal(t, "2 days before the later day", p.mails("2027-01-18T12:00:00Z"), "ben reviewDue")
	equal(t, "on the later day", p.mails("2027-01-20T12:00:00Z"), "ben reviewDue")
	finishes(p.benC, paperPath(round, p.ben, "self"))
	equal(t, "the managers", p.mails("2027-01-22T12:00:00Z"), "lena reviewDue, rosa reviewDue")
	p.exec("UPDATE company_settings SET reminders = false")
	equal(t, "switched off", p.mails("2027-01-27T12:00:00Z"), "")
	p.exec("UPDATE company_settings SET reminders = true")
	equal(t, "switched on", p.mails("2027-01-27T13:00:00Z"), "lena reviewDue, rosa reviewDue")
	p.ada.want(204, "PATCH", round, changing(p.ada, round, `,"managerDue":"2027-02-12"`))
	equal(t, "moved", p.mails("2027-01-29T12:00:00Z"), "")
	equal(t, "7 days before the new day", p.mails("2027-02-05T12:00:00Z"), "lena reviewDue, rosa reviewDue")
}

func TestReviewMessagesAfterAWhile(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.started()
	equal(t, "one for each, however much was missed", p.mails("2027-01-29T12:00:00Z"), "ada reviewsLate, ben reviewDue, lena reviewDue, mei reviewDue, rosa reviewDue")
	equal(t, "not again", p.mails("2027-01-29T13:00:00Z"), "")
}

func TestReviewMessagesAway(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started(p.omar)
	for _, id := range []string{p.boss, p.hr} {
		p.off(id, p.vacation, "approved", "2027-01-20", "2027-02-02", "1")
	}
	finishes(p.meiC, paperPath(round, p.mei, "self"))
	finishes(p.benC, paperPath(round, p.ben, "self"))
	finishes(p.omarC, paperPath(round, p.omar, "self"))
	for _, day := range []string{"2027-01-22", "2027-01-27", "2027-01-29"} {
		equal(t, "away on "+day, p.mails(day+"T12:00:00Z"), "")
	}
	equal(t, "still away", p.mails("2027-02-02T12:00:00Z"), "ada reviewsLate")
	finishes(p.lena, paperPath(round, p.ben, "manager"))
	p.works("2027-02-03T08:00:00Z")
	equal(t, "what opened meanwhile", p.fresh(), "ben reviewOpen, lena reviewOpen")
	equal(t, "back, once, and not for who is done", p.mails("2027-02-03T09:00:00Z"), "rosa reviewDue")
	equal(t, "the next day", p.mails("2027-02-04T09:00:00Z"), "")
}

func TestReviewMessagesLate(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	p.role(p.ada, "Reviews", p.number(p.ada, "jonas@example.com"), `"reviews.manage"`, everyonesJob+everyonesManager)
	p.role(p.ada, "Too little", p.number(p.ada, "noa@example.com"), `"reviews.manage"`, everyonesJob)
	round := p.started()
	p.mails("2027-01-15T12:00:00Z")
	equal(t, "before 9", p.mails("2027-01-16T08:59:00Z"), "")
	equal(t, "the morning after", p.mails("2027-01-16T09:00:00Z"), "ada reviewsLate, jonas reviewsLate")
	equal(t, "once", p.mails("2027-01-17T09:00:00Z"), "")
	for _, c := range []struct {
		c       *client
		id, doc string
	}{{p.meiC, p.mei, "self"}, {p.rosa, p.mei, "manager"}, {p.benC, p.ben, "self"}, {p.lena, p.ben, "manager"}} {
		finishes(c.c, paperPath(round, c.id, c.doc))
	}
	p.mails("2027-01-20T12:00:00Z")
	equal(t, "nothing is missing", p.mails("2027-01-30T12:00:00Z"), "")
	p.decides(round, p.omar, "Omar", "add", "")
	equal(t, "somebody new isn't news for who added them", p.mails("2027-02-01T12:00:00Z"), "omar reviewToWrite, rosa reviewDue")
}

func TestReviewMessagesOpen(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started(p.omar)
	finishes(p.meiC, paperPath(round, p.mei, "self"))
	equal(t, "one side", p.mails("2026-06-20T12:00:00Z"), "")
	finishes(p.rosa, paperPath(round, p.mei, "manager"))
	finishes(p.omarC, paperPath(round, p.omar, "self"))
	finishes(p.rosa, paperPath(round, p.omar, "manager"))
	before := p.read
	equal(t, "both sides, and Rosa for two people", p.mails("2026-06-21T12:00:00Z"), "mei reviewOpen, omar reviewOpen, rosa reviewOpen, rosa reviewOpen")
	links := []string{}
	for _, m := range p.smtp.Messages()[before:] {
		_, _, page := mailtest.Read(t, m.Data)
		for _, id := range []string{p.mei, p.omar} {
			if strings.Contains(page, `"https://hr.example.com`+strings.TrimPrefix(bothPath(round, id), "/api/serenehr/1")+`"`) {
				links = append(links, strings.TrimSuffix(m.To, "@example.com")+" "+map[string]string{p.mei: "Mei", p.omar: "Omar"}[id])
			}
		}
	}
	slices.Sort(links)
	equal(t, "links", strings.Join(links, ", "), "mei Mei, omar Omar, rosa Mei, rosa Omar")
	finishes(p.lena, paperPath(round, p.ben, "manager"))
	p.decides(round, p.ben, "Ben", "managerOnly", "")
	equal(t, "only the manager's", p.mails("2026-06-22T12:00:00Z"), "ben reviewOpen")

	next := p.workshop("Next")
	goes(p.ada, next, "start")
	p.mails("2026-06-23T12:00:00Z")
	finishes(p.meiC, paperPath(next, p.mei, "self"))
	goes(p.ada, next, "end")
	equal(t, "ended with a self-review", p.mails("2026-06-24T12:00:00Z"), "rosa reviewOpen")
}

func TestReviewMessagesPrivacy(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started()
	p.mails("2027-01-15T12:00:00Z")
	p.mails("2027-01-16T12:00:00Z")
	finishes(p.meiC, paperPath(round, p.mei, "self"))
	finishes(p.rosa, paperPath(round, p.mei, "manager"))
	p.mails("2027-01-17T12:00:00Z")
	kinds := map[string]bool{}
	check := func(what, text string) {
		t.Helper()
		for _, secret := range []string{"Tanaka", "Diaz", "Mei ", "Rosa ", "Workshop", "Written by", "2027-01-15"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s has %q:\n%s", what, secret, text)
			}
		}
	}
	for _, m := range p.smtp.Messages() {
		header, text, page := mailtest.Read(t, m.Data)
		check("an email", m.Data+header.Get("Subject")+text+page)
	}
	for _, c := range []*client{p.meiC, p.rosa, p.ada} {
		for _, one := range c.want(200, "GET", "/api/serenehr/1/notifications", "").at("results").([]any) {
			one := one.(map[string]any)
			kinds[one["kind"].(string)] = true
			delete(one, "dueAt")
			check("a message", asJSON(one))
		}
	}
	equal(t, "all four", len(kinds), 4)
}

func TestReviewMessagesTwoServers(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.workshop("Workshop")
	goes(p.ada, round, "start")
	both := func(at string) string {
		t.Helper()
		p.now.set(t, at)
		var wg sync.WaitGroup
		for range 4 {
			w := p.worker()
			wg.Go(func() {
				if _, err := w.ProcessOnce(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		return p.fresh()
	}
	equal(t, "the start", both("2026-06-15T12:00:00Z"), "ben reviewToWrite, lena reviewToWrite, mei reviewToWrite, rosa reviewToWrite")
	equal(t, "a reminder", both("2027-01-08T12:00:00Z"), "ben reviewDue, mei reviewDue")
	equal(t, "the next day", both("2027-01-09T12:00:00Z"), "")
}

func TestReviewMessagesWhileMailIsDown(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started()
	down := func(at string) {
		t.Helper()
		p.smtp.Answer("RCPT", "451 later")
		p.works(at)
		p.smtp.Answer("RCPT", "ok")
	}
	down("2027-01-08T09:00:00Z")
	finishes(p.meiC, paperPath(round, p.mei, "self"))
	equal(t, "done meanwhile", p.mails("2027-01-08T12:00:00Z"), "ben reviewDue")
	down("2027-01-13T22:00:00Z")
	p.off(p.ben, p.vacation, "approved", "2027-01-14", "2027-01-18", "1")
	equal(t, "leave began", p.mails("2027-01-14T10:00:00Z"), "")
	equal(t, "on leave when it is late", p.mails("2027-01-16T12:00:00Z"), "ada reviewsLate")
	down("2027-01-19T09:00:00Z")
	p.exec("UPDATE company_settings SET reminders = false")
	equal(t, "switched off", p.mails("2027-01-19T12:00:00Z"), "")
	p.exec("UPDATE company_settings SET reminders = true")
	p.decides(round, p.ben, "Ben", "moreTime", `,"selfDue":"2027-01-25"`)
	down("2027-01-19T23:00:00Z")
	p.decides(round, p.ben, "Ben", "moreTime", `,"selfDue":"2027-01-27"`)
	equal(t, "the day moved", p.mails("2027-01-20T08:00:00Z"), "")
	equal(t, "for the new day", p.mails("2027-01-20T09:00:00Z"), "ben reviewDue")
	down("2027-01-25T09:00:00Z")
	down("2027-01-26T08:00:00Z")
	equal(t, "a nearer one came", p.mails("2027-01-27T09:00:00Z"), "ben reviewDue, lena reviewDue, rosa reviewDue")
	down("2027-01-28T09:00:00Z")
	p.exec("UPDATE users SET administrator = false WHERE email = 'ada@example.com'")
	equal(t, "no longer an administrator", p.mails("2027-01-28T12:00:00Z"), "")
}

func TestReviewMessagesWithoutMail(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.workshop("Workshop")
	goes(p.ada, round, "start")
	p.sender = nil
	p.works("2026-06-16T12:00:00Z")
	p.works("2026-06-17T12:00:00Z")
	got := p.rosa.want(200, "GET", "/api/serenehr/1/notifications", "")
	equal(t, "in the app", fmt.Sprint(len(got.at("results").([]any)), got.at("results", 0, "kind"), got.at("results", 0, "link")), "1reviewToWrite/reviews")
}
