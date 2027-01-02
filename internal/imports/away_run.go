package imports

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
	"github.com/occupysaas/serenehr/internal/timeoff"
)

// AwayResult is what an import of time off and holidays does, or would do.
type AwayResult struct {
	Made []AwayMade `json:"made"`
	// People are those for whom something changes, or is left out.
	People   []AwayChange    `json:"people"`
	Holidays []HolidayChange `json:"holidays"`
	// Same is how many people stay as they are.
	Same int `json:"same"`
	// Linked says that it notes which of BambooHR's things ours are, also if nobody changes.
	Linked bool `json:"linked"`
	// Erased is what was deleted here and doesn't come back.
	Erased Erased `json:"erased"`
	Digest string `json:"digest"`
}

// AwayMade is something that it adds. What is type, policy or keep.
type AwayMade struct {
	What   string `json:"what"`
	Source string `json:"source"`
	Name   string `json:"name"`
}

// AwayChange is what happens to the time off of somebody.
type AwayChange struct {
	Source     string           `json:"source"`
	Name       string           `json:"name"`
	Categories []CategoryChange `json:"categories"`
	Requests   []RequestChange  `json:"requests"`
}

// CategoryChange is what happens to a category of somebody. Without a type it is about all.
type CategoryChange struct {
	Type   string `json:"type"`
	Units  string `json:"units"`
	Policy string `json:"policy"`
	// Given says that the policy is new for them, and Kept that they have another one already.
	Given bool `json:"given"`
	Kept  bool `json:"kept"`
	// Before, Added and After are about the balance. They are empty if it stays.
	Before string `json:"before"`
	Added  string `json:"added"`
	After  string `json:"after"`
	// Next is the first time that will be credited, with a policy that is given.
	Next *Credit `json:"next"`
	// Problem is noBalance, otherKind, canceledHere or "".
	Problem string `json:"problem"`
}

// Credit is time that is earned on a day.
type Credit struct {
	Date   string `json:"date"`
	Amount string `json:"amount"`
}

// RequestChange is what happens to a request. State is BambooHR's.
type RequestChange struct {
	Type  string `json:"type"`
	Start string `json:"start"`
	End   string `json:"end"`
	State string `json:"state"`
	// What is added, changed or leftOut, with the reason in Problem: waiting, noPolicy,
	// canceledHere, units, otherCategory, or taken on Day.
	What    string `json:"what"`
	Problem string `json:"problem"`
	Day     string `json:"day"`
}

// HolidayChange is what happens to a holiday. Problem is a field that can't be, such as audience.
type HolidayChange struct {
	Name    string `json:"name"`
	Date    string `json:"date"`
	What    string `json:"what"`
	Problem string `json:"problem"`
}

// awayRun is an import of time off and holidays at work.
type awayRun struct {
	*Service
	v  *access.Viewer
	tx pgx.Tx
	s  *AwaySnapshot
	// c has our ids in place of what is made, and asked is what the person sent.
	c, asked AwayChoices
	keep     bool
	ids      *ids
	here     *them
	erased   *erasedSources
	ours     AwayOurs
	// kinds are the categories there.
	kinds  []AwayType
	opened access.Opened
	result AwayResult
	// changed and leftOut count people for the list of imports.
	changed, leftOut int
}

func (s *Service) previewAway(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.doAway(w, r, v, false)
}

func (s *Service) createAway(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.doAway(w, r, v, true)
}

func (s *Service) doAway(w http.ResponseWriter, r *http.Request, v *access.Viewer, keep bool) error {
	if err := may(v); err != nil {
		return err
	}
	snapshot, choices, err := readAway(w, r)
	if err != nil {
		return err
	}
	if choices == nil {
		return httpapi.Invalid(map[string]string{"choices": "It is missing."})
	}
	if err := mayAway(v, snapshot); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), longest)
	defer cancel()
	a := &awayRun{Service: s, v: v, s: snapshot, c: *choices, asked: *choices, keep: keep, result: AwayResult{Made: []AwayMade{}, People: []AwayChange{}, Holidays: []HolidayChange{}}}
	err = a.run(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil {
		return httpapi.Fail(http.StatusServiceUnavailable, "This import takes too long. Try again when fewer people are working.")
	}
	return respond(w, &a.result, err)
}

