package reviews

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The made-up people of these tests. Mei is who is reviewed.
const (
	mei, rosa, ivo, noor, ada int64 = 1, 2, 3, 4, 5
)

var called = map[int64]string{0: "-", mei: "mei", rosa: "rosa", ivo: "ivo", noor: "noor", ada: "ada"}

type scene struct {
	round  round
	choice *choice
	papers []paper
	facts  facts
	today  string
}

// year is a running round about 2026 on a day in January 2027, in which Mei has reported to Rosa
// since 2020. Everyone works here and has an account.
func year(change ...func(*scene)) *scene {
	yes, started := true, time.Now()
	s := &scene{
		round:  round{starts: "2026-01-01", ends: "2026-12-31", startedAt: &started, form: form{Overall: true, Questions: []question{{Asks: "both"}}}},
		choice: &choice{taken: &yes, self: true, manager: true, addedOn: "2027-01-02"},
		facts:  facts{jobs: map[int64][]jobRow{mei: {{starts: "2020-01-01", manager: rosa}}}, status: map[int64][]statusRow{}, hired: map[int64]string{}, account: map[int64]bool{}},
		today:  "2027-01-10",
	}
	for id := range called {
		s.facts.hired[id], s.facts.account[id] = "2020-01-01", true
	}
	for _, c := range change {
		c(s)
	}
	return s
}

func (s *scene) settle() Standing {
	return settle(&s.round, s.choice, s.papers, &s.facts, mei, s.today)
}

// tell writes a standing as "self mei, manager rosa begun, note ivo | newManager | omitted noor notHere".
func tell(s Standing) string {
	parts := []string{}
	for _, d := range s.Duties {
		one := string(d.Kind) + " " + called[d.Writer]
		if d.Done {
			one += " done"
		} else if d.Begun {
			one += " begun"
		}
		parts = append(parts, one)
	}
	text := strings.Join(parts, ", ")
	if s.Stopped {
		text += "stopped"
	}
	if !s.In {
		text += "out"
	}
	for _, a := range s.Asks {
		text += " | " + string(a)
	}
	for _, o := range s.Omitted {
		text += " | omitted " + called[o.Writer] + " " + o.Reason
	}
	return text
}

func reports(rows ...any) func(*scene) {
	return func(s *scene) {
		for i := 0; i < len(rows); i += 2 {
			s.facts.jobs[mei] = append(s.facts.jobs[mei], jobRow{starts: rows[i].(string), manager: rows[i+1].(int64)})
		}
	}
}

func only(rows ...any) func(*scene) {
	return func(s *scene) { s.facts.jobs[mei] = nil; reports(rows...)(s) }
}

func has(kind Kind, writer int64, state string) func(*scene) {
	return func(s *scene) {
		s.papers = append(s.papers, paper{kind: kind, writer: writer, done: state == "done", aside: state == "aside"})
	}
}

func chose(writer int64) func(*scene) {
	return func(s *scene) { s.choice.chosen, s.choice.writer = true, writer }
}

func gone(id int64, day string) func(*scene) {
	return func(s *scene) { s.facts.status[id] = append(s.facts.status[id], statusRow{day, true}) }
}

func back(id int64, day string) func(*scene) {
	return func(s *scene) { s.facts.status[id] = append(s.facts.status[id], statusRow{day, false}) }
}

func lacksAccount(id int64) func(*scene) { return func(s *scene) { s.facts.account[id] = false } }

func on(day string) func(*scene) { return func(s *scene) { s.today = day } }

func asDraft(s *scene) { s.round.startedAt = nil; s.choice.taken = nil; s.choice.addedOn = "" }

func asks(who string, overall bool) func(*scene) {
	return func(s *scene) { s.round.form = form{Overall: overall, Questions: []question{{Asks: who}}} }
}

