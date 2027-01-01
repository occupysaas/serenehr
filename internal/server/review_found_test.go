package server

import (
	"fmt"
	"strings"
	"testing"
)

// The tests here are for what the outside reviews of R3 found.

func TestReviewOtherAccount(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	self := paperPath(round, o.mei, "self")
	id := questionID(o.meiC, self, 0)
	equal(t, "whose it is", o.meiC.want(200, "GET", self, "").at("writer"), any(o.mei))
	as := func(who string) string { return `,"writer":"` + who + `"` }
	equal(t, "somebody else's words", conflict(o.meiC, "PATCH", self, savingAs(0, as(o.boss)+answers(answered(id, "Not mine")))), "account")
	equal(t, "an account without an employee", conflict(o.ada, "PATCH", self, savingAs(0, as(o.mei)+answers(answered(id, "x")))), "account")
	equal(t, "nothing is kept", o.text("SELECT count(*)::text FROM review_papers"), "0")
	o.meiC.want(200, "PATCH", self, savingAs(0, as(o.mei)+answers(answered(id, "Mine"))))
	fills(o.meiC, self)
	equal(t, "final", conflict(o.meiC, "POST", self+"/final", `{"version":2`+as(o.boss)+`}`), "account")
	o.meiC.want(200, "POST", self+"/final", `{"version":2`+as(o.mei)+`}`)
	equal(t, "taken back", conflict(o.meiC, "POST", self+"/take-back", `{"version":3`+as(o.boss)+`}`), "account")
}

func TestReviewOpensOnlyAsTold(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	self, manager := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager")
	fills(o.meiC, self)
	finishes(o.rosa, manager)
	equal(t, "the page said that it waits", conflict(o.meiC, "POST", self+"/final", `{"version":1,"opens":false}`), "opens")
	equal(t, "nothing happened", strings.HasPrefix(written(o.meiC, self), "begun true") && o.open(round, o.mei) == "no", true)
	equal(t, "the page said that it opens", o.meiC.want(200, "POST", self+"/final", `{"version":1,"opens":true}`).at("opened"), any(true))
	fills(o.benC, paperPath(round, o.ben, "self"))
	equal(t, "and it waits", o.benC.want(200, "POST", paperPath(round, o.ben, "self")+"/final", `{"version":1,"opens":false}`).at("opened"), any(false))
}

func TestReviewManagerComesBack(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	self, manager := paperPath(round, o.mei, "self"), paperPath(round, o.mei, "manager")
	fills(o.rosa, manager)
	o.moves(o.mei, "2026-06-18", `"reportsTo":"`+o.hr+`","department":"Workshop"`)
	o.decides(round, o.mei, "Mei", "give", "")
	finishes(o.meiC, self)
	equal(t, "who doesn't write anymore isn't told about the other side", o.rosa.want(200, "GET", manager, "").at("otherFinal"), nil)
	equal(t, "who writes is", o.lena.want(200, "GET", manager, "").at("otherFinal"), any(true))
	o.moves(o.mei, "2026-06-19", `"reportsTo":"`+o.boss+`","department":"Workshop"`)
	equal(t, "what was begun is final without another word", o.rosa.want(200, "POST", manager+"/final", atVersion(o.rosa, manager)).at("opened"), any(true))
	equal(t, "open", o.open(round, o.mei), "Rosa")
	equal(t, "both texts", o.meiC.want(200, "GET", strings.TrimSuffix(manager, "/manager"), "").at("manager", "writer"), any("Rosa Diaz"))
}

func TestReviewSharedGoals(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.exec("INSERT INTO goals (employee_id, title, due, percent) SELECT $1::text::bigint, x, '2026-09-01', 10 FROM unnest(ARRAY['Shared', 'Not shared']) x", o.mei)
	o.exec("INSERT INTO goal_shares (goal_id, employee_id, shared_with) SELECT id, employee_id, $1::text::bigint FROM goals WHERE title = 'Shared'", o.omar)
	o.decides(round, o.mei, "Mei", "choose", by(o.omar))
	got := o.omarC.want(200, "GET", paperPath(round, o.mei, "manager"), "").at("goals").([]any)
	equal(t, "only the shared one", fmt.Sprint(len(got), got[0].(map[string]any)["title"]), "1Shared")
}