var errDay = &httpapi.Error{Status: http.StatusConflict, Message: "The balances are of another day. Read them again.", Fields: map[string]string{"reason": "day"}}

// today says whether the balances are of today. Something may have been credited since.
func (a *awayRun) today() error {
	if a.s.Read.TimeOff && a.s.Day != a.TimeOff.Company.Today() {
		return errDay
	}
	return nil
}

func (a *awayRun) run(ctx context.Context) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	a.tx = tx
	var free bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext('serenehr.import'))").Scan(&free); err != nil {
		return err
	}
	if !free {
		return httpapi.Fail(http.StatusConflict, "Another import is running.")
	}
	if err := a.today(); err != nil {
		return err
	}
	if a.ids, err = loadIDs(ctx, tx, a.s.Site); err != nil {
		return err
	}
	if a.here, err = loadThem(ctx, tx, a.v, a.ids); err != nil {
		return err
	}
	if a.erased, err = loadErased(ctx, tx, a.s.Site); err != nil {
		return err
	}
	a.result.Erased.People = a.s.leaveOut(a.erased)
	maps.DeleteFunc(a.here.ids, func(source string, _ int64) bool { return a.erased.whole(source) })
	if len(a.here.ids) == 0 {
		return errNobody
	}
	if a.ours, err = awayOurs(ctx, tx, a.v); err != nil {
		return err
	}
	a.kinds = a.s.kinds()
	report := awayReport(a.s, a.ids, a.here, a.ours)
	if report.Gaps && !a.c.Gaps {
		return httpapi.Invalid(map[string]string{"gaps": "Something is missing. It must be true to import nevertheless."})
	}
	a.reuse(report)
	if err := a.check(report); err != nil {
		return err
	}
	if err := a.make(ctx, report); err != nil {
		return err
	}
	if a.s.Read.TimeOff {
		if err := a.people(ctx); err != nil {
			return err
		}
	}
	if a.s.Read.Holidays && a.c.Holidays {
		if err := a.holidays(ctx); err != nil {
			return err
		}
	}
	a.result.Linked = a.ids.changed()
	if a.result.Digest, err = a.digest(); err != nil {
		return err
	}
	// Midnight can have passed while it worked.
	if err := a.today(); err != nil {
		return err
	}
	stale := false
	if a.keep {
		if stale, err = a.erased.stale(ctx, tx); err != nil {
			return err
		}
	}
	// Without the entries about what was opened there must be no answer.
	if !a.keep || stale || a.c.Seen != a.result.Digest {
		if err := tx.Rollback(ctx); err != nil {
			return err
		}
		if err := a.opened.Save(ctx, a.DB, a.v); err != nil {
			return err
		}
		if a.keep {
			return errChanged
		}
		return nil
	}
	if err := a.ids.save(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO imports (user_id, added, changed, same, left_out, columns, source) VALUES ($1, 0, $2, $3, $4, '{}', 'timeOff')",
		a.v.User.ID, a.changed, a.result.Same, a.leftOut); err != nil {
		return err
	}
	if err := a.opened.Save(ctx, tx, a.v); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// digest tells one result from another. What was read and chosen is in it, because not all that
// is written can be seen in the result.
func (a *awayRun) digest() (string, error) {
	// Ids of what is made differ from run to run, so they aren't in it.
	c := a.asked
	c.Seen = ""
	text, err := json.Marshal([]any{a.result.Made, a.result.People, a.result.Holidays, a.result.Same, a.result.Linked, a.result.Erased, c, a.s})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:]), nil
}

