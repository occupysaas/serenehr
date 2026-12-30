// Package away tells people who is away. It is the only place that decides who sees whose
// absence, and nothing that leaves it says why someone is away, except to those who may know.
package away

import "time"

// Day is what someone's approved requests take of one day.
type Day struct {
	Date    string
	Request int64   // the lowest id of the requests with this day
	Part    float64 // of the working day, all requests together; 1 is all of it
}

// Absence is time without a day of work in it.
type Absence struct {
	Request    int64 // the lowest id in it
	Start, End string
	Parts      []string // the days of which only a part is taken
}

// absences joins days between which the person doesn't work. Requests next to each other
// become one, because two in a row would tell that they have different reasons. days are in
// order. works says whether they work on a day.
func absences(days []Day, works func(string) bool) []Absence {
	all := []Absence{}
	for _, day := range days {
		if len(all) == 0 || !joined(all[len(all)-1].End, day.Date, works) {
			all = append(all, Absence{Request: day.Request, Start: day.Date, Parts: []string{}})
		}
		last := &all[len(all)-1]
		last.Request, last.End = min(last.Request, day.Request), day.Date
		// Hours that were divided don't always add up to a whole day.
		if day.Part < 1-1e-6 {
			last.Parts = append(last.Parts, day.Date)
		}
	}
	return all
}

func joined(from, to string, works func(string) bool) bool {
	for day := addDays(from, 1); day < to; day = addDays(day, 1) {
		if works(day) {
			return false
		}
	}
	return true
}

// clip cuts absences to the days from first to last, and drops those outside.
func clip(all []Absence, first, last string) []Absence {
	out := []Absence{}
	for _, a := range all {
		if a.End < first || a.Start > last {
			continue
		}
		a.Start, a.End = max(a.Start, first), min(a.End, last)
		parts := []string{}
		for _, day := range a.Parts {
			if first <= day && day <= last {
				parts = append(parts, day)
			}
		}
		a.Parts = parts
		out = append(out, a)
	}
	return out
}

func parse(day string) time.Time {
	at, _ := time.Parse(time.DateOnly, day)
	return at
}

func addDays(day string, n int) string { return parse(day).AddDate(0, 0, n).Format(time.DateOnly) }

// Window has the days on which people see each other's absences. Further back, one could
// count how often someone is ill.
func Window(today string) (first, last string) {
	at := parse(today)
	end := at.AddDate(1, 0, 0)
	if end.Day() != at.Day() {
		end = end.AddDate(0, 0, -end.Day()) // February 29
	}
	return addDays(today, -31), end.Format(time.DateOnly)
}