func check(t *testing.T, cases map[string]struct {
	s    *scene
	want string
}) {
	t.Helper()
	for name, c := range cases {
		if got := tell(c.s.settle()); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

type cases = map[string]struct {
	s    *scene
	want string
}

func TestWriter(t *testing.T) {
	changes := map[string]struct {
		rows                 []any
		nothing, begun, done string
	}{
		"no change":                 {nil, "rosa", "manager rosa begun", "manager rosa done"},
		"before the last day":       {[]any{"2026-12-01", ivo}, "ivo, note rosa", "manager rosa begun, note ivo | newManager", "manager rosa done, note ivo"},
		"on the last day":           {[]any{"2026-12-31", ivo}, "ivo, note rosa", "manager rosa begun, note ivo | newManager", "manager rosa done, note ivo"},
		"after the last day":        {[]any{"2027-01-01", ivo}, "ivo, note rosa", "manager rosa begun | newManager", "manager rosa done"},
		"today":                     {[]any{"2027-01-10", ivo}, "ivo, note rosa", "manager rosa begun | newManager", "manager rosa done"},
		"tomorrow":                  {[]any{"2027-01-11", ivo}, "rosa", "manager rosa begun", "manager rosa done"},
		"twice":                     {[]any{"2027-01-03", ivo, "2027-01-05", noor}, "noor, note rosa", "manager rosa begun | newManager", "manager rosa done"},
		"back again":                {[]any{"2026-06-01", ivo, "2026-07-01", rosa}, "rosa", "manager rosa begun", "manager rosa done"},
		"corrected on the same day": {[]any{"2026-12-01", ivo, "2026-12-01", rosa}, "rosa", "manager rosa begun", "manager rosa done"},
		"corrected back in time":    {[]any{"2026-02-01", ivo}, "ivo", "manager rosa begun, note ivo | newManager", "manager rosa done, note ivo"},
		"nobody now":                {[]any{"2027-01-05", int64(0)}, "-", "manager rosa begun", "manager rosa done"},
	}
	all := cases{}
	for name, c := range changes {
		nothing := "self mei, manager " + c.nothing
		if c.nothing == "-" {
			nothing = "self mei, note rosa | noWriter"
		}
		all[name+", nothing begun"] = struct {
			s    *scene
			want string
		}{year(reports(c.rows...)), nothing}
		all[name+", begun"] = struct {
			s    *scene
			want string
		}{year(reports(c.rows...), has(Manager, rosa, "begun")), "self mei, " + c.begun}
		all[name+", done"] = struct {
			s    *scene
			want string
		}{year(reports(c.rows...), has(Manager, rosa, "done")), "self mei, " + c.done}
	}
	check(t, all)
}

// What somebody began is theirs again, also when the history makes them the manager again.
func TestWriterComesBack(t *testing.T) {
	check(t, cases{
		"by the history":  {year(has(Manager, rosa, "aside")), "self mei, manager rosa begun"},
		"by a choice":     {year(chose(ada), has(Manager, ada, "aside")), "self mei, manager ada begun, note rosa"},
		"somebody else's": {year(has(Manager, ivo, "aside")), "self mei, manager rosa, note ivo"},
	})
}

func TestChosenWriter(t *testing.T) {
	check(t, cases{
		"chosen":                     {year(chose(ada)), "self mei, manager ada, note rosa"},
		"a new manager":              {year(chose(ada), reports("2027-01-05", ivo)), "self mei, manager ada, note rosa"},
		"no manager":                 {year(chose(ada), only("2020-01-01", int64(0))), "self mei, manager ada"},
		"begun, and a new manager":   {year(chose(ada), has(Manager, ada, "begun"), reports("2027-01-05", ivo)), "self mei, manager ada begun, note rosa"},
		"left":                       {year(chose(ada), gone(ada, "2027-01-10")), "self mei, note rosa | writerGone"},
		"leaves tomorrow":            {year(chose(ada), gone(ada, "2027-01-11")), "self mei, manager ada, note rosa"},
		"begun and left":             {year(chose(ada), has(Manager, ada, "begun"), gone(ada, "2027-01-03")), "self mei, note rosa | writerGone"},
		"without an account":         {year(chose(ada), lacksAccount(ada)), "self mei, note rosa | writerGone"},
		"deleted":                    {year(chose(0)), "self mei, note rosa | writerGone"},
		"in a draft":                 {year(chose(ada), asDraft, func(s *scene) { s.choice.single = new(bool); *s.choice.single = true }), "self mei, manager ada, note rosa"},
		"the manager began and left": {year(has(Manager, rosa, "begun"), gone(rosa, "2027-01-03"), reports("2027-01-03", ivo)), "self mei | writerGone | omitted rosa notHere"},
		"done and left":              {year(has(Manager, rosa, "done"), gone(rosa, "2027-01-03"), reports("2027-01-03", ivo)), "self mei, manager rosa done"},
		"done and deleted":           {year(has(Manager, 0, "done"), reports("2027-01-03", ivo)), "self mei, manager - done, note rosa"},
		"begun and deleted":          {year(has(Manager, 0, "begun"), reports("2020-01-01", ivo)), "self mei, note ivo | writerGone"},
	})
}

func TestNotes(t *testing.T) {
	check(t, cases{
		"89 days":                   {year(only("2020-01-01", ivo, "2026-03-31", rosa)), "self mei, manager rosa"},
		"90 days":                   {year(only("2020-01-01", ivo, "2026-04-01", rosa)), "self mei, manager rosa, note ivo"},
		"45 and 45":                 {year(only("2020-01-01", ivo, "2026-02-15", rosa, "2026-05-01", ivo, "2026-06-15", rosa)), "self mei, manager rosa, note ivo"},
		"45 and 44":                 {year(only("2020-01-01", ivo, "2026-02-15", rosa, "2026-05-01", ivo, "2026-06-14", rosa)), "self mei, manager rosa"},
		"only the last day":         {year(reports("2026-12-31", ivo, "2027-01-01", rosa)), "self mei, manager rosa, note ivo"},
		"two of them, first first":  {year(only("2026-01-01", noor, "2026-05-01", ivo, "2026-10-01", rosa)), "self mei, manager rosa, note noor, note ivo"},
		"the period goes on":        {year(on("2026-04-10"), only("2026-01-01", ivo, "2026-04-01", rosa)), "self mei, manager rosa, note ivo"},
		"the period goes on, short": {year(on("2026-04-10"), only("2026-01-05", ivo, "2026-04-01", rosa)), "self mei, manager rosa"},
		"the period hasn't begun":   {year(on("2025-12-01"), only("2020-01-01", ivo, "2025-11-30", rosa)), "self mei, manager rosa"},
		"left":                      {year(reports("2026-12-01", ivo), gone(rosa, "2026-12-01")), "self mei, manager ivo | omitted rosa notHere"},
		"without an account":        {year(reports("2026-12-01", ivo), lacksAccount(rosa)), "self mei, manager ivo | omitted rosa noAccount"},
		"begun, then the manager":   {year(reports("2026-06-01", ivo), has(Note, ivo, "begun")), "self mei, manager ivo, note rosa, note ivo begun"},
		"begun, and not enough days after a correction": {year(has(Note, noor, "begun")), "self mei, manager rosa, note noor begun"},
		"done and left":                       {year(has(Note, noor, "done"), gone(noor, "2027-01-04")), "self mei, manager rosa, note noor done"},
		"two done by people who were deleted": {year(has(Note, 0, "done"), has(Note, 0, "done"), has(Note, 0, "begun")), "self mei, manager rosa, note - done, note - done"},
		"set aside":                           {year(reports("2027-01-03", ivo), has(Manager, rosa, "aside"), has(Manager, ivo, "begun")), "self mei, manager ivo begun, note rosa"},
		"set aside, never managed":            {year(has(Manager, ada, "aside")), "self mei, manager rosa, note ada"},
		"set aside, only a self-review":       {year(has(Manager, rosa, "aside"), func(s *scene) { s.choice.manager = false }), "self mei, note rosa"},
		"only a self-review":                  {year(reports("2026-12-01", ivo), func(s *scene) { s.choice.manager = false }), "self mei"},
		"set aside and left":                  {year(reports("2027-01-03", ivo), has(Manager, rosa, "aside"), gone(rosa, "2027-01-04")), "self mei, manager ivo | omitted rosa notHere"},
		"a form for the person":               {year(asks("self", false), reports("2026-12-01", ivo)), "self mei"},
	})
}

func TestAsks(t *testing.T) {
	kept := func(id int64) func(*scene) { return func(s *scene) { s.choice.keptFor = id } }
	check(t, cases{
		"no manager":                    {year(only()), "self mei | noWriter"},
		"a manager without an account":  {year(lacksAccount(rosa)), "self mei | noWriter | omitted rosa noAccount"},
		"a manager who left":            {year(gone(rosa, "2026-11-01")), "self mei | noWriter | omitted rosa notHere"},
		"a manager hired tomorrow":      {year(func(s *scene) { s.facts.hired[rosa] = "2027-01-11" }), "self mei | noWriter | omitted rosa notHere"},
		"without an account":            {year(lacksAccount(mei)), "manager rosa | noAccount"},
		"neither":                       {year(lacksAccount(mei), only()), " | noAccount | noWriter"},
		"without an account, but done":  {year(lacksAccount(mei), has(Self, mei, "done")), "self mei done, manager rosa"},
		"only for the person":           {year(asks("self", false), only()), "self mei"},
		"only for the manager":          {year(asks("manager", false), lacksAccount(mei)), "manager rosa"},
		"only a rating":                 {year(asks("self", true), func(s *scene) { s.choice.self = false }), "manager rosa"},
		"nothing left":                  {year(asks("self", false), func(s *scene) { s.choice.self = false }), " | nothing"},
		"kept":                          {year(has(Manager, rosa, "begun"), reports("2027-01-03", ivo), kept(ivo)), "self mei, manager rosa begun"},
		"kept, and a third manager":     {year(has(Manager, rosa, "begun"), reports("2027-01-03", ivo, "2027-01-05", noor), kept(ivo)), "self mei, manager rosa begun | newManager"},
		"a new manager without account": {year(has(Manager, rosa, "begun"), reports("2027-01-03", ivo), lacksAccount(ivo)), "self mei, manager rosa begun"},
		"no manager in a draft":         {year(asDraft, only()), "self mei | noWriter"},
	})
	two := year(only("2020-01-01", rosa))
	two.facts.jobs[rosa] = []jobRow{{starts: "2020-01-01", manager: mei}}
	if got := tell(settle(&two.round, two.choice, nil, &two.facts, rosa, two.today)); got != "self rosa, manager mei" {
		t.Errorf("two who report to each other: %s", got)
	}
}

func TestStopped(t *testing.T) {
	goesOn := func(day string) func(*scene) { return func(s *scene) { s.choice.returnedFor = day } }
	check(t, cases{
		"left":                      {year(gone(mei, "2027-01-05"), has(Self, mei, "begun")), "stopped"},
		"leaves today":              {year(gone(mei, "2027-01-10")), "stopped"},
		"leaves next month":         {year(gone(mei, "2027-02-10")), "self mei, manager rosa"},
		"corrected on the same day": {year(gone(mei, "2027-01-05"), back(mei, "2027-01-05")), "self mei, manager rosa"},
		"hired again":               {year(gone(mei, "2027-01-05"), back(mei, "2027-01-08")), "stopped | returned"},
		"hired again, leaves later": {year(gone(mei, "2027-01-05"), back(mei, "2027-01-08"), gone(mei, "2027-03-01")), "stopped | returned"},
		"hired again tomorrow":      {year(gone(mei, "2027-01-05"), back(mei, "2027-01-11")), "stopped"},
		"goes on":                   {year(gone(mei, "2027-01-05"), back(mei, "2027-01-07"), goesOn("2027-01-05")), "self mei, manager rosa"},
		"left twice":                {year(gone(mei, "2027-01-03"), back(mei, "2027-01-04"), gone(mei, "2027-01-06"), back(mei, "2027-01-08"), goesOn("2027-01-03")), "stopped | returned"},
		"had left before the start": {year(gone(mei, "2025-01-03"), back(mei, "2026-01-04")), "self mei, manager rosa"},
		"taken out":                 {year(func(s *scene) { s.choice.taken = new(bool); s.choice.askedOn = "2027-01-04" }, has(Self, mei, "begun")), "out"},
		"left, without an account":  {year(gone(mei, "2027-01-05"), lacksAccount(mei), only()), "stopped"},
	})
}

func TestChosenPeople(t *testing.T) {
	at := func(starts string, department, location int64) func(*scene) {
		return func(s *scene) {
			s.facts.jobs[mei] = append(s.facts.jobs[mei], jobRow{starts: starts, manager: rosa, department: department, location: location})
		}
	}
	where := func(departments, locations []int64) func(*scene) {
		return func(s *scene) { s.round.places = places{Departments: departments, Locations: locations} }
	}
	hiredBy := func(day string) func(*scene) { return func(s *scene) { s.round.hiredBy = &day } }
	single := func(yes bool) func(*scene) { return func(s *scene) { s.choice.single = &yes } }
	none := func(s *scene) { s.choice = nil }
	leftOut := func(day string) func(*scene) {
		return func(s *scene) { s.choice.taken, s.choice.addedOn, s.choice.askedOn = new(bool), "", day }
	}
	const in = "self mei, manager rosa"
	two, one := []int64{7, 8}, []int64{9}
	check(t, cases{
		"everyone":                   {year(asDraft), in},
		"without a choice":           {year(asDraft, none), in},
		"either department":          {year(asDraft, at("2020-01-01", 8, 0), where(two, nil)), in},
		"another department":         {year(asDraft, at("2020-01-01", 6, 0), where(two, nil)), "out"},
		"no department":              {year(asDraft, where(two, nil)), "out"},
		"department and location":    {year(asDraft, at("2020-01-01", 7, 9), where(two, one)), in},
		"department, other location": {year(asDraft, at("2020-01-01", 7, 5), where(two, one)), "out"},
		"moves tomorrow":             {year(asDraft, at("2027-01-11", 7, 0), where(two, nil)), "out"},
		"hired on the day":           {year(asDraft, hiredBy("2020-01-01")), in},
		"hired after it":             {year(asDraft, hiredBy("2019-12-31")), "out"},
		"hired on no known day":      {year(asDraft, hiredBy("2019-12-31"), func(s *scene) { s.facts.hired[mei] = "" }), in},
		"hired after it, but added":  {year(asDraft, hiredBy("2019-12-31"), single(true)), in},
		"taken out":                  {year(asDraft, single(false)), "out"},
		"added, but left":            {year(asDraft, single(true), gone(mei, "2026-12-01")), "out"},
		"not hired yet":              {year(asDraft, func(s *scene) { s.facts.hired[mei] = "2027-01-11" }), "out"},

		"joined":                          {year(none), "out | joined"},
		"joined, hired after the day":     {year(none, hiredBy("2019-12-31")), "out | joined"},
		"not hired yet, running":          {year(none, func(s *scene) { s.facts.hired[mei] = "2027-01-11" }), "out"},
		"moved into the department":       {year(none, at("2027-01-05", 7, 0), where(two, nil)), "out | joined"},
		"in another department":           {year(none, at("2027-01-05", 6, 0), where(two, nil)), "out"},
		"left out":                        {year(leftOut("2027-01-04")), "out"},
		"left out, moves away and back":   {year(leftOut("2027-01-04"), at("2020-01-01", 7, 0), at("2027-01-05", 6, 0), at("2027-01-08", 8, 0), where(two, nil)), "out | joined"},
		"left out, moves between the two": {year(leftOut("2027-01-04"), at("2020-01-01", 7, 0), at("2027-01-05", 8, 0), where(two, nil)), "out"},
		"left out, hired again":           {year(leftOut("2027-01-02"), gone(mei, "2027-01-03"), back(mei, "2027-01-08")), "out | joined"},
		"moved away, still in it":         {year(at("2027-01-05", 6, 0), where(two, nil)), in},
	})
}

func TestSeen(t *testing.T) {
	all := map[string]string{}
	for name, s := range map[string]*scene{
		"plain": year(), "chosen": year(chose(ada)), "chosen the same": year(chose(rosa)), "nobody knows": year(func(s *scene) { s.choice = nil }), "begun": year(has(Manager, rosa, "begun")), "new manager": year(has(Manager, rosa, "begun"), reports("2027-01-03", ivo)),
		"third": year(has(Manager, rosa, "begun"), reports("2027-01-03", noor)), "omitted": year(reports("2026-12-01", ivo), lacksAccount(rosa)), "without": year(reports("2026-12-01", ivo), gone(rosa, "2026-12-02")),
	} {
		got := s.settle().seen(s.choice)
		if all[got] != "" {
			t.Errorf("%s and %s look the same", name, all[got])
		}
		if all[got] = name; got != s.settle().seen(s.choice) {
			t.Errorf("%s isn't stable", name)
		}
	}
}

func TestSettleOpen(t *testing.T) {
	t.Parallel()
	yes := true
	started := time.Now()
	r := &round{starts: "2026-01-01", ends: "2026-12-31", startedAt: &started, form: form{Questions: []question{{Asks: "both", Kind: "text"}}}}
	f := &facts{jobs: map[int64][]jobRow{1: {{starts: "2025-01-01", manager: 2}, {starts: "2026-06-01", manager: 3}}}, status: map[int64][]statusRow{},
		hired: map[int64]string{1: "2025-01-01", 2: "2020-01-01", 3: "2020-01-01"}, account: map[int64]bool{1: true, 2: true, 3: true}}
	c := &choice{taken: &yes, self: true, manager: true, opened: true}
	papers := []paper{{1, Self, 1, true, false}, {2, Manager, 2, true, false}, {3, Manager, 3, false, true}, {4, Note, 5, true, false}, {5, Note, 6, false, false}}
	want := []Duty{{Self, 1, true, true}, {Manager, 2, true, true}, {Note, 5, true, true}}
	for what, change := range map[string]func(){
		"a new manager":     func() {},
		"a deleted manager": func() { f.jobs[1][1].manager = 0 },
		"a deleted writer":  func() { papers[1].writer, want[1].Writer = 0, 0 },
		"no account":        func() { f.account[1] = false },
	} {
		change()
		got := settle(r, c, papers, f, 1, "2026-06-20")
		if !got.In || !got.Opened || got.Stopped || len(got.Asks) > 0 || !slices.Equal(got.Duties, want) {
			t.Errorf("%s: %+v, want %v", what, got, want)
		}
	}
	f.status[1] = []statusRow{{"2026-06-19", true}}
	if got := settle(r, c, papers, f, 1, "2026-06-20"); !got.Stopped || !slices.Equal(got.Duties, want) {
		t.Errorf("somebody who left: %+v", got)
	}
}
