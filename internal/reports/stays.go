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
// or the first status. Without either nobody was here before: they were to come and didn't.
func stays(hired, original string, rows []change) []stay {
	// left is the last time that employment ended before the day of hire, or on it for
	// someone who worked here until then.
	left, worked := "", original != "" && original < hired
	for _, r := range rows {
		if r.ends && r.day > original && (r.day < hired || r.day == hired && worked) {
			left = r.day
		}
		worked = worked || !r.ends && r.day < hired
	}
	// Of two rows with the same day, the later one counts. Only who ended and was hired again
	// on that day has both.
	var all []change
	for _, r := range rows {
		if n := len(all); n > 0 && all[n-1].day == r.day && !(all[n-1].ends && !r.ends && r.day == left && left == hired) {
			all[n-1] = r
		} else {
			all = append(all, r)
		}
	}
	first, here := hired, true
	if left != "" || hired == "" {
		first = original
		if first == "" && len(all) > 0 && !all[0].ends {
			first = all[0].day
		}
		here = left == "" || first != ""
	}
	var found []stay
	now := stay{from: first}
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
