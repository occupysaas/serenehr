package timeoff

import (
	"fmt"
	"testing"

	"github.com/occupysaas/serenehr/internal/calendar"
)

func TestAmount(t *testing.T) {
	for text, want := range map[string]Amount{"7.5": 75000, "0.0001": 1, "-2": -20000, "-0.25": -2500, "8": 80000, "0": 0, "99999.9999": 999999999} {
		got, ok := ParseAmount(text)
		if !ok || got != want || got.String() != text {
			t.Errorf("%s = %d %v, shown %s", text, got, ok, got)
		}
	}
	if got, _ := ParseAmount("1.50"); got.String() != "1.5" {
		t.Errorf("1.50 is shown as %s", got)
	}
	for _, text := range []string{"1.23456", "", "1e3", "-", ".5", "1.", "100000", "x"} {
		if got, ok := ParseAmount(text); ok {
			t.Errorf("%q is %s", text, got)
		}
	}
}

func TestFull(t *testing.T) {
	var week []calendar.Day
	for i, hours := range []float64{8, 8, 0, 8, 4, 0, 0} {
		week = append(week, calendar.Day{Date: fmt.Sprintf("2026-07-%02d", 6+i), Hours: hours})
	}
	holiday := "Summer Day"
	week[2].Holiday = &holiday
	check(t, "hours", full(week, "hours"), "[{2026-07-06 8} {2026-07-07 8} {2026-07-09 8} {2026-07-10 4}]")
	check(t, "days", full(week, "days"), "[{2026-07-06 1} {2026-07-07 1} {2026-07-09 1} {2026-07-10 1}]")
	check(t, "parts of hours", full([]calendar.Day{{Date: "2026-07-06", Hours: 7.7}}, "hours"), "[{2026-07-06 7.7}]")
}

var three = []Cost{{"2026-07-06", 10000}, {"2026-07-07", 10000}, {"2026-07-09", 10000}}

func TestChosen(t *testing.T) {
	got, wrong := chosen(three, map[string]Amount{"2026-07-09": 10000, "2026-07-06": 5000, "2026-07-07": 0})
	check(t, "chosen", got, "[{2026-07-06 0.5} {2026-07-09 1}]")
	check(t, "message", wrong, "")
	for name, want := range map[string]map[string]Amount{
		"too much": {"2026-07-06": 10001}, "a free day": {"2026-07-08": 1}, "outside": {"2026-07-20": 1}, "less than nothing": {"2026-07-06": -1, "2026-07-07": 10000},
		"nothing": {"2026-07-06": 0}, "empty": {},
	} {
		if got, wrong := chosen(three, want); wrong == "" {
			t.Errorf("%s: %v", name, got)
		}
	}
	// A day off that is sent as 0 is no mistake.
	if _, wrong := chosen(three, map[string]Amount{"2026-07-06": 10000, "2026-07-08": 0}); wrong != "" {
		t.Error(wrong)
	}
}

func TestSpread(t *testing.T) {
	got, _ := spread(three, 15000)
	check(t, "part", got, "[{2026-07-06 1} {2026-07-07 0.5}]")
	got, _ = spread(three, 30000)
	check(t, "all", got, "[{2026-07-06 1} {2026-07-07 1} {2026-07-09 1}]")
	for _, total := range []Amount{35000, 0, -10000} {
		if got, wrong := spread(three, total); wrong == "" {
			t.Errorf("%s: %v", total, got)
		}
	}
}

func TestLowest(t *testing.T) {
	ask := func(day string, amount Amount) []Cost { return []Cost{{day, amount * 10000}} }
	low := func(entries, ask []Cost) string {
		amount, day := lowest(entries, ask)
		return amount.String() + " " + day
	}
	later := []Cost{{"2026-05-04", -80000}, {"2026-01-01", 100000}}
	check(t, "fits", low(later, ask("2026-03-02", 2)), "0 2026-05-04")
	check(t, "too much for later", low(later, ask("2026-03-02", 3)), "-1 2026-05-04")
	check(t, "comes too late", low([]Cost{{"2026-01-01", 100000}, {"2026-03-03", 50000}}, ask("2026-03-02", 12)), "-2 2026-03-02")
	check(t, "across the year's end", low([]Cost{{"2026-12-01", 20000}, {"2027-01-01", 50000}}, append(ask("2026-12-31", 1), ask("2027-01-04", 1)...)), "1 2026-12-31")
	check(t, "low before doesn't count", low([]Cost{{"2026-01-01", -50000}, {"2026-02-01", 100000}}, ask("2026-03-02", 1)), "4 2026-03-02")
	check(t, "the same day", low([]Cost{{"2026-03-02", 10000}}, ask("2026-03-02", 1)), "0 2026-03-02")
}

func check(t *testing.T, name string, got any, want string) {
	t.Helper()
	if text := fmt.Sprint(got); text != want {
		t.Errorf("%s = %s, want %s", name, text, want)
	}
}
