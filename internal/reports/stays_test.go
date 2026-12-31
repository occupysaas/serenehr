package reports

import (
	"strings"
	"testing"
)

func TestStays(t *testing.T) {
	t.Parallel()
	// Rows are days, with an x where employment ends.
	for _, one := range []struct{ name, hired, original, rows, want string }{
		{"still here", "2020-01-01", "", "2020-01-01", "2020-01-01>"},
		{"without a status", "2020-01-01", "", "", "2020-01-01>"},
		{"no day of hire", "", "", "2021-03-01", "2021-03-01>"},
		{"nothing known", "", "", "", ">"},
		{"left", "2020-01-01", "", "2020-01-01 2023-05-01x", "2020-01-01>2023-05-01"},
		{"only the end is known", "", "", "2023-05-01x", ">2023-05-01"},
		{"status entered later than the hire", "2020-01-01", "", "2022-01-01", "2020-01-01>"},
		{"another status", "2020-01-01", "", "2020-01-01 2021-01-01 2022-01-01", "2020-01-01>"},
		{"two endings", "2020-01-01", "", "2020-01-01 2023-05-01x 2023-06-01x", "2020-01-01>2023-05-01"},
		{"back, with a new day of hire", "2025-02-01", "", "2020-01-01 2023-05-01x 2025-02-01", "2020-01-01>2023-05-01 2025-02-01>"},
		{"back, with the first day too", "2025-02-01", "2019-07-01", "2020-01-01 2023-05-01x 2025-02-01", "2019-07-01>2023-05-01 2025-02-01>"},
		{"back, with the old day of hire", "2020-01-01", "", "2020-01-01 2023-05-01x 2025-02-01", "2020-01-01>2023-05-01 2025-02-01>"},
		{"back soon, entered early", "2025-02-01", "", "2020-01-01 2023-05-01x 2025-01-10", "2020-01-01>2023-05-01 2025-02-01>"},
		{"back twice", "2025-02-01", "", "2018-01-01 2019-01-01x 2020-01-01 2023-05-01x 2025-02-01", "2018-01-01>2019-01-01 2020-01-01>2023-05-01 2025-02-01>"},
		{"back and left again", "2022-02-01", "", "2018-01-01 2019-01-01x 2022-02-01 2023-05-01x", "2018-01-01>2019-01-01 2022-02-01>2023-05-01"},
		{"only a first day, which doesn't count", "2020-01-01", "2010-01-01", "2020-01-01", "2020-01-01>"},
		{"never came", "2026-07-01", "", "2026-06-20x", ""},
		{"never came, but the first status is still there", "2026-07-01", "", "2026-06-20x 2026-07-01", "2026-07-01>"},
		{"back on the day it ended", "2025-02-01", "", "2020-01-01 2025-02-01x 2025-02-01", "2020-01-01>2025-02-01 2025-02-01>"},
		{"back on the day it ended, with the first day", "2025-02-01", "2019-07-01", "2020-01-01 2025-02-01x 2025-02-01", "2019-07-01>2025-02-01 2025-02-01>"},
		{"back a day after it ended", "2025-02-01", "", "2020-01-01 2025-02-01x 2025-02-02", "2020-01-01>2025-02-01 2025-02-02>"},
		{"corrected on the same day", "2020-01-01", "", "2020-01-01 2023-05-01x 2023-05-01", "2020-01-01>"},
		{"left on the day of hire", "2020-01-01", "", "2020-01-01 2020-01-01x", ""},
	} {
		var rows []change
		for i, day := range strings.Fields(one.rows) {
			day, ends := strings.CutSuffix(day, "x")
			if i > 0 && day < rows[i-1].day {
				t.Fatalf("%s: rows are always in order", one.name)
			}
			rows = append(rows, change{day: day, ends: ends, row: i})
		}
		var got []string
		for _, s := range stays(one.hired, one.original, rows) {
			got = append(got, s.from+">"+s.to)
		}
		if text := strings.Join(got, " "); text != one.want {
			t.Errorf("%s: got %q, want %q", one.name, text, one.want)
		}
	}
}
