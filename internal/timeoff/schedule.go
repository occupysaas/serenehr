package timeoff

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/occupysaas/serenehr/internal/fields"
)

// Schedule says how a balance grows and what carries over. A policy has several of them after
// each other when it is changed.
type Schedule struct {
	Starts string `json:"-"`     // the first day that it counts, or empty for from the beginning
	Every  string `json:"every"` // one of periods
	// Anchor is a Monday on which a period of two weeks starts.
	Anchor string `json:"anchor,omitempty"`
	// Early adds the time on the first day of the period, and not on its last.
	Early bool `json:"early"`
	// NextPeriod lets a new level wait for the next period.
	NextPeriod bool `json:"nextPeriod"`
	// FullFirst gives the whole amount for a first period that began before the policy.
	FullFirst bool `json:"fullFirst"`
	// CarryOver is the month and day of the cut, such as 01-01.
	CarryOver string `json:"carryOver"`
	// Reset lets a balance below zero start again at zero on that day.
	Reset  bool    `json:"reset"`
	Levels []Level `json:"levels"`
}

// Level is what someone earns from some time after their service began.
type Level struct {
	After  int    `json:"after"`
	Unit   string `json:"unit"`   // days, weeks, months or years
	Amount Amount `json:"amount"` // for each period, or for PerHours hours of work
	// PerHours is only for hour.
	PerHours Amount `json:"perHours,omitzero"`
	// Most is the highest balance, and Carry how much carries over. Nil is without a limit.
	Most  *Amount `json:"most,omitempty"`
	Carry *Amount `json:"carry,omitempty"`
}

const hourly = "hour"

var periods = []string{hourly, "day", "week", "twoWeeks", "halfMonth", "month", "quarter", "halfYear", "year", "anniversary"}

const largest = 100000*one - 1

// check says what is wrong, by field.
func (s *Schedule) check() map[string]string {
	wrong := map[string]string{}
	if !slices.Contains(periods, s.Every) {
		wrong["every"] = "It must be one of the periods."
	}
	if s.Every == "twoWeeks" && (!fields.ValidDate(s.Anchor) || dayOf(s.Anchor).weekday() != time.Monday) {
		wrong["anchor"] = "It must be a Monday."
	}
	if s.Every == hourly && s.Early {
		wrong["early"] = "Hours are counted after the work."
	}
	// A year without February 29 has no such day.
	if !fields.ValidDate("2001-" + s.CarryOver) {
		wrong["carryOver"] = "It must be a month and a day such as 01-01, and not February 29."
	}
	if len(s.Levels) == 0 || len(s.Levels) > 50 {
		wrong["levels"] = "It must have 1 to 50 levels."
	}
	seen := map[date]bool{}
	for i, l := range s.Levels {
		at := "levels." + strconv.Itoa(i) + "."
		tooMuch := func(a *Amount) bool { return a != nil && (*a < 0 || *a > largest) }
		switch {
		case !slices.Contains([]string{"days", "weeks", "months", "years"}, l.Unit):
			wrong[at+"unit"] = "It must be days, weeks, months or years."
		case l.After < 0 || l.After > 36500 || l.from(dayOf("2000-01-01")) > dayOf("2100-01-01"):
			wrong[at+"after"] = "It must be from 0 to 100 years."
		case seen[l.from(dayOf("2001-01-01"))]:
			wrong[at+"after"] = "Another level starts at the same time."
		default:
			seen[l.from(dayOf("2001-01-01"))] = true
		}
		if tooMuch(&l.Amount) {
			wrong[at+"amount"] = "It must be a number from 0 to 99999 with at most 4 decimals."
		}
		if s.Every == hourly && (l.PerHours <= 0 || l.PerHours > largest) {
			wrong[at+"perHours"] = "It must be a number above 0."
		}
		if tooMuch(l.Most) {
			wrong[at+"most"] = "It must be a number from 0 to 99999 with at most 4 decimals."
		}
		if tooMuch(l.Carry) {
			wrong[at+"carry"] = "It must be a number from 0 to 99999 with at most 4 decimals."
		}
	}
	return wrong
}

// from is the day on which someone with this service reaches the level.
func (l *Level) from(service date) date {
	switch l.Unit {
	case "days":
		return service + date(l.After)
	case "weeks":
		return service + 7*date(l.After)
	case "months":
		return service.addMonths(l.After)
	}
	return service.addMonths(12 * l.After)
}

// reached is a level with the first day that it counts.
type reached struct {
	*Level
	from date
}

// reach orders the levels by the day on which someone with this service reaches them.
func (s *Schedule) reach(service date) []reached {
	out := make([]reached, len(s.Levels))
	for i := range s.Levels {
		out[i] = reached{&s.Levels[i], s.Levels[i].from(service)}
	}
	slices.SortStableFunc(out, func(a, b reached) int { return cmp.Compare(a.from, b.from) })
	return out
}

// levelOn is nil before the first level.
func levelOn(levels []reached, day date) *Level {
	for _, l := range slices.Backward(levels) {
		if l.from <= day {
			return l.Level
		}
	}
	return nil
}

// period is the first and the last day of the period with a day in it.
func (s *Schedule) period(day, service date) (date, date) {
	y, m, d := day.split()
	months := func(n int) (date, date) {
		first := newDate(y, (m-1)/time.Month(n)*time.Month(n)+1, 1)
		return first, first.addMonths(n) - 1
	}
	switch s.Every {
	case "week":
		return s.weeks(day, 7, dayOf("2026-01-05"))
	case "twoWeeks":
		return s.weeks(day, 14, dayOf(s.Anchor))
	case "halfMonth":
		if d <= 15 {
			return newDate(y, m, 1), newDate(y, m, 15)
		}
		_, last := months(1)
		return newDate(y, m, 16), last
	case "month":
		return months(1)
	case "quarter":
		return months(3)
	case "halfYear":
		return months(6)
	case "year":
		return months(12)
	case "anniversary":
		began, _, _ := service.split()
		n := y - began
		if service.addMonths(12*n) > day {
			n--
		}
		return service.addMonths(12 * n), service.addMonths(12*(n+1)) - 1
	}
	return day, day
}

func (s *Schedule) weeks(day, long, anchor date) (date, date) {
	first := day - ((day-anchor)%long+long)%long
	return first, first + long - 1
}

// date is a day as a number, so that days can be counted.
type date int

func newDate(y int, m time.Month, d int) date {
	return date(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// dayOf reads a day that was checked before.
func dayOf(text string) date {
	t, _ := time.Parse(time.DateOnly, text)
	return newDate(t.Date())
}

func (d date) time() time.Time               { return time.Unix(int64(d)*86400, 0).UTC() }
func (d date) String() string                { return d.time().Format(time.DateOnly) }
func (d date) weekday() time.Weekday         { return d.time().Weekday() }
func (d date) split() (int, time.Month, int) { return d.time().Date() }
func addDays(day string, n int) string       { return (dayOf(day) + date(n)).String() }

// addMonths ends at the last day of a shorter month: a year after February 29 is February 28.
func (d date) addMonths(n int) date {
	y, m, day := d.split()
	last := newDate(y, m+time.Month(n)+1, 1) - 1
	return min(newDate(y, m+time.Month(n), 1)+date(day-1), last)
}
