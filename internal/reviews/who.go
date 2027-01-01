package reviews

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
)

// Kind is what somebody writes about a person in a round.
type Kind string

const (
	Self    Kind = "self"
	Manager Kind = "manager"
	// Note is what an earlier manager is asked for. Nobody waits for it.
	Note Kind = "note"
)

// Duty is something that a person writes. Writer is 0 if they were deleted after they were done.
type Duty struct {
	Kind        Kind
	Writer      int64
	Begun, Done bool
}

// Ask is something that somebody has to decide about a person.
type Ask string

const (
	noAccount  Ask = "noAccount"
	noWriter   Ask = "noWriter"
	writerGone Ask = "writerGone"
	newManager Ask = "newManager"
	nothing    Ask = "nothing"
	joined     Ask = "joined"
	returned   Ask = "returned"
)

// Omission is an earlier manager who can't write a note: "notHere" or "noAccount".
type Omission struct {
	Writer int64
	Reason string
}

// Standing is what is to be written about one person.
type Standing struct {
	// In says whether the person is in the round, and Stopped that they left.
	In, Stopped bool
	// Opened says that both sides can read what is final. Nothing is written or decided then.
	Opened bool
	// Duties are the self-review, the manager's review, and the notes by who managed first.
	Duties  []Duty
	Asks    []Ask
	Manager int64
	Omitted []Omission
}

// seen changes with everything in a standing, and with what somebody decided. A decision that
// someone made about an old page is found by it.
func (s Standing) seen(c *choice) string {
	type decided struct {
		Single, Taken        *bool
		Self, Manager        bool
		Chosen               bool
		Writer, KeptFor      int64
		Added, Asked, Return string
		SelfDue, ManagerDue  string
		OpenedTo             int64
	}
	all := struct {
		Standing
		Decided *decided
	}{Standing: s}
	if c != nil {
		all.Decided = &decided{c.single, c.taken, c.self, c.manager, c.chosen, c.writer, c.keptFor, c.addedOn, c.askedOn, c.returnedFor, c.selfDue, c.managerDue, c.openedTo}
	}
	text, err := json.Marshal(all)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:8])
}

// choice is a row of review_people: what was decided about one person.
type choice struct {
	single, taken    *bool
	self, manager    bool
	chosen           bool
	writer, keptFor  int64
	addedOn, askedOn string
	returnedFor      string
	opened           bool
	openedTo         int64
	// selfDue and managerDue are later dates for this person, or empty.
	selfDue, managerDue string
}

// paper is what somebody began to write.
type paper struct {
	id          int64
	kind        Kind
	writer      int64
	done, aside bool
}

// jobRow and statusRow count from a day on, until the next one. Of two rows of one day the later
// one in the list counts.
type jobRow struct {
	starts                                  string
	manager, department, division, location int64
}

type statusRow struct {
	starts string
	// ends says that the person doesn't work here with this status.
	ends bool
}

// facts are what the history says about everyone who matters. Rows are sorted by day.
type facts struct {
	jobs    map[int64][]jobRow
	status  map[int64][]statusRow
	hired   map[int64]string
	account map[int64]bool
}

// counts keeps the rows that count on at least one day until today.
func counts[R any](rows []R, starts func(R) string, today string) []R {
	all := []R{}
	for i, r := range rows {
		if starts(r) <= today && (i+1 == len(rows) || starts(rows[i+1]) != starts(r)) {
			all = append(all, r)
		}
	}
	return all
}

func (f *facts) jobsUntil(id int64, today string) []jobRow {
	return counts(f.jobs[id], func(r jobRow) string { return r.starts }, today)
}

// stay says whether somebody works here today, since when, and on which day they had left before
// that. The days are empty if nobody knows or it never was.
func (f *facts) stay(id int64, today string) (here bool, since, left string) {
	here, since = true, f.hired[id]
	for _, r := range counts(f.status[id], func(r statusRow) string { return r.starts }, today) {
		if here && r.ends {
			left = r.starts
		} else if !here && !r.ends {
			since = r.starts
		}
		here = !r.ends
	}
	return here && f.hired[id] <= today, since, left
}

func (f *facts) here(id int64, today string) bool {
	here, _, _ := f.stay(id, today)
	return here
}

// unable says why somebody can't write, or nothing. 0 is somebody who was deleted.
func (f *facts) unable(id int64, today string) string {
	switch {
	case id == 0 || !f.here(id, today):
		return "notHere"
	case !f.account[id]:
		return "noAccount"
	}
	return ""
}

func (p places) has(r jobRow) bool {
	in := func(ids []int64, id int64) bool { return len(ids) == 0 || slices.Contains(ids, id) }
	return in(p.Departments, r.department) && in(p.Divisions, r.division) && in(p.Locations, r.location)
}

// inPlaces says whether somebody is in the departments, divisions and locations of the round, and
// since which day without a break.
func (r *round) inPlaces(f *facts, id int64, today string) (in bool, since string) {
	_, since, _ = f.stay(id, today)
	in = r.places.has(jobRow{})
	was := in
	for _, row := range f.jobsUntil(id, today) {
		if in = r.places.has(row); in && !was {
			since = max(since, row.starts)
		}
		was = in
	}
	return in, since
}

// has says whether a draft has somebody who works here.
func (r *round) has(p *choice, f *facts, id int64, today string) bool {
	if p.single != nil {
		return *p.single
	}
	in, _ := r.inPlaces(f, id, today)
	return in && (r.hiredBy == nil || f.hired[id] <= *r.hiredBy)
}

const noteDays = 90

