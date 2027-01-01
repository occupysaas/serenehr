package reviews

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Everybody who could ask, against every text in every state. What isn't listed may not be read.
func TestMayRead(t *testing.T) {
	t.Parallel()
	const person, writer, early, aside, later, stranger int64 = 1, 2, 3, 4, 5, 6
	readers := map[string]reader{
		"person": {employee: person, here: true}, "writer": {employee: writer, here: true, writes: true}, "early": {employee: early, here: true},
		"aside": {employee: aside, here: true}, "aside with the role": {employee: aside, here: true, role: true},
		"later": {employee: later, here: true}, "later with the role": {employee: later, here: true, role: true},
		"stranger": {employee: stranger, here: true}, "HR": {employee: stranger, here: true, role: true}, "administrator": {role: true}, "account": {},
		"person who left": {employee: person}, "writer who left": {employee: writer, writes: true}, "early who left": {employee: early},
	}
	papers := map[string]paper{
		"self draft": {kind: Self, writer: person}, "self": {kind: Self, writer: person, done: true},
		"manager draft": {kind: Manager, writer: writer}, "manager": {kind: Manager, writer: writer, done: true},
		"note draft": {kind: Note, writer: early}, "note": {kind: Note, writer: early, done: true},
		"set aside": {kind: Manager, writer: aside, aside: true}, "set aside when final": {kind: Manager, writer: aside, done: true, aside: true},
		"draft of a deleted one": {kind: Manager}, "note of a deleted one": {kind: Note, done: true},
	}
	check := func(when string, c *choice, want map[string]string) {
		t.Helper()
		for name, x := range readers {
			got := []string{}
			for what, p := range papers {
				if mayRead(x, person, p, c) {
					got = append(got, what)
				}
			}
			slices.Sort(got)
			if fmt.Sprint(strings.Join(got, ", ")) != want[name] {
				t.Errorf("%s, %s reads %q, want %q", when, name, strings.Join(got, ", "), want[name])
			}
		}
	}
	shut := map[string]string{
		"person": "self, self draft", "writer": "manager, manager draft, note, note of a deleted one", "early": "note, note draft",
		"aside": "set aside, set aside when final", "aside with the role": "set aside, set aside when final",
	}
	check("without a row", nil, shut)
	check("before it is open", &choice{}, shut)
	const all = "manager, note, note of a deleted one, self"
	check("open", &choice{opened: true, openedTo: writer}, map[string]string{
		"person": "manager, self, self draft", "writer": "manager, manager draft, note, note of a deleted one, self", "early": "note, note draft",
		"aside": "set aside, set aside when final", "aside with the role": "manager, note, note of a deleted one, self, set aside, set aside when final",
		"later with the role": all, "HR": all, "administrator": all,
	})
	// Nobody is the manager. That isn't the same as an account without an employee.
	check("open for nobody", &choice{opened: true}, map[string]string{
		"person": "manager, self, self draft", "writer": "manager, manager draft", "early": "note, note draft",
		"aside": "set aside, set aside when final", "aside with the role": "manager, note, note of a deleted one, self, set aside, set aside when final",
		"later with the role": all, "HR": all, "administrator": all,
	})
}
