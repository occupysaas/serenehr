package timeoff

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func amount(text string) *Amount {
	a, ok := ParseAmount(text)
	if !ok {
		panic(text)
	}
	return &a
}

// each is a schedule with one level.
func each(every, text string) Schedule {
	return Schedule{Every: every, CarryOver: "01-01", Anchor: "2026-01-05", Levels: []Level{{Unit: "days", Amount: *amount(text)}}}
}

func with(s Schedule, change func(*Schedule)) Schedule {
	s.Levels = slices.Clone(s.Levels)
	change(&s)
	return s
}

func tell(entries []Entry) string {
	var out []string
	for _, e := range entries {
		word := e.Day + " " + e.Amount.String()
		if e.Kind != "accrued" {
			word += " " + e.Kind
		}
		out = append(out, word)
	}
	return strings.Join(out, ", ")
}

func TestReplay(t *testing.T) {
	t.Parallel()
	always := []span{{"", ""}}
	carry := func(s *Schedule) { s.Levels[0].Carry = amount("5") }
	early := func(s *Schedule) { s.Early = true }
	second := func(after int, unit string) func(*Schedule) {
		return func(s *Schedule) { s.Levels = append(s.Levels, Level{After: after, Unit: unit, Amount: 2 * one}) }
	}
	left := func(entries ...Cost) []Cost { return entries }
	for _, test := range []struct {
		name    string
		rules   Rules
		entries []Cost
		until   string
		want    string
	}{
		{"month", Rules{Versions: []Schedule{with(each("month", "1.25"), carry)}, Start: "2026-03-16"}, nil, "2027-01-01",
			"2026-03-31 0.6452, 2026-04-30 1.25, 2026-05-31 1.25, 2026-06-30 1.25, 2026-07-31 1.25, 2026-08-31 1.25, 2026-09-30 1.25, 2026-10-31 1.25, 2026-11-30 1.25, 2026-12-31 1.25, 2027-01-01 -6.8952 expired"},
		{"quarter", Rules{Versions: []Schedule{each("quarter", "5")}, Start: "2027-02-10"}, nil, "2027-03-31", "2027-03-31 2.7778"},
		{"first in full", Rules{Versions: []Schedule{with(each("quarter", "5"), func(s *Schedule) { s.FullFirst = true })}, Start: "2027-02-10"}, nil, "2027-06-30", "2027-03-31 5, 2027-06-30 5"},
		{"half year", Rules{Versions: []Schedule{each("halfYear", "10")}, Start: "2026-01-01"}, nil, "2026-12-31", "2026-06-30 10, 2026-12-31 10"},
		{"year ahead", Rules{Versions: []Schedule{with(each("year", "20"), early)}, Start: "2028-02-29"}, nil, "2029-01-01", "2028-02-29 16.776, 2029-01-01 20"},
		{"level inside", Rules{Versions: []Schedule{with(each("month", "1"), second(1, "years"))}, Start: "2027-02-01", Service: "2026-03-16"}, nil, "2027-04-30", "2027-02-28 1, 2027-03-31 1.5161, 2027-04-30 2"},
		{"level next", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { second(1, "years")(s); s.NextPeriod = true })}, Start: "2027-02-01", Service: "2026-03-16"}, nil, "2027-04-30", "2027-02-28 1, 2027-03-31 1, 2027-04-30 2"},
		{"waiting", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { s.Levels[0].After = 90 })}, Start: "2026-01-01"}, nil, "2026-05-31", "2026-04-30 1, 2026-05-31 1"},
		{"most", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { s.Levels[0].Most = amount("3") })}, Start: "2026-01-01"}, left(Cost{"2026-01-01", 25000}), "2026-04-30", "2026-01-31 0.5"},
		{"above most", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { s.Levels[0].Most = amount("3") })}, Start: "2026-01-01"}, left(Cost{"2026-01-01", 40000}), "2026-04-30", ""},
		{"anniversary", Rules{Versions: []Schedule{with(each("anniversary", "10"), early)}, Start: "2024-02-29"}, nil, "2028-02-29", "2024-02-29 10, 2025-02-28 10, 2026-02-28 10, 2027-02-28 10, 2028-02-29 10"},
		{"half months", Rules{Versions: []Schedule{each("halfMonth", "1")}, Start: "2026-02-01"}, nil, "2026-03-15", "2026-02-15 1, 2026-02-28 1, 2026-03-15 1"},
		{"weeks", Rules{Versions: []Schedule{each("week", "1")}, Start: "2026-01-05"}, nil, "2026-01-18", "2026-01-11 1, 2026-01-18 1"},
		{"two weeks", Rules{Versions: []Schedule{each("twoWeeks", "1")}, Start: "2026-01-05"}, nil, "2026-02-01", "2026-01-18 1, 2026-02-01 1"},
		{"before the anchor", Rules{Versions: []Schedule{each("twoWeeks", "1")}, Start: "2025-12-22"}, nil, "2026-01-18", "2026-01-04 1, 2026-01-18 1"},
		{"days", Rules{Versions: []Schedule{each("day", "0.1")}, Start: "2026-01-30"}, nil, "2026-02-01", "2026-01-30 0.1, 2026-01-31 0.1, 2026-02-01 0.1"},
		{"hours worked", Rules{Versions: []Schedule{with(each("hour", "1"), carry)}, Start: "2026-01-01"}, left(Cost{"2026-05-01", 70000}), "2027-01-01", "2027-01-01 -2 expired"},
		{"left and back", Rules{Versions: []Schedule{with(each("month", "1"), carry)}, Start: "2026-04-01", Employed: []span{{"", "2026-04-15"}, {"2026-06-16", ""}}}, nil, "2026-06-30", "2026-04-15 0.5, 2026-06-30 0.5"},
		{"no cut after leaving", Rules{Versions: []Schedule{with(each("month", "1"), carry)}, Start: "2026-04-01", Employed: []span{{"", "2026-04-15"}}}, left(Cost{"2026-04-01", 90000}), "2027-02-01", "2026-04-15 0.5"},
		{"new version", Rules{Versions: []Schedule{each("month", "1"), with(each("month", "2"), func(s *Schedule) { s.Starts = "2026-04-16" })}, Start: "2026-04-01"}, nil, "2026-05-31", "2026-04-15 0.5, 2026-04-30 1, 2026-05-31 2"},
		{"new version after early", Rules{Versions: []Schedule{with(each("month", "1"), early), with(each("month", "2"), func(s *Schedule) { s.Starts = "2026-04-16"; s.Early = true })}, Start: "2026-04-01"}, nil, "2026-05-31", "2026-04-01 1, 2026-05-01 2"},
		{"more than carry", Rules{Versions: []Schedule{with(each("year", "0"), carry)}, Start: "2026-04-01"}, left(Cost{"2026-04-01", 50001}), "2027-01-01", "2027-01-01 -0.0001 expired"},
		{"just carry", Rules{Versions: []Schedule{with(each("year", "0"), carry)}, Start: "2026-04-01"}, left(Cost{"2026-04-01", 50000}), "2027-01-01", ""},
		{"below zero", Rules{Versions: []Schedule{with(each("year", "0"), carry)}, Start: "2026-04-01"}, left(Cost{"2026-04-01", -10000}), "2027-01-01", ""},
		{"reset", Rules{Versions: []Schedule{with(each("year", "0"), func(s *Schedule) { s.Reset = true })}, Start: "2026-04-01"}, left(Cost{"2026-04-01", -10000}), "2027-01-01", "2027-01-01 1 reset"},
		// What is used on the day itself comes after the cut.
		{"used on the day", Rules{Versions: []Schedule{with(each("year", "0"), carry)}, Start: "2026-04-01"}, left(Cost{"2026-04-01", 80000}, Cost{"2027-01-01", -10000}), "2027-01-01", "2027-01-01 -3 expired"},
		{"cut before earned", Rules{Versions: []Schedule{with(each("year", "20"), func(s *Schedule) { carry(s); early(s) })}, Start: "2026-01-01"}, nil, "2027-01-01", "2026-01-01 20, 2027-01-01 -15 expired, 2027-01-01 20"},
		{"goes on", Rules{Versions: []Schedule{each("month", "1")}, Start: "2026-01-01", Paid: "2026-02-28", Done: "2026-03-10"}, left(Cost{"2026-02-28", 20000}), "2026-03-31", "2026-03-31 1"},
		{"the last cut again", Rules{Versions: []Schedule{with(each("month", "1"), carry)}, Start: "2026-01-01", Paid: "2026-12-31", Done: "2027-01-10", Cut: &cut{Day: "2027-01-01", Carry: amount("5")}}, left(Cost{"2026-12-31", 70000}), "2027-01-10", "2027-01-01 -2 expired"},
		{"waiting ahead", Rules{Versions: []Schedule{with(each("year", "20"), func(s *Schedule) { early(s); s.Levels[0].After = 90; s.Levels[0].Most = amount("10") })}, Start: "2026-01-01"}, nil, "2026-12-31", "2026-04-01 10"},
		{"waiting ahead, its share", Rules{Versions: []Schedule{with(each("year", "20"), func(s *Schedule) { early(s); s.Levels[0].After = 90 })}, Start: "2026-01-01"}, nil, "2027-01-01", "2026-04-01 15.0685, 2027-01-01 20"},
		{"waiting ahead, in full", Rules{Versions: []Schedule{with(each("year", "20"), func(s *Schedule) { early(s); s.FullFirst = true; s.Levels[0].After = 90 })}, Start: "2026-01-01"}, nil, "2026-12-31", "2026-04-01 20"},
		{"waiting ahead over a period", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { early(s); s.Levels[0].After = 45 })}, Start: "2026-01-01"}, nil, "2026-03-01", "2026-02-15 0.5, 2026-03-01 1"},
		{"full, and a new version", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { s.FullFirst = true }), with(each("month", "1"), func(s *Schedule) { s.FullFirst = true; s.Starts = "2026-06-20" })}, Start: "2026-06-10"}, nil, "2026-06-30", "2026-06-19 0.6333, 2026-06-30 0.3667"},
		{"full only once", Rules{Versions: []Schedule{with(each("month", "1"), func(s *Schedule) { s.FullFirst = true })}, Start: "2026-06-15", Paid: "2026-06-14"}, nil, "2026-06-30", "2026-06-30 0.5333"},
		{"the cut of who had left", Rules{Versions: []Schedule{with(each("month", "1"), carry)}, Start: "2026-01-01", Paid: "2026-12-31", Done: "2027-01-10", Cut: &cut{Day: "2027-01-01", Carry: amount("5")}, Employed: []span{{"", "2026-12-31"}}}, left(Cost{"2026-12-31", 70000}), "2027-01-10", ""},
	} {
		if test.rules.Employed == nil {
			test.rules.Employed = always
		}
		if test.rules.Service == "" {
			test.rules.Service = test.rules.Start
		}
		if got := tell(test.rules.replay(test.entries, test.until)); got != test.want {
			t.Errorf("%s:\n got %s\nwant %s", test.name, got, test.want)
		}
	}
}