func TestReviewEndTellsWhatOpens(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	round := o.workshop("Workshop")
	goes(o.ada, round, "start")
	o.now.set(t, "2026-06-20T12:00:00Z")
	counts := func() string {
		t.Helper()
		got := o.ada.want(200, "GET", round, "")
		return fmt.Sprint(got.at("unfinished"), " ", got.at("opens"))
	}
	equal(t, "nothing is final", counts(), "2 0")
	finishes(o.meiC, paperPath(round, o.mei, "self"))
	equal(t, "one is", counts(), "2 1")
	o.exec("INSERT INTO status_rows (employee_id, starts, status_id) SELECT $1::text::bigint, '2026-06-19', id FROM list_options WHERE list = 'employmentHistoryStatus' AND ends LIMIT 1", o.mei)
	equal(t, "and then left", counts(), "1 1")
	finishes(o.benC, paperPath(round, o.ben, "self"))
	finishes(o.lena, paperPath(round, o.ben, "manager"))
	equal(t, "what is open already doesn't count", counts(), "0 1")
	goes(o.ada, round, "end")
	equal(t, "it opened", o.open(round, o.mei), "Rosa")
	equal(t, "after the end", counts(), "0 0")
}

func TestReviewMessagesForSeveralDates(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.started(p.omar)
	down := func(at string) {
		t.Helper()
		p.smtp.Answer("RCPT", "451 later")
		p.works(at)
		p.smtp.Answer("RCPT", "ok")
	}
	for c, id := range map[*client]string{p.meiC: p.mei, p.benC: p.ben, p.omarC: p.omar} {
		finishes(c, paperPath(round, id, "self"))
	}
	finishes(p.lena, paperPath(round, p.ben, "manager"))
	p.decides(round, p.omar, "Omar", "moreTime", `,"managerDue":"2027-02-02"`)
	p.off(p.boss, p.vacation, "approved", "2027-01-18", "2027-02-04", "1")
	p.mails("2027-01-30T12:00:00Z")
	p.mails("2027-02-04T12:00:00Z")
	down("2027-02-05T09:00:00Z")
	finishes(p.rosa, paperPath(round, p.mei, "manager"))
	p.exec("DELETE FROM notification_deliveries WHERE kind = 'reviewOpen'")
	p.works("2027-02-05T12:00:00Z")
	equal(t, "the later date is still open", p.mails("2027-02-05T12:01:00Z"), "rosa reviewDue")
	equal(t, "once", p.mails("2027-02-06T12:00:00Z"), "")
}

func TestReviewMessagesLateForSeveralDates(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		name, first, done, then string
		want                    int
	}{
		{"one message for both, and the first is done", "2027-01-18T09:00:00Z", "mei", "2027-01-18T12:00:00Z", 1},
		{"one message for both, and both are done", "2027-01-18T09:00:00Z", "both", "2027-01-18T12:00:00Z", 0},
		{"a message for each, and the first is done", "2027-01-16T09:00:00Z", "mei", "2027-01-18T09:00:00Z", 1},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			p := newPost(t)
			round := p.started()
			p.decides(round, p.ben, "Ben", "moreTime", `,"selfDue":"2027-01-17"`)
			p.smtp.Answer("RCPT", "451 later")
			p.works(one.first)
			p.smtp.Answer("RCPT", "ok")
			finishes(p.meiC, paperPath(round, p.mei, "self"))
			if one.done == "both" {
				finishes(p.benC, paperPath(round, p.ben, "self"))
			}
			p.works(one.then)
			equal(t, "how many", strings.Count(p.mails(one.then), "ada reviewsLate"), one.want)
		})
	}
}

func TestReviewMessagesInAppAgain(t *testing.T) {
	t.Parallel()
	p := newPost(t)
	round := p.workshop("Workshop")
	goes(p.ada, round, "start")
	p.sender = nil
	p.exec("CREATE FUNCTION fails() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'the disk is full'; END $$")
	p.exec("CREATE TRIGGER fails BEFORE INSERT ON notifications FOR EACH ROW EXECUTE FUNCTION fails()")
	p.now.set(t, "2026-06-16T12:00:00Z")
	_, _ = p.worker().ProcessOnce(t.Context())
	p.exec("DROP TRIGGER fails ON notifications")
	p.works("2026-06-16T13:00:00Z")
	p.works("2026-06-16T14:00:00Z")
	got := p.rosa.want(200, "GET", "/api/serenehr/1/notifications", "")
	equal(t, "once, later", len(got.at("results").([]any)), 1)
}
