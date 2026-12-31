package jobs

import (
	"slices"

	"github.com/occupysaas/serenehr/internal/access"
)

// Rights are what someone may do with an opening.
type Rights struct {
	See bool `json:"-"`
	// Confirm is to say that the company is still hiring.
	Confirm bool `json:"confirm"`
	// Edit is for what applicants read, and the internal code.
	Edit bool `json:"edit"`
	// Pause is to put it on hold or mark it filled.
	Pause bool `json:"pause"`
	// Manage is everything else, such as publishing and who is on the team.
	Manage bool `json:"manage"`
}

// manages says whether the viewer may do everything with all openings.
func manages(v *access.Viewer) bool { return v.May(access.ManageJobs) && !v.Away() }

// member is the viewer as someone on a hiring team, or 0 for whoever isn't here.
func member(v *access.Viewer) int64 {
	if v.NotHere() {
		return 0
	}
	return v.Employee
}

func may(v *access.Viewer, o *opening) Rights {
	if manages(v) {
		return Rights{true, true, true, true, true}
	}
	me := member(v)
	if me == 0 || o.deleted {
		return Rights{}
	}
	if o.lead != nil && *o.lead == me {
		return Rights{See: true, Confirm: true, Edit: true, Pause: true}
	}
	on := slices.Contains(o.team, me)
	return Rights{See: on, Confirm: on}
}