// What is worked out ahead is what is written when the days come, however often that runs.
func TestAheadIsWhatIsWritten(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	some := func(n int) *Amount { a := Amount(random.IntN(n * int(one))); return &a }
	for round := range 300 {
		s := Schedule{Every: periods[1+random.IntN(len(periods)-1)], Anchor: "2026-01-05", Early: random.IntN(2) == 0, NextPeriod: random.IntN(2) == 0,
			FullFirst: random.IntN(2) == 0, Reset: random.IntN(2) == 0, CarryOver: []string{"01-01", "07-01", "04-15"}[random.IntN(3)]}
		for i := range 1 + random.IntN(3) {
			l := Level{After: i * (1 + random.IntN(9)), Unit: "months", Amount: *some(5)}
			if i > 0 {
				l.After = s.Levels[i-1].After + 1 + random.IntN(9)
			}
			if random.IntN(2) == 0 {
				l.Most = some(20)
			}
			if random.IntN(2) == 0 {
				l.Carry = some(6)
			}
			s.Levels = append(s.Levels, l)
		}
		later := s
		later.Starts, later.Every, later.Early = addDays("2026-06-01", random.IntN(300)), periods[1+random.IntN(len(periods)-1)], random.IntN(2) == 0
		start := addDays("2025-11-01", random.IntN(200))
		rules := Rules{Versions: []Schedule{s, later}, Start: start, Service: addDays(start, -random.IntN(500)), Employed: []span{{"", "2028-03-10"}}}
		var used []Cost
		for range random.IntN(12) {
			used = append(used, Cost{addDays(start, random.IntN(900)), -*some(4)})
		}
		const end = "2028-06-30"
		want := tell(rules.replay(used, end))
		for _, step := range []int{1, 7, 40} {
			r, entries, written := rules, slices.Clone(used), []Entry{}
			for day := start; ; day = min(addDays(day, step), end) {
				last := ""
				if r.Cut != nil {
					last = r.Cut.Day
				}
				known := []Cost{}
				for _, e := range written {
					if e.Kind == "accrued" || e.Day != last {
						known = append(known, Cost{e.Day, e.Amount})
					}
				}
				var again, added []Entry
				for _, e := range r.replay(append(known, entries...), day) {
					if e.Kind != "accrued" && e.Day == last {
						again = append(again, e)
						continue
					}
					added = append(added, e)
				}
				// Nothing came late, so the last cut worked out again is what is there.
				before := []Entry{}
				for _, e := range written {
					if e.Kind != "accrued" && e.Day == last {
						before = append(before, e)
					}
				}
				if tell(again) != tell(before) {
					t.Fatalf("round %d, every %d days, %+v:\nthe cut of %s is now %s, and was %s", round, step, rules, last, tell(again), tell(before))
				}
				written = append(written, added...)
				r.Paid, r.Cut, r.Done = r.paid(day), r.lastCut(day), day
				if day == end {
					break
				}
			}
			if got := tell(written); got != want {
				t.Fatalf("round %d, every %d days, %+v:\n got %s\nwant %s", round, step, rules, got, want)
			}
		}
	}
}

