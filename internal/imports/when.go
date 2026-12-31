package imports

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/web/src/locales"
)

// dayOf are the tables that a target of our own has the day for.
var dayOf = map[string]string{jobDate: "jobInfo", payDate: "compensation", statusDate: "employmentStatus"}

// byWhen are the fields that when reads, because they belong together.
var byWhen = []string{"status", "terminationDate", "employmentHistoryStatus"}

// withEnd are the values that belong to the end of an employment.
var withEnd = []string{"terminationType", "terminationReason", "employmentStatusComment"}

// plan is what is to be written about a person.
type plan struct {
	id   int64 // 0 is someone new
	body map[string]any
	// kept are custom fields with choices as they are stored, by the field's id.
	kept map[int]*string
	// days are when the rows of tables start, and look when to compare before and after.
	days, look map[string]string
	// ends is the last day, if the line has one. With ending, it needs a row of its own.
	ends, ending string
	// first is what the preview says about the status before the last day, if that is written too.
	first []Change
}

// end takes what belongs to the end out of the body, if that has a row of its own.
func (pl *plan) end() map[string]any {
	if pl.ending == "" {
		return nil
	}
	end := map[string]any{"employmentHistoryStatus": pl.ending}
	for _, name := range withEnd {
		if value, ok := pl.body[name]; ok {
			end[name] = value
			delete(pl.body, name)
		}
	}
	return end
}

// done is what the managers need to know about a line.
type done struct {
	id int64
	// day is when the job starts, and job the row that this import added on that day.
	day string
	job int64
	// about is who the line and its changes are about, for the digest.
	about []string
}

// stateWords are what "Active" and "Inactive" are called, in lower case.
var stateWords = sync.OnceValue(func() map[string]string {
	all := map[string]string{}
	for _, state := range fields.Find("status").Options {
		all[strings.ToLower(state)] = state
		for _, l := range locales.Languages() {
			all[strings.ToLower(mail.Translate(l.Code, "choice."+state))] = state
		}
	}
	return all
})

func (r *running) endsWith(status string) bool {
	return slices.ContainsFunc(r.options["employmentHistoryStatus"], func(o option) bool { return o.ends && strings.EqualFold(o.name, status) })
}

// ended is the status for someone of whom only the last day is known, or "".
func (r *running) ended() string {
	name := ""
	for _, o := range r.options["employmentHistoryStatus"] {
		if o.ends && !o.archived && (name == "" || o.name == "Terminated") {
			name = o.name
		}
	}
	return name
}

// state reads the employment on a day.
func (r *running) state(ctx context.Context, tx pgx.Tx, id int64, day string) (status, employment, end string, err error) {
	names := []string{"status", "employmentHistoryStatus", "terminationDate"}
	var wanted []*fields.Field
	for _, name := range names {
		wanted = append(wanted, fields.Find(name))
	}
	found, err := employees.LoadAll(ctx, tx, day, wanted, []int64{id})
	if err != nil || len(found) == 0 {
		return "", "", "", err
	}
	text := func(name string) string {
		if value := found[0].Values[name]; value != nil {
			return *value
		}
		return ""
	}
	return text(names[0]), text(names[1]), text(names[2]), nil
}

// endedOn says whether a day is the last one that somebody has, and no other one counts now.
func (r *running) endedOn(ctx context.Context, tx pgx.Tx, id int64, day string) (bool, error) {
	_, _, end, err := r.state(ctx, tx, id, day)
	if err != nil || end != day {
		return false, err
	}
	_, _, now, err := r.state(ctx, tx, id, max(day, r.v.Today))
	return now == day || now == "", err
}

