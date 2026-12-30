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

// endOn lets nothing be earned after a day.
func (r *Rules) endOn(day string) {
	var all []span
	for _, s := range r.Employed {
		if s.From <= day {
			if s.To == "" || s.To > day {
				s.To = day
			}
			all = append(all, s)
		}
	}
	r.Employed = all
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
		if !here || at > until {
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
		if s.Early {
			g.day = at
		} else {
			g.to = min(g.to, last)
			g.day = g.to
		}
		if g.day > until {
			return all
		}
		levels := s.reach(service)
		g.level = levelOn(levels, g.day)
		if s.FullFirst && at == start {
			if g.level != nil {
				g.amount = g.level.Amount
			}
		} else {
			g.amount = s.share(levels, g, end-first+1)
		}
		all = append(all, g)
		next = g.to + 1
	}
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

// lastCarry is the last day until a day on which the balance was cut, or empty.
func (r *Rules) lastCarry(until string) string {
	if until == "" {
		return ""
	}
	if days := r.cuts(never, dayOf(until)); len(days) > 0 {
		return days[len(days)-1].String()
	}
	return ""
}

// replay is what the policy does from the day after Done until a day. It also works out the
// last cut before that again, because something can have been entered late: entries have
// everything of the category but that cut.
func (r *Rules) replay(entries []Cost, until string) []Entry {
	end := dayOf(until)
	cuts := r.cuts(dayOr(r.Done, never), end)
	if last := r.lastCarry(r.Done); last != "" && last <= until {
		cuts = append([]date{dayOf(last)}, cuts...)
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
	service := dayOf(r.Service)
	out := []Entry{}
	add := func(e Entry) {
		if e.Amount != 0 {
			out = append(out, e)
			balance += e.Amount
		}
	}
	for len(cuts) > 0 || len(grants) > 0 {
		if len(cuts) > 0 && (len(grants) == 0 || cuts[0] <= grants[0].day) {
			day := cuts[0]
			cuts = cuts[1:]
			before(day.String())
			s, _ := r.version(day)
			level := levelOn(s.reach(service), day)
			switch {
			case balance < 0 && s.Reset:
				add(Entry{Day: day.String(), Kind: "reset", Amount: -balance})
			case level != nil && level.Carry != nil && balance > *level.Carry:
				add(Entry{Day: day.String(), Kind: "expired", Amount: *level.Carry - balance})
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