func TestCheckSchedule(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		want   string
		change func(*Schedule)
	}{
		{"map[]", func(*Schedule) {}},
		{"map[every]", func(s *Schedule) { s.Every = "decade" }},
		{"map[levels]", func(s *Schedule) { s.Levels = nil }},
		{"map[levels.1.after]", func(s *Schedule) { s.Levels = append(s.Levels, s.Levels[0]) }},
		{"map[levels.0.after]", func(s *Schedule) { s.Levels[0].After = -1 }},
		{"map[levels.0.after]", func(s *Schedule) { s.Levels[0] = Level{After: 101, Unit: "years"} }},
		{"map[levels.0.unit]", func(s *Schedule) { s.Levels[0].Unit = "moons" }},
		{"map[levels.0.amount]", func(s *Schedule) { s.Levels[0].Amount = -1 }},
		{"map[levels.0.amount]", func(s *Schedule) { s.Levels[0].Amount = 100000 * one }},
		{"map[levels.0.most]", func(s *Schedule) { s.Levels[0].Most = amount("-1") }},
		{"map[levels.0.carry]", func(s *Schedule) { s.Levels[0].Carry = amount("-1") }},
		{"map[carryOver]", func(s *Schedule) { s.CarryOver = "02-29" }},
		{"map[carryOver]", func(s *Schedule) { s.CarryOver = "13-01" }},
		{"map[anchor]", func(s *Schedule) { s.Every = "twoWeeks"; s.Anchor = "2026-01-06" }},
		{"map[early]", func(s *Schedule) { s.Every = "hour"; s.Levels[0].PerHours = 30 * one; s.Early = true }},
		{"map[levels.0.perHours]", func(s *Schedule) { s.Every = "hour" }},
	} {
		s := each("month", "1")
		test.change(&s)
		keys := []string{}
		for key := range s.check() {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if got := "map" + fmt.Sprint(keys); got != test.want {
			t.Errorf("%+v: %s, want %s", s, got, test.want)
		}
	}
}