// when finds out from what day the values of a line count, and whether the person left.
func (r *running) when(ctx context.Context, line Line, pl *plan) (problems []Problem, err error) {
	wrong := func(field, code string) {
		problems = append(problems, Problem{field, code, r.cell(line, field)})
	}
	day := func(target string) string {
		text := r.cell(line, target)
		if text == "" {
			return ""
		}
		day, problem := r.readDay(target, text)
		if problem != "" {
			wrong(target, problem)
		}
		return day
	}
	// For someone new it is the hire date, as when adding a person by hand. For others it is the
	// day that was chosen, but not before they started.
	base, hired := r.v.Today, ""
	if text := r.cell(line, "hireDate"); text != "" {
		hired, _ = r.readDay("hireDate", text) // What is wrong with it is said with the other fields.
	}
	if pl.id != 0 {
		if hired == "" {
			hired = r.people.byID[pl.id].hired
		}
		base = max(r.c.Day, hired)
	} else if hired != "" {
		base = hired
	}
	for _, t := range fields.Tables {
		pl.days[t.Name], pl.look[t.Name] = base, base
	}
	for _, target := range []string{jobDate, payDate} {
		if day := day(target); day != "" {
			pl.days[dayOf[target]], pl.look[dayOf[target]] = day, day
		}
	}

	_, hasState := r.at["status"]
	_, hasEnd := r.at["terminationDate"]
	_, hasStatus := r.at["employmentHistoryStatus"]
	if !hasState && !hasEnd && !hasStatus {
		return problems, nil
	}
	const table = "employmentStatus"
	starts, ends := day(statusDate), day("terminationDate")
	if starts != "" {
		pl.days[table], pl.look[table] = starts, starts
	}
	state, statusNow := "", ""
	if pl.id != 0 {
		if state, statusNow, _, err = r.state(ctx, r.tx, pl.id, base); err != nil {
			return nil, err
		}
	}
	word := r.cell(line, "status")
	if word != "" {
		if word = stateWords()[strings.ToLower(word)]; word == "" {
			wrong("status", "wrong")
		}
	}
	status := r.cell(line, "employmentHistoryStatus")
	if status != "" && !strings.EqualFold(status, statusNow) {
		name, problem, err := r.choice(ctx, r.v.Catalog.Find("employmentHistoryStatus"), status)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			wrong("employmentHistoryStatus", problem)
		}
		status = name
	}
	if len(problems) > 0 {
		return problems, nil
	}

	end := func(name, day string) error {
		pl.ends = day
		pl.look[table] = day
		if pl.id != 0 {
			// Whoever has this last day already keeps the status that goes with it.
			_, has, _, err := r.state(ctx, r.tx, pl.id, day)
			if err != nil {
				return err
			}
			if ok, err := r.endedOn(ctx, r.tx, pl.id, day); err != nil {
				return err
			} else if ok && (r.cell(line, "employmentHistoryStatus") == "" || !r.endsWith(status) || strings.EqualFold(has, name)) {
				pl.days[table] = day
				return nil
			}
		}
		before := base
		if starts != "" {
			before = starts
		}
		if status != "" && !r.endsWith(status) && (pl.id == 0 || starts != "") && before < day {
			pl.body["employmentHistoryStatus"], pl.ending = status, name
			has := ""
			if pl.id != 0 {
				var err error
				if _, has, _, err = r.state(ctx, r.tx, pl.id, before); err != nil {
					return err
				}
			}
			if !strings.EqualFold(has, status) {
				first := Change{"employmentHistoryStatus", nil, &status}
				if has != "" {
					first.From = &has
				}
				pl.first = []Change{first}
				if starts != "" {
					pl.first = append(pl.first, Change{statusDate, nil, &starts})
				}
			}
			return nil
		}
		pl.body["employmentHistoryStatus"], pl.days[table] = name, day
		return nil
	}
	switch {
	case status != "" && r.endsWith(status):
		if ends == "" {
			ends = starts
		}
		if ends != "" {
			return problems, end(status, ends)
		}
		if !strings.EqualFold(status, statusNow) {
			wrong("employmentHistoryStatus", "leftSince")
		}
	case ends != "":
		if name := r.ended(); name != "" {
			return problems, end(name, ends)
		}
		wrong("terminationDate", "wrong")
	case word == "Inactive" && (state != "Inactive" || status != ""):
		wrong("status", "leftSince")
	case status != "":
		if starts != "" || !strings.EqualFold(status, statusNow) {
			pl.body["employmentHistoryStatus"] = status
		}
	case word == "Active" && state == "Inactive":
		wrong("status", "backSince")
	}
	return problems, nil
}
