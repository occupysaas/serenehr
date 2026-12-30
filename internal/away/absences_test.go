package away

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func tell(all []Absence) string {
	text := ""
	for _, a := range all {
		text += fmt.Sprintf("%s..%s #%d %v; ", a.Start[5:], a.End[5:], a.Request, a.Parts)
	}
	return text
}

// weekdays is someone who works from Monday to Friday, but not on the free days.
func weekdays(free ...string) func(string) bool {
	return func(day string) bool {
		at, _ := time.Parse(time.DateOnly, day)
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday && !slices.Contains(free, day)
	}
}

// 2026-07-06 is a Monday.
func july(day int, request int64, part float64) Day {
	return Day{fmt.Sprintf("2026-07-%02d", day), request, part}
}

func TestAbsences(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		days []Day
		free []string
		want string
	}{
		{"none", nil, nil, ""},
		{"requests in a row", []Day{july(6, 5, 1), july(7, 5, 1), july(8, 3, 1)}, nil, "07-06..07-08 #3 []; "},
		{"over a weekend", []Day{july(10, 1, 1), july(13, 2, 1)}, nil, "07-10..07-13 #1 []; "},
		{"a day of work between", []Day{july(10, 1, 1), july(14, 2, 1)}, nil, "07-10..07-10 #1 []; 07-14..07-14 #2 []; "},
		{"over a holiday", []Day{july(9, 1, 1), july(13, 2, 1)}, []string{"2026-07-10"}, "07-09..07-13 #1 []; "},
		{"a part", []Day{july(6, 1, 1), july(7, 1, 0.5)}, nil, "07-06..07-07 #1 [2026-07-07]; "},
		{"divided hours", []Day{july(6, 1, 0.9999999)}, nil, "07-06..07-06 #1 []; "},
	} {
		got := absences(test.days, weekdays(test.free...))
		if got == nil || tell(got) != test.want {
			t.Errorf("%s: %q, want %q", test.name, tell(got), test.want)
		}
	}
}

func TestClip(t *testing.T) {
	t.Parallel()
	all := []Absence{{1, "2026-07-01", "2026-07-06", []string{}}, {2, "2026-07-06", "2026-07-10", []string{"2026-07-06", "2026-07-08"}}, {3, "2026-07-08", "2026-07-08", []string{}}, {4, "2026-07-09", "2026-07-09", []string{}}}
	if got := tell(clip(all, "2026-07-07", "2026-07-08")); got != "07-07..07-08 #2 [2026-07-08]; 07-08..07-08 #3 []; " {
		t.Error(got)
	}
	if got := tell(clip(all[:1], "2026-07-06", "2026-07-08")); got != "07-06..07-06 #1 []; " {
		t.Error("ends on the first day:", got)
	}
	if all[1].Start != "2026-07-06" || len(all[1].Parts) != 2 {
		t.Error("clip changed what it was given")
	}
}

func TestWindow(t *testing.T) {
	t.Parallel()
	for today, want := range map[string]string{"2026-06-15": "2026-05-15 2027-06-15", "2028-02-29": "2028-01-29 2029-02-28"} {
		if first, last := Window(today); first+" "+last != want {
			t.Errorf("%s: %s %s, want %s", today, first, last, want)
		}
	}
}
