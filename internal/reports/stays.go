package reports

// change is a row of someone's employment status: what counts from a day on.
type change struct {
	day string
	// ends says that the person doesn't work here from that day.
	ends bool
	// row is where it is in the rows that it came from.
	row int
}

// stay is a time in which someone works here. Without from it is always, and without to it
// goes on. to is the first day without the person.
type stay struct {
	from, to string
	// row is the one that ends it.
	row int
}

func (s stay) on(day string) bool { return s.from <= day && (s.to == "" || day < s.to) }

// stays finds when someone works here. rows are in order. Days are empty if they aren't known.
//
// The day of hire is the start, whenever the status was entered. If employment ended before it,
// it belongs to the time after that, and the first time starts with the original day of hire
// or the first status.
func stays(hired, original string, rows []change) []stay {
	// Of two rows with the same day, the later one counts.
	var all []change
	for _, r := range rows {
		if n := len(all); n > 0 && all[n-1].day == r.day {
			all[n-1] = r
		} else {
			all = append(all, r)
		}
	}
	// left is the last time that employment ended before the day of hire.
	left := ""
	for _, r := range all {
		if r.ends && r.day <= hired && r.day > original {
			left = r.day
		}
	}
	first := hired
	if left != "" && left < hired || hired == "" {
		first = original
		if first == "" && len(all) > 0 && !all[0].ends {
			first = all[0].day
		}
	}
	var found []stay
	now, here := stay{from: first}, true
	for i, r := range all {
		switch {
		case r.ends && here:
			now.to, now.row, here = r.day, r.row, false
			// Whoever was to start and didn't was never here.
			if now.from < now.to {
				found = append(found, now)
			}
		case !r.ends && !here:
			now, here = stay{from: r.day}, true
			// The status can be entered before the day on which someone comes back.
			next := ""
			for _, later := range all[i:] {
				if later.ends {
					next = later.day
					break
				}
			}
			if hired > r.day && (next == "" || hired < next) {
				now.from = hired
			}
		}
	}
	if here {
		found = append(found, now)
	}
	return found
}
