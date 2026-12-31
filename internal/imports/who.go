package imports

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
)

// someone is what a person can be found by.
type someone struct {
	id                                   int64
	number, email, first, last, nickname string
	hired                                string
}

func (p *someone) name() string { return p.first + " " + p.last }

// index finds people. It has everyone who is here, and who was added by this import.
type index struct {
	byID     map[int64]*someone
	byNumber map[string]int64
	byEmail  map[string]int64
	// taken are the names of who was here before the import, in lower case.
	taken map[string]bool
}

const readSomeone = `SELECT id, coalesce(employee_number, ''), coalesce(work_email, ''), first_name, last_name, coalesce(preferred_name, ''),
	coalesce(to_char(hire_date, 'YYYY-MM-DD'), '') FROM employees`

func readPeople(rows pgx.Rows) ([]*someone, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*someone, error) {
		var p someone
		return &p, row.Scan(&p.id, &p.number, &p.email, &p.first, &p.last, &p.nickname, &p.hired)
	})
}

func loadIndex(ctx context.Context, tx pgx.Tx) (index, error) {
	x := index{map[int64]*someone{}, map[string]int64{}, map[string]int64{}, map[string]bool{}}
	rows, err := tx.Query(ctx, readSomeone)
	if err != nil {
		return x, err
	}
	all, err := readPeople(rows)
	for _, p := range all {
		x.add(p)
		x.taken[strings.ToLower(p.name())] = true
		if p.nickname != "" {
			x.taken[strings.ToLower(p.nickname+" "+p.last)] = true
		}
	}
	return x, err
}

func (x *index) add(p *someone) {
	x.byID[p.id] = p
	if p.number != "" {
		x.byNumber[p.number] = p.id
	}
	if p.email != "" {
		x.byEmail[strings.ToLower(p.email)] = p.id
	}
}

// reload notes what a person is found by now.
func (x *index) reload(ctx context.Context, tx pgx.Tx, id int64, lookup *fields.ValueLookup) error {
	rows, err := tx.Query(ctx, readSomeone+" WHERE id = $1", id)
	if err != nil {
		return err
	}
	all, err := readPeople(rows)
	if err != nil {
		return err
	}
	if old := x.byID[id]; old != nil {
		if x.byNumber[old.number] == id {
			delete(x.byNumber, old.number)
		}
		if email := strings.ToLower(old.email); x.byEmail[email] == id {
			delete(x.byEmail, email)
		}
	}
	for _, p := range all {
		x.add(p)
		lookup.Employees[itoa(id)] = shownName(p)
	}
	return nil
}

// find returns who is meant by an employee number, a work email or a name, tried in this order.
// A name must be the one of a single person.
func (x *index) find(text string) (id int64, problem string) {
	if id := x.byNumber[text]; id != 0 {
		return id, ""
	}
	if id := x.byEmail[strings.ToLower(text)]; id != 0 {
		return id, ""
	}
	if last, first, ok := strings.Cut(text, ","); ok {
		text = strings.TrimSpace(first) + " " + strings.TrimSpace(last)
	}
	for _, p := range x.byID {
		if strings.EqualFold(text, p.name()) || p.nickname != "" && strings.EqualFold(text, p.nickname+" "+p.last) {
			if id != 0 {
				return 0, "several"
			}
			id = p.id
		}
	}
	if id == 0 {
		return 0, "nobody"
	}
	return id, ""
}

// who is the person of a line: an employee, someone new if id is 0, or a problem.
type who struct {
	id      int64
	problem *Problem
}

// who finds the people of all lines.
func (r *running) who() []who {
	all := make([]who, len(r.t.Lines))
	// Lines about the same person: by the employee, or for who is new by number and email.
	lines := map[any][]int{}
	type newNumber string
	type newEmail string
	for i, line := range r.t.Lines {
		number, email := r.cell(line, "employeeNumber"), r.cell(line, "workEmail")
		byNumber, byEmail := r.people.byNumber[number], r.people.byEmail[strings.ToLower(email)]
		w := &all[i]
		switch {
		case number == "" && email == "":
			w.problem = &Problem{"employeeNumber", "noKey", ""}
			continue
		case byNumber != 0 && byEmail != 0 && byNumber != byEmail:
			w.id, w.problem = byNumber, &Problem{"workEmail", "twoPeople", email}
			continue
		case byNumber != 0:
			w.id = byNumber
		case byEmail != 0:
			w.id = byEmail
			if has := r.people.byID[byEmail].number; number != "" && has != "" {
				w.problem = &Problem{"employeeNumber", "otherNumber", number}
				continue
			}
		}
		if w.id != 0 {
			lines[w.id] = append(lines[w.id], i)
		}
		if number != "" {
			lines[newNumber(number)] = append(lines[newNumber(number)], i)
		}
		if email != "" {
			key := newEmail(strings.ToLower(email))
			lines[key] = append(lines[key], i)
		}
	}
	for key, those := range lines {
		if len(those) < 2 {
			continue
		}
		for _, i := range those {
			number, email := r.cell(r.t.Lines[i], "employeeNumber"), r.cell(r.t.Lines[i], "workEmail")
			_, isEmail := key.(newEmail)
			problem := &Problem{"employeeNumber", "twice", number}
			if number == "" || isEmail {
				problem = &Problem{"workEmail", "twice", email}
			}
			// A line can be there twice for both reasons. The number comes first.
			if all[i].problem == nil || problem.Field == "employeeNumber" {
				all[i].problem = problem
			}
		}
	}
	return all
}
