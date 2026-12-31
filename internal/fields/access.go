package fields

// TimeOff stands for someone's balances and policies. It has no value of its own, so it isn't
// in All, but access is given to it like to a field.
var TimeOff = &Field{Name: "timeOff", Group: "timeOff", Separate: true, Sensitive: true}

// Goals stands for someone's goals, with their comments. It isn't in All either.
var Goals = &Field{Name: "goals", Group: "goals", Separate: true}

// ForAccess are what access can be given to.
func ForAccess() []*Field {
	var all []*Field
	for _, f := range All {
		// Access to what is made of other fields follows from those.
		if len(f.Needs) == 0 {
			all = append(all, f)
		}
	}
	return append(all, TimeOff, Goals)
}