// limited says whether a policy of this kind has a balance.
func limited(kind string) bool { return kind != discretionary }

// reuse puts what an earlier import made in place of what is new again, as for people.
func (a *awayRun) reuse(r *AwayReport) {
	a.c.Types, a.c.Policies = maps.Clone(a.c.Types), maps.Clone(a.c.Policies)
	taken := map[string]bool{}
	for _, to := range a.c.Types {
		taken[to] = true
	}
	for _, t := range r.Types {
		was := a.ours.kind(a.ids.find("timeOffType", t.ID))
		if a.c.Types[t.ID] == makeNew && was != nil && was.Units == t.Units && !taken[was.ID] {
			a.c.Types[t.ID], taken[was.ID] = was.ID, true
		}
	}
	for _, p := range r.Policies {
		c := a.c.Policies[p.ID]
		was := a.ours.policy(a.ids.find("timeOffPolicy", p.ID))
		if was != nil && was.Type == a.c.Types[p.Type] && was.Kind != accruing && (c.To == makeNew || c.To == keepOnly) && limited(was.Kind) == limited(p.Kind) {
			c.To = was.ID
			a.c.Policies[p.ID] = c
		}
	}
}

// check looks at the choices. Each category and policy needs an answer, or it would be missing
// without a word.
func (a *awayRun) check(r *AwayReport) error {
	wrong := map[string]string{}
	adds := false
	taken := map[string]bool{}
	for _, t := range r.Types {
		to, answered := a.c.Types[t.ID]
		switch ours := a.ours.kind(to); {
		case !answered:
			wrong["types"] = "Each category needs an answer."
		case to == "":
		case to == makeNew:
			adds = true
		case ours == nil || ours.Units != t.Units:
			wrong["types"] = "Each category needs one of SereneHR with the same units."
		case taken[to]:
			wrong["types"] = "No two categories can have the same one."
		default:
			taken[to] = true
		}
	}
	at, _ := time.Parse(time.DateOnly, a.s.Day)
	for _, p := range r.Policies {
		kind := a.c.Types[p.Type]
		if kind == "" {
			continue
		}
		c := a.c.Policies[p.ID]
		switch ours := a.ours.policy(c.To); {
		case c.To == "":
			wrong["policies"] = "Each policy needs an answer."
		case c.To == makeNew && p.Kind != accruing, c.To == keepOnly && p.Kind == accruing:
			adds = true
		case ours == nil || ours.Type != kind || limited(ours.Kind) != limited(p.Kind):
			wrong["policies"] = "Each policy needs one of the same category. Either both have a limit or neither."
		case ours.Kind == accruing && (!fields.ValidDate(c.Earning) || c.Earning < at.AddDate(-1, 0, 0).Format(time.DateOnly) || c.Earning > at.AddDate(1, 0, 0).Format(time.DateOnly)):
			wrong["earning"] = "It must be a day within a year of the balances."
		}
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	if adds && !a.ours.CanAdd {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to add categories and policies of time off.")
	}
	return nil
}

// unused is a name that nothing has yet, in any case.
func unused(name string, has func(string) bool) string {
	for i, try := 2, name; ; i++ {
		if !has(try) {
			return try
		}
		end := fmt.Sprintf(" (%d)", i)
		if short := []rune(name); len(short)+len(end) > 100 {
			try = string(short[:100-len(end)]) + end
		} else {
			try = name + end
		}
	}
}

// make adds what is new, and notes what everything became.
func (a *awayRun) make(ctx context.Context, r *AwayReport) error {
	names := map[string]string{}
	for _, t := range r.Types {
		names[t.ID] = t.Name
		to := a.c.Types[t.ID]
		if to == "" {
			continue
		}
		if to == makeNew {
			name := unused(labelled(t.Name), func(name string) bool {
				return slices.ContainsFunc(a.ours.Types, func(o OurAwayType) bool { return strings.EqualFold(o.Name, name) })
			})
			id, err := a.TimeOff.AddType(ctx, a.tx, name, t.Units, t.Deleted)
			if err != nil {
				return err
			}
			to = itoa(id)
			a.ours.Types = append(a.ours.Types, OurAwayType{to, name, t.Units, t.Deleted})
			a.result.Made = append(a.result.Made, AwayMade{"type", t.ID, name})
		}
		a.c.Types[t.ID] = to
		a.ids.note("timeOffType", t.ID, to, 0)
	}
	for _, p := range r.Policies {
		kind := a.c.Types[p.Type]
		if kind == "" {
			continue
		}
		c := a.c.Policies[p.ID]
		if c.To == makeNew || c.To == keepOnly {
			name := unused(labelled(p.Name, names[p.Type]), func(name string) bool {
				return slices.ContainsFunc(a.ours.Policies, func(o OurAwayPolicy) bool { return o.Type == kind && strings.EqualFold(o.Name, name) })
			})
			what, word := "policy", p.Kind
			if c.To == keepOnly {
				what, word = keepOnly, "manual"
			}
			of, _ := strconv.ParseInt(kind, 10, 64)
			id, err := a.TimeOff.AddPolicy(ctx, a.tx, of, name, word)
			if err != nil {
				return err
			}
			c.To = itoa(id)
			a.ours.Policies = append(a.ours.Policies, OurAwayPolicy{c.To, kind, name, word})
			a.result.Made = append(a.result.Made, AwayMade{what, p.ID, name})
		}
		a.c.Policies[p.ID] = c
		a.ids.note("timeOffPolicy", p.ID, c.To, 0)
	}
	return nil
}

// people goes through everybody in the order of our ids, so that no two imports and no other
// work wait for each other in a circle.
func (a *awayRun) people(ctx context.Context) error {
	read, requests := map[string]*AwayPerson{}, map[string][]*bamboohr.AwayRequest{}
	for i := range a.s.People {
		read[a.s.People[i].ID] = &a.s.People[i]
	}
	for i := range a.s.Requests {
		q := &a.s.Requests[i]
		requests[q.Person] = append(requests[q.Person], q)
	}
	known := map[int64][]string{}
	for what, n := range a.ids.all {
		if what.kind == "request" {
			id, _, _ := strings.Cut(n.ours, "/")
			known[n.employee] = append(known[n.employee], id)
		}
	}
	sources := slices.SortedFunc(maps.Keys(a.here.ids), func(x, y string) int { return cmp.Compare(a.here.ids[x], a.here.ids[y]) })
	grown := 25
	for i, source := range sources {
		if i == grown {
			grown *= 4
			if err := a.TimeOff.Grown(ctx, a.tx); err != nil {
				return err
			}
		}
		id := a.here.ids[source]
		if a.erased.kinds(source)[guard.TimeOff] {
			if read[source] != nil || len(requests[source]) > 0 {
				a.result.Erased.Parts++
			}
			continue
		}
		one := awayOne{awayRun: a, id: id, person: read[source], known: known[id], touched: map[int64]bool{}, change: AwayChange{source, a.here.names[id], []CategoryChange{}, []RequestChange{}}}
		if err := one.bring(ctx, requests[source]); err != nil {
			return fmt.Errorf("time off of %d: %w", id, err)
		}
		changes := slices.ContainsFunc(one.change.Requests, func(q RequestChange) bool { return q.What != leftOut }) ||
			slices.ContainsFunc(one.change.Categories, func(c CategoryChange) bool { return c.Given || c.Added != "" })
		if len(one.change.Categories)+len(one.change.Requests) > 0 {
			a.opened.Add(a.v, id, fields.TimeOff)
			a.result.People = append(a.result.People, one.change)
		}
		switch {
		case changes:
			a.changed++
		case slices.ContainsFunc(one.change.Categories, func(c CategoryChange) bool { return c.Problem != "" }) || len(one.change.Requests) > 0:
			a.leftOut++
		default:
			a.result.Same++
		}
	}
	return nil
}

// awayOne is somebody whose time off is imported.
type awayOne struct {
	*awayRun
	id     int64
	person *AwayPerson // nil if nothing was read
	// known are our ids of the requests that came before.
	known  []string
	change AwayChange
	// by has what happens to each category, by BambooHR's id.
	by map[string]*category
	// touched are our categories whose requests changed.
	touched map[int64]bool
}

// category is one of somebody.
type category struct {
	id     int64
	units  string
	policy *bamboohr.AwayPolicy // there, or nil
	before timeoff.Amount
	// out says that it stays as it is here, with its requests.
	out bool
	// back says that a request was canceled only here, so that the balance isn't matched.
	back   bool
	change CategoryChange
}

// matched says whether the balance becomes the one there.
func (c *category) matched() bool {
	return !c.out && !c.back && c.policy != nil && limited(c.policy.Kind)
}

// covered is the last day whose absences the balance from there has already, or "".
func (one *awayOne) covered(c *category) string {
	if c.back && c.policy != nil && limited(c.policy.Kind) {
		return ""
	}
	return one.s.Day
}

func (one *awayOne) bring(ctx context.Context, requests []*bamboohr.AwayRequest) error {
	if one.person == nil || one.person.Hidden {
		one.change.Categories = append(one.change.Categories, CategoryChange{Problem: "noBalance"})
		return nil
	}
	if err := one.TimeOff.Lock(ctx, one.tx, one.id); err != nil {
		return err
	}
	if err := one.policies(ctx); err != nil {
		return err
	}
	if err := one.requests(ctx, requests); err != nil {
		return err
	}
	for _, c := range one.by {
		if c.matched() {
			delete(one.touched, c.id) // Match does it.
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(one.touched)) {
		if err := one.TimeOff.SettleAfter(ctx, one.tx, one.id, kind); err != nil {
			return err
		}
	}
	for _, t := range one.kinds {
		c := one.by[t.ID]
		if c == nil {
			continue
		}
		if c.matched() {
			theirs, _ := timeoff.ParseAmount(one.person.balance(t.ID).Amount)
			// What its requests changed here belongs to the difference.
			added, err := one.TimeOff.Match(ctx, one.tx, one.id, c.id, theirs, one.v.User.ID)
			if err != nil {
				return err
			}
			if added != 0 || c.before != theirs {
				c.change.Before, c.change.Added, c.change.After = c.before.String(), (theirs - c.before).String(), theirs.String()
			}
		}
		if c.change.Given {
			next, err := one.TimeOff.Next(ctx, one.tx, one.id, c.id, one.c.Policies[c.policy.ID].Earning)
			if err != nil {
				return err
			}
			if next != nil {
				c.change.Next = &Credit{next.Day, next.Amount.String()}
			}
		}
		if c.change.Given || c.change.Kept || c.change.Added != "" || c.change.Problem != "" {
			one.change.Categories = append(one.change.Categories, c.change)
		}
	}
	return nil
}

// policies gives somebody the policies that were chosen, and finds out what can't be.
func (one *awayOne) policies(ctx context.Context) error {
	given, err := one.TimeOff.Given(ctx, one.tx, one.id)
	if err != nil {
		return err
	}
	has := one.s.has(one.person)
	one.by = map[string]*category{}
	for _, t := range one.kinds {
		ours := one.ours.kind(one.c.Types[t.ID])
		if ours == nil {
			continue
		}
		c := &category{units: t.Units, change: CategoryChange{Type: ours.Name, Units: ours.Units}}
		c.id, _ = strconv.ParseInt(ours.ID, 10, 64)
		one.by[t.ID] = c
		at := slices.IndexFunc(has, func(p bamboohr.AwayPolicy) bool { return p.Type == t.ID })
		if at < 0 {
			continue
		}
		c.policy = &has[at]
		balance := one.person.balance(t.ID)
		if limited(c.policy.Kind) && (balance == nil || balance.Units != t.Units) {
			c.out, c.change.Problem = true, "noBalance"
			continue
		}
		choice := one.c.Policies[c.policy.ID]
		if now, had := given[c.id]; had {
			mine := one.ours.policy(itoa(now))
			if mine == nil {
				return errors.New("a policy that somebody has isn't in the list")
			}
			c.change.Policy, c.change.Kept = mine.Name, mine.ID != choice.To
			if limited(mine.Kind) != limited(c.policy.Kind) {
				c.out, c.change.Problem = true, "otherKind"
				continue
			}
			if c.before, err = one.TimeOff.Has(ctx, one.tx, one.id, c.id); err != nil {
				return err
			}
			continue
		}
		mine := one.ours.policy(choice.To)
		if c.before, err = one.TimeOff.Has(ctx, one.tx, one.id, c.id); err != nil {
			return err
		}
		to, _ := strconv.ParseInt(mine.ID, 10, 64)
		if err := one.TimeOff.GiveFrom(ctx, one.tx, one.id, to, choice.Earning); err != nil {
			return err
		}
		c.change.Policy, c.change.Given = mine.Name, true
	}
	return nil
}

// like is what makes two requests the same.
func like(kind int64, state string, days []timeoff.Cost) string {
	text := itoa(kind) + " " + state
	for _, day := range days {
		text += " " + day.Day + " " + day.Amount.String()
	}
	return text
}

// theirs is a request there, and ours the one here that it is, or nil.
type pair struct {
	theirs *bamboohr.AwayRequest
	ours   *timeoff.Request
	c      *category
	b      timeoff.Brought
	// was is the state that it had there when it was noted.
	was  string
	rank int
}

const approvedThere = "approved"

// requests brings those of somebody. What gives time back comes first.
func (one *awayOne) requests(ctx context.Context, requests []*bamboohr.AwayRequest) error {
	here, err := one.TimeOff.RequestsOf(ctx, one.tx, one.id)
	if err != nil {
		return err
	}
	byID, linked := map[string]*timeoff.Request{}, map[int64]bool{}
	for _, q := range here {
		byID[itoa(q.ID)] = q
	}
	for _, id := range one.known {
		if byID[id] != nil {
			linked[byID[id].ID] = true
		}
	}
	alike := map[string][]*timeoff.Request{}
	for _, q := range here {
		if !linked[q.ID] {
			key := like(q.Type, q.State, q.Days)
			alike[key] = append(alike[key], q)
		}
	}
	var all []*pair
	count := map[string]int{}
	for _, q := range requests {
		c := one.by[q.Type]
		if c == nil || c.out {
			continue
		}
		p := &pair{theirs: q, c: c, b: timeoff.Brought{Employee: one.id, Type: c.id, State: q.State, Start: q.Start, End: q.End, Created: q.Created, Note: q.Note, Answer: q.Answer, NoBalance: c.policy == nil || !limited(c.policy.Kind)}}
		for _, day := range q.Days {
			amount, _ := timeoff.ParseAmount(day.Amount)
			if amount > 0 {
				p.b.Days = append(p.b.Days, timeoff.Cost{Day: day.Day, Amount: amount})
			}
		}
		id, was, _ := strings.Cut(one.ids.find("request", q.ID), "/")
		p.ours, p.was = byID[id], was
		if p.ours == nil {
			p.rank = 2
			count[like(c.id, q.State, p.b.Days)]++
		} else if q.State == approvedThere && p.was == approvedThere && p.ours.State != approvedThere {
			c.back, c.change.Problem = true, "canceledHere"
		}
		if q.State == approvedThere {
			p.rank++
		}
		all = append(all, p)
	}
	slices.SortStableFunc(all, func(x, y *pair) int {
		return cmp.Or(cmp.Compare(x.rank, y.rank), cmp.Compare(x.theirs.Start, y.theirs.Start), cmp.Compare(len(x.theirs.ID), len(y.theirs.ID)), cmp.Compare(x.theirs.ID, y.theirs.ID))
	})
	for _, p := range all {
		if p.ours != nil {
			continue
		}
		key := like(p.c.id, p.b.State, p.b.Days)
		if same := alike[key]; count[key] == 1 && len(same) == 1 && len(p.b.Days) > 0 {
			p.ours, p.was = same[0], p.b.State
		}
	}
	for _, p := range all {
		if err := one.request(ctx, p); err != nil {
			return err
		}
	}
	slices.SortStableFunc(one.change.Requests, func(x, y RequestChange) int { return cmp.Compare(x.Start, y.Start) })
	return nil
}

// matches says whether the balance of a category of ours becomes the one there, so that a request
// can leave it.
func (one *awayOne) matches(kind int64) bool {
	for _, c := range one.by {
		if c.id == kind {
			return !c.out && !c.back
		}
	}
	return false
}

func (one *awayOne) request(ctx context.Context, p *pair) error {
	q, c := p.theirs, p.c
	tell := func(what, problem, day string) {
		one.change.Requests = append(one.change.Requests, RequestChange{c.change.Type, q.Start, q.End, q.State, what, problem, day})
	}
	id := int64(0)
	if p.ours != nil {
		id = p.ours.ID
	}
	switch {
	case q.State == "requested":
		tell(leftOut, "waiting", "")
		return nil
	case q.Units != c.units:
		tell(leftOut, "units", "")
		return nil
	case q.State == approvedThere && p.was == approvedThere && p.ours != nil && p.ours.State != approvedThere:
		tell(leftOut, "canceledHere", "")
		return nil
	case q.State == approvedThere && c.policy == nil && q.End > one.s.Day && (id == 0 || p.ours.State != approvedThere):
		tell(leftOut, "noPolicy", "")
		return nil
	case id != 0 && p.ours.Type != c.id && (c.back || !one.matches(p.ours.Type)):
		tell(leftOut, "otherCategory", "")
		return nil
	case id != 0 && p.ours.Same(&p.b):
		one.ids.note("request", q.ID, itoa(id)+"/"+q.State, one.id)
		return nil
	}
	if q.State == approvedThere {
		day, err := one.TimeOff.Taken(ctx, one.tx, &p.b, id, one.s.Day)
		if err != nil {
			return err
		}
		if day != "" {
			tell(leftOut, "taken", day)
			return nil
		}
	}
	if id == 0 {
		var err error
		if id, err = one.TimeOff.Bring(ctx, one.tx, &p.b, one.covered(c), one.v.User.ID); err != nil {
			return err
		}
		one.touched[c.id] = true
		tell(added, "", "")
	} else {
		did, err := one.TimeOff.Rebring(ctx, one.tx, id, &p.b, one.covered(c), one.v.User.ID)
		if err != nil {
			return err
		}
		if did {
			one.touched[c.id], one.touched[p.ours.Type] = true, true
			tell(changed, "", "")
		}
	}
	one.ids.note("request", q.ID, itoa(id)+"/"+q.State, one.id)
	return nil
}

// holidayLists are those whose choices a holiday can be for.
const holidayLists = "'{jobTitle,department,division,location,employmentHistoryStatus}'"

// holidays brings those of the company.
func (a *awayRun) holidays(ctx context.Context) error {
	// BambooHR's id of a choice is the same in each of its lists, so the list doesn't matter.
	choices, statuses := map[string]map[int64]bool{}, map[string]map[int64]bool{}
	lists := map[string]string{}
	rows, err := a.tx.Query(ctx, "SELECT id::text, list FROM list_options WHERE list = ANY ("+holidayLists+")")
	if err != nil {
		return err
	}
	var option, list string
	if _, err := pgx.ForEachRow(rows, []any{&option, &list}, func() error {
		lists[option] = list
		return nil
	}); err != nil {
		return err
	}
	for what, n := range a.ids.all {
		if what.kind != "choice" || lists[n.ours] == "" {
			continue
		}
		source := what.source[strings.LastIndex(what.source, "/")+1:]
		id, _ := strconv.ParseInt(n.ours, 10, 64)
		for _, into := range []map[string]map[int64]bool{choices, statuses} {
			if into[source] == nil {
				into[source] = map[int64]bool{}
			}
		}
		choices[source][id] = true
		if lists[n.ours] == "employmentHistoryStatus" {
			statuses[source][id] = true
		}
	}
	only := func(found map[int64]bool) (int64, bool) {
		for id := range found {
			return id, len(found) == 1
		}
		return 0, false
	}
	byID, byName := map[string]int64{}, map[string]int64{}
	rows, err = a.tx.Query(ctx, "SELECT id, lower(name) || ' ' || starts FROM holidays WHERE deleted_at IS NULL ORDER BY id DESC")
	if err != nil {
		return err
	}
	var id int64
	var name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		byID[itoa(id)], byName[name] = id, id
		return nil
	}); err != nil {
		return err
	}
	linked := map[int64]bool{}
	for what, n := range a.ids.all {
		if what.kind == "holiday" {
			linked[byID[n.ours]] = true
		}
	}
	for _, from := range a.s.Holidays {
		tell := func(what, problem string) {
			a.result.Holidays = append(a.result.Holidays, HolidayChange{from.Name, from.Start, what, problem})
		}
		h := &calendar.Holiday{Name: from.Name, Start: from.Start, End: from.End, Public: from.Public, Countries: slices.Clone(from.Countries), Audience: calendar.Audience{Mode: from.Audience.Mode}}
		missing := false
		find := func(sources []string, one func(string) (int64, bool)) []int64 {
			all := []int64{}
			for _, source := range sources {
				id, ok := one(source)
				missing = missing || !ok
				all = append(all, id)
			}
			slices.Sort(all)
			return slices.Compact(all)
		}
		somebody := func(source string) (int64, bool) { id, ok := a.here.ids[source]; return id, ok }
		h.Audience.Lists = find(from.Audience.Lists, func(source string) (int64, bool) { return only(choices[source]) })
		h.Audience.Specific, h.Audience.Additional, h.Audience.Exempt = find(from.Audience.Specific, somebody), find(from.Audience.Additional, somebody), find(from.Audience.Exempt, somebody)
		if missing {
			tell(leftOut, "audience")
			continue
		}
		if p := from.Pay; p != nil {
			h.Pay = &calendar.Pay{Mode: p.Mode, Hours: p.Hours, Multiplier: p.Multiplier, ByStatus: []calendar.StatusHours{}}
			for _, s := range p.Statuses {
				id, ok := only(statuses[s.Status])
				missing = missing || !ok
				h.Pay.ByStatus = append(h.Pay.ByStatus, calendar.StatusHours{Status: id, Hours: s.Hours})
			}
		}
		if missing {
			tell(leftOut, "holidayPay")
			continue
		}
		to := byID[a.ids.find("holiday", from.ID)]
		if same := byName[strings.ToLower(strings.TrimSpace(from.Name))+" "+from.Start]; to == 0 && !linked[same] {
			to = same
		}
		now, did, bad, err := a.Calendar.Put(ctx, a.tx, to, h)
		if err != nil {
			return err
		}
		if len(bad) > 0 {
			tell(leftOut, slices.Sorted(maps.Keys(bad))[0])
			continue
		}
		linked[now] = true
		a.ids.note("holiday", from.ID, itoa(now), 0)
		if to == 0 {
			tell(added, "")
		} else if did {
			tell(changed, "")
		}
	}
	return nil
}