// earlier finds who managed somebody for at least noteDays of the period or on its last day, by
// who did first. While the period goes on, today is its last day.
func earlier(rows []jobRow, starts, ends, today string) []int64 {
	last := min(ends, today)
	if last < starts {
		return nil
	}
	day := func(text string) int {
		at, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return 0
		}
		return int(at.Unix() / 86400)
	}
	days, order, final := map[int64]int{}, []int64{}, int64(0)
	for i, r := range rows {
		from, until := max(day(r.starts), day(starts)), day(last)
		if i+1 < len(rows) {
			until = min(until, day(rows[i+1].starts)-1)
		}
		if r.manager == 0 || from > until {
			continue
		}
		if days[r.manager] == 0 {
			order = append(order, r.manager)
		}
		days[r.manager] += until - from + 1
		if until == day(last) {
			final = r.manager
		}
	}
	return slices.DeleteFunc(order, func(id int64) bool { return days[id] < noteDays && id != final })
}

// settle works out what is to be written about one person on a day, and what somebody has to
// decide. It is the only place that knows who writes what. It isn't for a round that ended.
func settle(r *round, p *choice, papers []paper, f *facts, employee int64, today string) Standing {
	s := Standing{}
	known := p != nil
	if !known {
		p = &choice{self: true, manager: true}
	}
	here, _, left := f.stay(employee, today)
	jobs := f.jobsUntil(employee, today)
	if len(jobs) > 0 {
		s.Manager = jobs[len(jobs)-1].manager
	}
	if r.state() == draft {
		s.In = here && r.has(p, f, employee, today)
	} else {
		s.In = p.taken != nil && *p.taken
	}
	if !s.In {
		if in, since := r.inPlaces(f, employee, today); r.state() != draft && here && in && (!known || since > p.askedOn) {
			s.Asks = append(s.Asks, joined)
		}
		return s
	}
	if p.opened {
		s.Opened, s.Stopped, s.Duties = true, !here, final(papers)
		return s
	}
	if r.state() != draft {
		if !here {
			s.Stopped = true
			return s
		}
		if left != "" && left >= p.addedOn && left != p.returnedFor {
			s.Stopped = true
			s.Asks = append(s.Asks, returned)
			return s
		}
	}

	if r.asks("self") && p.self {
		own := slices.IndexFunc(papers, func(p paper) bool { return p.kind == Self })
		done := own >= 0 && papers[own].done
		if done || f.account[employee] {
			s.Duties = append(s.Duties, Duty{Self, employee, own >= 0, done})
		} else {
			s.Asks = append(s.Asks, noAccount)
		}
	}
	writer := int64(0)
	if r.asks("manager") && p.manager {
		d, ask := review(p, papers, f, s.Manager, today)
		if d != nil {
			s.Duties = append(s.Duties, *d)
			writer = d.Writer
		}
		if ask != "" {
			s.Asks = append(s.Asks, ask)
		}
	}
	if len(s.Duties) == 0 && len(s.Asks) == 0 {
		s.Asks = append(s.Asks, nothing)
	}
	s.notes(r, p, papers, f, employee, writer, jobs, today)
	return s
}

// final are the texts that stay when everything is open.
func final(papers []paper) []Duty {
	all := []Duty{}
	for _, kind := range []Kind{Self, Manager, Note} {
		for _, p := range papers {
			if p.kind == kind && p.done && !p.aside {
				all = append(all, Duty{kind, p.writer, true, true})
			}
		}
	}
	return all
}

// review finds who writes the manager's review, and what has to be decided about it.
func review(p *choice, papers []paper, f *facts, manager int64, today string) (*Duty, Ask) {
	able := func(id int64) bool { return f.unable(id, today) == "" }
	// What somebody had begun before somebody else got the review is theirs again.
	by := func(id int64) *Duty {
		return &Duty{Kind: Manager, Writer: id, Begun: slices.ContainsFunc(papers, func(p paper) bool { return p.kind == Manager && p.writer == id })}
	}
	if i := slices.IndexFunc(papers, func(p paper) bool { return p.kind == Manager && !p.aside }); i >= 0 {
		begun := papers[i]
		d := &Duty{Manager, begun.writer, true, begun.done}
		switch {
		case begun.done:
			return d, ""
		case !able(begun.writer):
			return nil, writerGone
		case !p.chosen && manager != begun.writer && manager != p.keptFor && able(manager):
			return d, newManager
		}
		return d, ""
	}
	if p.chosen {
		if !able(p.writer) {
			return nil, writerGone
		}
		return by(p.writer), ""
	}
	if !able(manager) {
		return nil, noWriter
	}
	return by(manager), ""
}

// notes adds the notes of earlier managers and of those whose begun review somebody else got.
// writer is who writes the review.
func (s *Standing) notes(r *round, p *choice, papers []paper, f *facts, employee, writer int64, jobs []jobRow, today string) {
	asked := []int64{}
	if r.asks("manager") && p.manager {
		asked = earlier(jobs, r.starts, r.ends, today)
	}
	begun, orphans := map[int64]paper{}, 0
	for _, one := range papers {
		if one.writer == 0 {
			if one.kind == Note && one.done {
				orphans++
			}
			continue
		}
		if one.kind == Note {
			begun[one.writer] = one
		}
		if (one.kind == Note || one.aside) && !slices.Contains(asked, one.writer) {
			asked = append(asked, one.writer)
		}
	}
	for _, id := range asked {
		one, has := begun[id]
		if id == employee || id == writer && !has {
			continue
		}
		if why := f.unable(id, today); why != "" && !one.done {
			s.Omitted = append(s.Omitted, Omission{id, why})
			continue
		}
		s.Duties = append(s.Duties, Duty{Note, id, has, one.done})
	}
	// Their writers were deleted.
	for range orphans {
		s.Duties = append(s.Duties, Duty{Note, 0, true, true})
	}
}
