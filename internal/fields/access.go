package fields

// TimeOff stands for someone's balances and policies. It has no value of its own, so it isn't
// in All, but access is given to it like to a field.
var TimeOff = &Field{Name: "timeOff", Group: "timeOff", Separate: true, Sensitive: true}

// Goals stands for someone's goals, with their comments. It isn't in All either.
var Goals = &Field{Name: "goals", Group: "goals", Separate: true}

// SeparateAccess are the non-All access targets shared by ForAccess and Catalog.ForAccess.
var SeparateAccess = []*Field{TimeOff, Goals}

// ForAccess are what access can be given to in the standard catalog.
func ForAccess() []*Field { return Standard().ForAccess() }
