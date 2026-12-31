package timeoff

import (
	"math"
	"slices"
	"strings"
)

// span is from a day to a day, with both. Empty is without a beginning or an end.
type span struct{ From, To string }

// Rules are all that decides what one person earns with a policy.
type Rules struct {
	Versions []Schedule // by the day that they start
	Start    string     // the first day that the policy counts for the person
	Service  string     // the day that levels and anniversaries count from
	Employed []span     // in order
	Paid     string     // the last day that something was earned for, or empty
	Done     string     // the last day that is written, or empty
	Ends     string     // the last day that something can be earned for, or empty
	Cut      *cut       // the last cut that is written, or nil
}

// cut is a day on which a balance was cut, with what counted then. It is kept, so that another
// policy, schedule or hire date doesn't change what was right on that day.
type cut struct {
	Day   string
	Carry *Amount // nil is everything
	Reset bool
}

// Entry is something that a policy does to a balance.
type Entry struct {
	Day    string
	Kind   string // accrued, expired or reset
	Amount Amount
	// From and To are the days that it was earned for.
	From, To string
}

const (
	never  = date(math.MinInt32)
	always = date(math.MaxInt32)
)

func dayOr(text string, other date) date {
	if text == "" {
		return other
	}
	return dayOf(text)
}

// version is the schedule that counts on a day, and the day before the next one.
func (r *Rules) version(day date) (*Schedule, date) {
	at, last := 0, always
	for i := range r.Versions {
		if starts := dayOr(r.Versions[i].Starts, never); starts <= day {
			at = i
		} else {
			last = starts - 1
			break
		}
	}
	return &r.Versions[at], last
}

// employed is the first day from day on that the person works here, and the last one of that
// time. It is false if there is none.
func (r *Rules) employed(day date) (date, date, bool) {
	for _, s := range r.Employed {
		if last := dayOr(s.To, always); last >= day {
			return max(day, dayOr(s.From, never)), last, true
		}
	}
	return 0, 0, false
}

// grant is time for the days from from to to, before the highest balance is looked at.
type grant struct {
	day, from, to date
	amount        Amount
	level         *Level // on that day, or nil
}

// grants are in the order of their days. They don't depend on the balance.
func (r *Rules) grants(until date) []grant {
	var all []grant
	start, service := dayOf(r.Start), dayOf(r.Service)
	next := max(start, dayOr(r.Paid, never)+1)
	for {
		at, leaves, here := r.employed(next)
		leaves = min(leaves, dayOr(r.Ends, always))
		if !here || at > until || at > leaves {
			return all
		}
		s, last := r.version(at)
		if s.Every == hourly {
			// It has no periods. A later version can have some.
			if last >= until {
				return all
			}
			next = last + 1
			continue
		}
		first, end := s.period(at, service)
		g := grant{from: at, to: min(end, leaves)}
		levels := s.reach(service)
		// The first period counts in full only if nothing in it was earned before.
		full := s.FullFirst && at == start && dayOr(r.Paid, never) < first
		// Who waits for the first level gets nothing in advance before it.
		begins := levels[0].from
		if s.NextPeriod && !full && begins > at {
			begins = always
		}
		if s.Early && begins <= min(g.to, last) {
			g.day = max(at, begins)
		} else {
			g.to = min(g.to, last)
			g.day = g.to
		}
		if g.day > until {
			return all
		}
		g.level = levelOn(levels, g.day)
		earned := g
		if full {
			earned.from = first
			levels = sinceFirst(levels, at, first, g.to)
		}
		g.amount = s.share(levels, earned, end-first+1)
		all = append(all, g)
		next = g.to + 1
	}
}

// sinceFirst lets the level of the day at count from the first day of the period. If someone still
// waits on that day, it is the first level that they reach until the day to.
func sinceFirst(levels []reached, at, first, to date) []reached {
	n := 0
	for i, l := range levels {
		if l.from <= at {
			n = i
		}
	}
	levels = slices.Clone(levels[n:])
	if levels[0].from <= to {
		levels[0].from = min(levels[0].from, first)
	}
	return levels
}

// share is what the days of g have of a period with so many days.
func (s *Schedule) share(levels []reached, g grant, days date) Amount {
	if s.NextPeriod {
		if l := levelOn(levels, g.from); l != nil {
			return portion(l.Amount*Amount(g.to-g.from+1), Amount(days))
		}
		return 0
	}
	var sum Amount
	for i, l := range levels {
		from, to := max(g.from, l.from), g.to
		if i+1 < len(levels) {
			to = min(to, levels[i+1].from-1)
		}
		if from <= to {
			sum += l.Amount * Amount(to-from+1)
		}
	}
	return portion(sum, Amount(days))
}

// portion divides what isn't below zero, and rounds half up.
func portion(sum, parts Amount) Amount { return (2*sum + parts) / (2 * parts) }

// paid is the last day that something was earned for, once everything until a day is written.
func (r *Rules) paid(until string) string {
	if all := r.grants(dayOf(until)); len(all) > 0 {
		return all[len(all)-1].to.String()
	}
	return r.Paid
}

// carries is whether a balance is cut on a day. On its first day a policy has nothing to cut,
// and what someone had when they left stays.
func (r *Rules) carries(day date) bool {
	at, _, here := r.employed(day)
	if !here || at != day || day <= dayOf(r.Start) {
		return false
	}
	s, _ := r.version(day)
	return strings.HasSuffix(day.String(), "-"+s.CarryOver)
}

// cuts are the days on which a balance is cut, after a day and until another.
func (r *Rules) cuts(after, until date) []date {
	var days []date
	after = max(after, dayOf(r.Start))
	if r.Cut != nil {
		after = max(after, dayOf(r.Cut.Day))
	}
	if until <= after {
		return nil
	}
	from, _, _ := after.split()
	to, _, _ := until.split()
	for y := from; y <= to; y++ {
		for i := range r.Versions {
			day := dayOf(date(newDate(y, 1, 1)).String()[:5] + r.Versions[i].CarryOver)
			if day > after && day <= until && !slices.Contains(days, day) && r.carries(day) {
				days = append(days, day)
			}
		}
	}
	slices.Sort(days)
	return days
}

// terms are what counts for a cut on a day, as things are now.
func (r *Rules) terms(day date) *cut {
	s, _ := r.version(day)
	c := &cut{Day: day.String(), Reset: s.Reset}
	if level := levelOn(s.reach(dayOf(r.Service)), day); level != nil {
		c.Carry = level.Carry
	}
	return c
}

// written is the last cut that is written. What changed on its own day still counts for it.
func (r *Rules) written() *cut {
	if r.Cut != nil && r.Done == r.Cut.Day && r.carries(dayOf(r.Cut.Day)) {
		return r.terms(dayOf(r.Cut.Day))
	}
	return r.Cut
}

// lastCut is the last cut, once everything until a day is written.
func (r *Rules) lastCut(until string) *cut {
	if days := r.cuts(dayOr(r.Done, never), dayOf(until)); len(days) > 0 {
		return r.terms(days[len(days)-1])
	}
	return r.written()
}

// replay is what the policy does from the day after Done until a day. It also works out the
// last cut before that again, because something can have been entered late: entries have
// everything of the category but that cut.
func (r *Rules) replay(entries []Cost, until string) []Entry {
	end := dayOf(until)
	var cuts []*cut
	if c := r.written(); c != nil && c.Day <= until {
		// If they had left by then, which was recorded late, there was nothing to cut.
		if at, _, here := r.employed(dayOf(c.Day)); here && at == dayOf(c.Day) {
			cuts = append(cuts, c)
		}
	}
	for _, day := range r.cuts(dayOr(r.Done, never), end) {
		cuts = append(cuts, r.terms(day))
	}
	grants := r.grants(end)

	entries = slices.Clone(entries)
	slices.SortStableFunc(entries, func(a, b Cost) int { return strings.Compare(a.Day, b.Day) })
	var balance Amount
	// before adds what happened before a day to the balance.
	before := func(day string) {
		for len(entries) > 0 && entries[0].Day < day {
			balance += entries[0].Amount
			entries = entries[1:]
		}
	}
	out := []Entry{}
	add := func(e Entry) {
		if e.Amount != 0 {
			out = append(out, e)
			balance += e.Amount
		}
	}
	for len(cuts) > 0 || len(grants) > 0 {
		if len(cuts) > 0 && (len(grants) == 0 || dayOf(cuts[0].Day) <= grants[0].day) {
			c := cuts[0]
			cuts = cuts[1:]
			before(c.Day)
			switch {
			case balance < 0 && c.Reset:
				add(Entry{Day: c.Day, Kind: "reset", Amount: -balance})
			case c.Carry != nil && balance > *c.Carry:
				add(Entry{Day: c.Day, Kind: "expired", Amount: *c.Carry - balance})
			}
			continue
		}
		g := grants[0]
		grants = grants[1:]
		before(g.day.String())
		if g.level != nil && g.level.Most != nil {
			g.amount = max(0, min(g.amount, *g.level.Most-balance))
		}
		add(Entry{g.day.String(), "accrued", g.amount, g.from.String(), g.to.String()})
	}
	return out
}

// missing is what isn't written yet until a day. cut is what is written of the last cut, which
// isn't in the entries. If that is different now, the difference comes first.
func (r *Rules) missing(entries []Cost, cut Amount, until string) []Entry {
	last := r.cutDay()
	again := Entry{Day: last, Kind: "expired", Amount: -cut}
	var out []Entry
	for _, e := range r.replay(entries, until) {
		if e.Kind != "accrued" && e.Day == last {
			again.Kind = e.Kind
			again.Amount += e.Amount
		} else {
			out = append(out, e)
		}
	}
	// The day can still come if the company's time zone moved.
	if again.Amount != 0 && last <= until {
		out = append([]Entry{again}, out...)
	}
	return out
}

// cutDay is the day of the last cut that is written, or empty.
func (r *Rules) cutDay() string {
	if r.Cut == nil {
		return ""
	}
	return r.Cut.Day
}
