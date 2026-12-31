package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const reportsPath = "/api/serenehr/1/reports"

// staff is a crew on 2026-06-15, all hired on 2020-01-01: Rosa leads Mei and Omar, Mei leads
// Noa, and Lena leads Ben. Lena is HR, Rosa and Mei are only managers, and Jonas has nobody.
func newStaff(t *testing.T) *crew {
	t.Helper()
	o := newCrew(t)
	o.exec("INSERT INTO role_members SELECT r.id, u.id FROM roles r, users u WHERE r.name = 'HR' AND u.email = 'lena@example.com'")
	return o
}

// ends says that someone doesn't work here from a day on.
func (o *office) ends(id, day, more string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"`+day+`","employmentStatus":"Terminated"`+more+`}`)
}

func (o *office) returns(id, day string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"`+day+`","employmentStatus":"Full-Time"}`)
}

// heads is a headcount: the total, those left out, and the groups.
func heads(c *client, query string) string {
	c.site.t.Helper()
	got := c.want(200, "GET", reportsPath+"/headcount?"+query, "")
	text := fmt.Sprintf("%v-%v", got.at("total"), got.at("leftOut"))
	for _, g := range got.at("groups").([]any) {
		g := g.(map[string]any)
		text += fmt.Sprintf(" %v:%v", g["name"], g["count"])
	}
	return text
}

func TestHeadcount(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	equal(t, "everyone", heads(o.ada, ""), "7-0")
	equal(t, "HR", heads(o.lena, ""), "7-0")
	equal(t, "Rosa and those below her", heads(o.rosa, ""), "4-0")
	equal(t, "Mei and Noa", heads(o.meiC, ""), "2-0")
	for _, path := range []string{"/headcount", "/joiners?from=2020-01-01&to=2020-02-01", "/leavers?from=2020-01-01&to=2020-02-01"} {
		o.jonas.want(403, "GET", reportsPath+path, "")
		o.anonymous().want(401, "GET", reportsPath+path, "")
	}
	equal(t, "Rosa's own access", o.rosa.want(200, "GET", "/api/serenehr/1/access", "").at("reports"), true)
	equal(t, "Jonas's own access", o.jonas.want(200, "GET", "/api/serenehr/1/access", "").at("reports"), false)

	// Mei came to the workshop in 2021, and Omar goes there today.
	equal(t, "departments", heads(o.ada, "by=department"), "7-0 <nil>:5 Workshop:2")
	equal(t, "before Mei came to it", heads(o.ada, "by=department&day=2020-12-31"), "7-0 <nil>:6 Workshop:1")
	o.ada.want(200, "POST", people+"/"+o.omar+"/tables/jobInfo", `{"date":"2026-06-15","department":"Shop","reportsTo":"`+o.boss+`"}`)
	equal(t, "from today", heads(o.ada, "by=department"), "7-0 <nil>:4 Workshop:2 Shop:1")
	equal(t, "yesterday", heads(o.ada, "by=department&day=2026-06-14"), "7-0 <nil>:5 Workshop:2")

	// Ben left, Noa left and came back, and Zoe starts soon.
	o.ends(o.ben, "2026-05-10", "")
	o.ends(o.noa, "2025-07-10", "")
	o.returns(o.noa, "2025-10-01")
	o.hire(o.ada, "Zoe", "Lund", `,"hireDate":"2026-07-01"`)
	equal(t, "today", heads(o.ada, "by=employmentHistoryStatus"), "6-0 <nil>:5 Full-Time:1")
	equal(t, "Ben's last day", heads(o.ada, "day=2026-05-09"), "7-0")
	equal(t, "the day he left", heads(o.ada, "day=2026-05-10"), "6-0")
	equal(t, "before anyone", heads(o.ada, "day=2019-12-31"), "0-0")
	equal(t, "only Mei and Noa", heads(o.meiC, "day=2025-08-01"), "1-0")
	var months []string
	for _, m := range o.ada.want(200, "GET", reportsPath+"/headcount?day=2026-06-15", "").at("months").([]any) {
		m := m.(map[string]any)
		months = append(months, fmt.Sprintf("%v:%v", m["day"], m["count"]))
	}
	equal(t, "months", strings.Join(months, " "), "2026-05-31:6 2026-04-30:7 2026-03-31:7 2026-02-28:7 2026-01-31:7 2025-12-31:7 2025-11-30:7 2025-10-31:7 2025-09-30:6 2025-08-31:6 2025-07-31:6 2025-06-30:7")

	// Omar sees everyone's status and hire date, and departments only of those in his own.
	number := o.number(o.ada, "omar@example.com")
	o.role(o.ada, "Counts", number, "", `{"scope":"everyone","field":"hireDate","level":"view"},{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}`)
	equal(t, "counts", heads(o.omarC, ""), "6-0")
	equal(t, "without the departments of others", heads(o.omarC, "by=department"), "1-5 Shop:1")
	// Someone without a day of hire that he may see isn't counted.
	id := o.role(o.ada, "Cities", o.number(o.ada, "jonas@example.com"), "", `{"scope":"everyone","field":"city","level":"view"}`)
	equal(t, "nothing to count but himself", heads(o.jonas, ""), "1-7")
	o.ada.want(204, "DELETE", roles+"/"+id, "")
	o.jonas.want(403, "GET", reportsPath+"/headcount", "")

	for _, query := range []string{"day=2026-06-16", "day=yesterday", "by=payRate", "by=status", "x=1"} {
		o.ada.want(400, "GET", reportsPath+"/headcount?"+query, "")
	}
}

// moves tells who joined or left.
func moves(c *client, what, query string) string {
	c.site.t.Helper()
	got := c.want(200, "GET", reportsPath+"/"+what+"?"+query, "")
	text := fmt.Sprintf("%v-%v", got.at("count"), got.at("leftOut"))
	for _, p := range got.at("people").([]any) {
		p := p.(map[string]any)
		text += fmt.Sprintf("; %v %v", p["name"], p["day"])
		if p["type"] != nil || p["reason"] != nil {
			text += fmt.Sprintf(" %v %v", p["type"], p["reason"])
		}
	}
	return text
}

func TestJoinersAndLeavers(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	o.options(o.ada, "terminationReason", "Moved away")
	o.ends(o.noa, "2025-07-10", `,"terminationType":"Voluntary","terminationReason":"Moved away"`)
	o.returns(o.noa, "2025-10-01")
	o.ends(o.ben, "2026-08-01", `,"terminationType":"Involuntary"`)
	zoe := o.hire(o.ada, "Zoe", "Lund", `,"hireDate":"2026-07-01"`)
	const year = "from=2025-07-01&to=2026-08-31"
	equal(t, "joined", moves(o.ada, "joiners", year), "2-0; Zoe Lund 2026-07-01; Noa Adler 2025-10-01")
	equal(t, "left", moves(o.ada, "leavers", year), "2-0; Ben Adler 2026-08-01 Involuntary <nil>; Noa Adler 2025-07-10 Voluntary Moved away")
	equal(t, "HR", moves(o.lena, "leavers", year), "2-0; Ben Adler 2026-08-01 Involuntary <nil>; Noa Adler 2025-07-10 Voluntary Moved away")
	equal(t, "a manager, without the reason", moves(o.meiC, "leavers", year), "1-0; Noa Adler 2025-07-10")
	equal(t, "a manager's joiners", moves(o.meiC, "joiners", year), "1-0; Noa Adler 2025-10-01")
	equal(t, "the first day counts, and the last", moves(o.ada, "leavers", "from=2025-07-10&to=2025-07-10"), "1-0; Noa Adler 2025-07-10 Voluntary Moved away")

	// Omar may see who leaves, but not what is planned, and hire dates only of some.
	o.role(o.ada, "Statuses", o.number(o.ada, "omar@example.com"), "", `{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}`)
	equal(t, "nothing planned", moves(o.omarC, "leavers", year), "1-0; <nil> 2025-07-10")
	equal(t, "hidden days of hire", moves(o.omarC, "joiners", "from=2020-01-01&to=2020-01-01"), "1-7; Omar Adler 2020-01-01")
	o.ada.want(200, "GET", people+"/"+zoe, "")

	for _, query := range []string{"", "from=2026-01-01", "from=2026-02-01&to=2026-01-01", "from=2020-01-01&to=2025-01-02", "from=x&to=2025-01-02", year + "&page=0"} {
		o.ada.want(400, "GET", reportsPath+"/joiners?"+query, "")
		o.ada.want(400, "GET", reportsPath+"/leavers?"+query, "")
	}
	o.ada.want(200, "GET", reportsPath+"/joiners?from=2020-01-01&to=2025-01-01", "")

	o.exec("INSERT INTO employees (first_name, last_name, hire_date) SELECT 'P' || n, 'Many', '2024-03-01' FROM generate_series(1, 130) n")
	first := o.ada.want(200, "GET", reportsPath+"/joiners?from=2024-03-01&to=2024-03-01", "")
	equal(t, "first page", fmt.Sprint(len(first.at("people").([]any)), first.at("count"), first.at("hasMore")), "100 130 true")
	second := o.ada.want(200, "GET", reportsPath+"/joiners?from=2024-03-01&to=2024-03-01&page=2", "")
	equal(t, "second page", fmt.Sprint(len(second.at("people").([]any)), second.at("hasMore")), "30 false")
}

// listOf runs a list: the total, those left out, and the rows. # is a hidden value and - none.
func listOf(c *client, choices string) string {
	c.site.t.Helper()
	got := c.want(200, "POST", reportsPath+"/run", `{"choices":{`+choices+`},"page":1}`)
	text := fmt.Sprintf("%v-%v", got.at("total"), got.at("leftOut"))
	for _, row := range got.at("rows").([]any) {
		row := row.(map[string]any)
		hidden := fmt.Sprint(row["hidden"])
		var values []string
		for i, value := range row["values"].([]any) {
			switch {
			case strings.Contains(" "+strings.Trim(hidden, "[]")+" ", fmt.Sprintf(" %d ", i)):
				if value != nil {
					c.site.t.Errorf("a hidden value was sent: %v", row)
				}
				values = append(values, "#")
			case value == nil:
				values = append(values, "-")
			default:
				values = append(values, value.(string))
			}
		}
		text += "; " + strings.Join(values, "|")
	}
	return text
}

const (
	everyone  = `"who":"all","day":""`
	byName    = `"sort":"firstName","down":false`
	noFilters = `"filters":[]`
)

func (o *office) set(id, fields string) {
	o.t.Helper()
	o.ada.want(200, "POST", people+"/"+id, `{`+fields+`}`)
}

func (o *office) option(list, name string) (id string) {
	o.t.Helper()
	if err := o.db.QueryRow(o.t.Context(), "SELECT id::text FROM list_options WHERE list = $1 AND name = $2", list, name).Scan(&id); err != nil {
		o.t.Fatal(err)
	}
	return id
}

func TestList(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	for i, id := range []string{o.mei, o.boss, o.ben} {
		o.set(id, fmt.Sprintf(`"employeeNumber":"%d"`, []int{10, 9, 100}[i]))
		o.ada.want(200, "POST", people+"/"+id+"/tables/compensation", fmt.Sprintf(`{"date":"2020-01-01","rate":"%d USD","type":"Salary","paidPer":"Year"}`, []int{100000, 9000, 60000}[i]))
	}
	o.set(o.mei, `"birthDate":"1990-02-03","gender":"Female"`)
	o.set(o.ben, `"birthDate":"1985-07-01","gender":"Male"`)
	o.ends(o.ben, "2026-05-10", "")

	equal(t, "order of the fields", listOf(o.ada, `"fields":["lastName","firstName","department"],`+noFilters+`,`+everyone+`,`+byName),
		"7-0; Adler|Ben|Workshop; Weber|Jonas|-; Koch|Lena|-; Tanaka|Mei|Workshop; Adler|Noa|-; Adler|Omar|-; Diaz|Rosa|-")
	workshop := o.option("department", "Workshop")
	for what, one := range map[string][2]string{
		"one of several":     {`{"field":"department","any":["` + workshop + `","99999"]}`, "2-0; Ben; Mei"},
		"a fixed list":       {`{"field":"gender","any":["Female"]}`, "1-0; Mei"},
		"between two days":   {`{"field":"birthDate","from":"1985-07-01","to":"1990-02-02"}`, "1-0; Ben"},
		"from a day":         {`{"field":"birthDate","from":"1985-07-02"}`, "1-0; Mei"},
		"to a day":           {`{"field":"birthDate","to":"1990-02-03"}`, "2-0; Ben; Mei"},
		"contains":           {`{"field":"lastName","contains":"aDL"}`, "3-0; Ben; Noa; Omar"},
		"contains a person":  {`{"field":"supervisor","contains":"rosa"}`, "2-0; Mei; Omar"},
		"given":              {`{"field":"payRate","given":true}`, "3-0; Ben; Mei; Rosa"},
		"not given":          {`{"field":"location","given":false}`, "5-0; Ben; Jonas; Lena; Noa; Rosa"},
		"all have to fit":    {`{"field":"department","any":["` + workshop + `"]},{"field":"gender","any":["Male"]}`, "1-0; Ben"},
		"what is made of it": {`{"field":"status","any":["Inactive"]}`, "1-0; Ben"},
	} {
		equal(t, what, listOf(o.ada, `"fields":["firstName"],"filters":[`+one[0]+`],`+everyone+`,`+byName), one[1])
	}
	equal(t, "who works here", listOf(o.ada, `"fields":["firstName"],`+noFilters+`,"who":"working","day":"",`+byName), "6-0; Jonas; Lena; Mei; Noa; Omar; Rosa")
	equal(t, "who worked here", listOf(o.ada, `"fields":["firstName","status"],`+noFilters+`,"who":"working","day":"2026-05-09",`+byName),
		"7-0; Ben|Active; Jonas|Active; Lena|Active; Mei|Active; Noa|Active; Omar|Active; Rosa|Active")
	equal(t, "nobody yet", listOf(o.ada, `"fields":["firstName"],`+noFilters+`,"who":"working","day":"2019-12-31",`+byName), "0-0")
	equal(t, "a past day", listOf(o.ada, `"fields":["firstName","department","supervisor"],"filters":[{"field":"firstName","contains":"mei"}],"who":"all","day":"2020-12-31",`+byName), "1-0; Mei|-|Rosa Diaz")

	const paid = `"fields":["payRate"],"filters":[{"field":"payRate","given":true}],` + everyone
	equal(t, "by amount", listOf(o.ada, paid+`,"sort":"payRate","down":false`), "3-0; 9000.00 USD; 60000.00 USD; 100000.00 USD")
	equal(t, "down", listOf(o.ada, paid+`,"sort":"payRate","down":true`), "3-0; 100000.00 USD; 60000.00 USD; 9000.00 USD")
	const numbers = `"fields":["employeeNumber"],"filters":[{"field":"firstName","contains":"e"}],` + everyone + `,"sort":"employeeNumber"`
	equal(t, "numbers, and those without at the end", listOf(o.ada, numbers+`,"down":false`), "3-0; 10; 100; -")
	equal(t, "at the end in both directions", listOf(o.ada, numbers+`,"down":true`), "3-0; 100; 10; -")

	for what, wrong := range map[string]string{
		"no field":             `"fields":[],` + noFilters + `,` + everyone,
		"twice":                `"fields":["city","city"],` + noFilters + `,` + everyone,
		"unknown":              `"fields":["shoeSize"],` + noFilters + `,` + everyone,
		"a photo":              `"fields":["photoUrl"],` + noFilters + `,` + everyone,
		"another name":         `"fields":["departmentName"],` + noFilters + `,` + everyone,
		"after today":          `"fields":["city"],` + noFilters + `,"who":"all","day":"2026-06-16"`,
		"who":                  `"fields":["city"],` + noFilters + `,"who":"some","day":""`,
		"sort":                 `"fields":["city"],"sort":"shoeSize",` + noFilters + `,` + everyone,
		"a filter without":     `"fields":["city"],"filters":[{"field":"city"}],` + everyone,
		"two in a filter":      `"fields":["city"],"filters":[{"field":"city","contains":"a","given":true}],` + everyone,
		"text in a list":       `"fields":["city"],"filters":[{"field":"gender","contains":"a"}],` + everyone,
		"days in text":         `"fields":["city"],"filters":[{"field":"city","from":"2020-01-01"}],` + everyone,
		"pay contains":         `"fields":["city"],"filters":[{"field":"payRate","contains":"9"}],` + everyone,
		"a wrong day":          `"fields":["city"],"filters":[{"field":"birthDate","from":"May"}],` + everyone,
		"an unknown filter":    `"fields":["city"],"filters":[{"field":"shoeSize","given":true}],` + everyone,
		"a setting we haven't": `"fields":["city"],"limit":3,` + noFilters + `,` + everyone,
	} {
		if got := o.ada.status("POST", reportsPath+"/run", `{"choices":{`+wrong+`},"page":1}`); got != 400 {
			t.Errorf("%s: %d", what, got)
		}
	}
	o.exec("INSERT INTO employees (first_name, last_name) SELECT 'P' || n, 'Many' FROM generate_series(1, 130) n")
	page := func(n int) string {
		got := o.ada.want(200, "POST", reportsPath+"/run", fmt.Sprintf(`{"choices":{"fields":["firstName"],"filters":[{"field":"lastName","contains":"many"}],%s},"page":%d}`, everyone, n))
		return fmt.Sprint(len(got.at("rows").([]any)), got.at("total"), got.at("hasMore"))
	}
	equal(t, "pages", page(1)+", "+page(2)+", "+page(3), "100 130 true, 30 130 false, 0 130 false")
}

func TestListHidesValues(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	o.jonas.want(403, "POST", reportsPath+"/run", `{"choices":{"fields":["firstName"],`+noFilters+`,`+everyone+`},"page":1}`)
	o.jonas.want(403, "GET", reportsPath+"/fields", "")
	for _, id := range []string{o.mei, o.noa, o.omar} {
		o.set(id, `"birthDate":"1990-02-03","city":"Porto"`)
	}
	o.set(o.noa, `"lastName":"Levi"`)
	// Mei sees her own birth date, and not that of Noa.
	const born = `"fields":["firstName","birthDate","homePhone"],`
	equal(t, "hidden isn't missing", listOf(o.meiC, born+noFilters+`,`+everyone+`,`+byName), "2-0; Mei|1990-02-03|-; Noa|#|#")
	for what, choices := range map[string]string{
		"a filter":     `"filters":[{"field":"birthDate","from":"1900-01-01"}],` + everyone + `,` + byName,
		"given":        `"filters":[{"field":"birthDate","given":true}],` + everyone + `,` + byName,
		"with another": `"filters":[{"field":"birthDate","given":true},{"field":"firstName","contains":"mei"}],` + everyone + `,` + byName,
		"the order":    noFilters + `,` + everyone + `,"sort":"birthDate","down":false`,
	} {
		want := "1-1; Mei|1990-02-03|-"
		equal(t, what, listOf(o.meiC, born+choices), want)
		o.set(o.noa, `"birthDate":""`)
		equal(t, what+", after the hidden value changed", listOf(o.meiC, born+choices), want)
		o.set(o.noa, `"birthDate":"1990-02-03"`)
	}
	equal(t, "not given", listOf(o.meiC, born+`"filters":[{"field":"birthDate","given":false}],`+everyone), "0-1")

	// What she can choose from.
	names := func(c *client) string {
		var all []string
		for _, f := range c.want(200, "GET", reportsPath+"/fields", "").at("fields").([]any) {
			all = append(all, f.(map[string]any)["name"].(string))
		}
		return " " + strings.Join(all, " ") + " "
	}
	for name, want := range map[string]bool{"birthDate": true, "displayName": true, "department": true, "terminationReason": false, "compensationComment": false, "photoUrl": false, "timeOff": false} {
		equal(t, name, strings.Contains(names(o.meiC), " "+name+" "), want)
		equal(t, "HR: "+name, strings.Contains(names(o.lena), " "+name+" "), name != "photoUrl" && name != "timeOff")
	}
	for _, f := range o.meiC.want(200, "GET", reportsPath+"/fields", "").at("fields").([]any) {
		f := f.(map[string]any)
		switch f["name"] {
		case "department":
			equal(t, "options", asJSON(f["options"]), `[{"label":"Shop","value":"`+o.option("department", "Shop")+`"},{"label":"Workshop","value":"`+o.option("department", "Workshop")+`"}]`)
			equal(t, "group", f["group"], "jobInfo")
		case "status":
			equal(t, "fixed options", asJSON(f["options"]), `[{"label":"Active","value":"Active"},{"label":"Inactive","value":"Inactive"}]`)
		}
	}

	// Omar sees everyone's status, and not its history.
	o.role(o.ada, "Status", o.number(o.ada, "omar@example.com"), "", `{"scope":"everyone","field":"status","level":"view"},{"scope":"everyone","field":"firstName","level":"view"}`)
	o.ends(o.ben, "2026-05-10", "")
	const present = `"fields":["firstName","status"],"filters":[{"field":"firstName","contains":"en"}],"who":"all",` + byName
	equal(t, "today", listOf(o.omarC, present+`,"day":""`), "2-0; Ben|Inactive; Lena|Active")
	equal(t, "today by its name", listOf(o.omarC, present+`,"day":"2026-06-15"`), "2-0; Ben|Inactive; Lena|Active")
	equal(t, "before", listOf(o.omarC, present+`,"day":"2026-05-01"`), "2-0; Ben|#; Lena|#")
	equal(t, "a filter on it", listOf(o.omarC, `"fields":["firstName"],"filters":[{"field":"status","any":["Active"]}],"who":"all","day":"2026-05-01"`), "1-6; Omar")
	equal(t, "who worked here", listOf(o.omarC, `"fields":["firstName"],`+noFilters+`,"who":"working","day":""`), "1-6; Omar")

	// The log has what a page showed, also if it was only a filter.
	last := func() string {
		got := o.ada.want(200, "GET", logPath+"?kind=views", "").at("results", 0).(map[string]any)
		return fmt.Sprint(got["by"], " ", got["action"], " ", got["peopleCount"], " ", got["fields"])
	}
	o.lena.want(200, "POST", reportsPath+"/run", `{"choices":{"fields":["firstName"],"filters":[{"field":"birthDate","given":true}],`+everyone+`},"page":1}`)
	equal(t, "found by it", last(), "Lena Koch view 3 [birthDate]")
	// Nobody finds out a value without an entry: not with a page after the last, and not if it fits nobody.
	search := func(filters string, page int) {
		t.Helper()
		before := o.ada.want(200, "GET", logPath+"?kind=views", "").at("results", 0, "id")
		o.lena.want(200, "POST", reportsPath+"/run", fmt.Sprintf(`{"choices":{"fields":["firstName"],"filters":[%s],%s},"page":%d}`, filters, everyone, page))
		equal(t, "searched by it", last(), "Lena Koch view 3 [birthDate]")
		equal(t, "a new entry", o.ada.want(200, "GET", logPath+"?kind=views", "").at("results", 0, "id") != before, true)
	}
	search(`{"field":"birthDate","from":"1990-02-01"}`, 2)
	search(`{"field":"firstName","contains":"mei"},{"field":"birthDate","from":"2000-01-01"}`, 1)
	o.lena.want(200, "POST", reportsPath+"/run", `{"choices":{"fields":["firstName","city"],`+noFilters+`,`+everyone+`},"page":1}`)
	equal(t, "shown", last(), "Lena Koch view 3 [city]")
}

// export returns the lines of a file, without the mark at its start.
func export(c *client, choices, language string) string {
	c.site.t.Helper()
	request, err := http.NewRequestWithContext(c.site.t.Context(), "POST", c.site.url+reportsPath+"/export", strings.NewReader(`{"choices":{`+choices+`},"language":"`+language+`"}`))
	if err != nil {
		c.site.t.Fatal(err)
	}
	answer, err := c.http.Do(request)
	if err != nil {
		c.site.t.Fatal(err)
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	if err != nil {
		c.site.t.Fatal(err)
	}
	equal(c.site.t, "status", answer.StatusCode, 200)
	equal(c.site.t, "type", answer.Header.Get("Content-Type"), "text/csv; charset=utf-8")
	equal(c.site.t, "not kept", answer.Header.Get("Cache-Control"), "no-store")
	rest, found := strings.CutPrefix(string(text), "\ufeff")
	equal(c.site.t, "mark for UTF-8", found, true)
	return rest
}

func TestExport(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	o.set(o.mei, `"preferredName":"=HYPERLINK(\"https://example.com\",\"Mei\")","birthDate":"1990-02-03","gender":"Female","mobilePhone":"+1 555-0100"`)
	o.set(o.noa, `"firstName":"נועה","lastName":"Levi, \"Noa\"","birthDate":"1991-02-03"`)
	o.ada.want(200, "POST", people+"/"+o.mei+"/tables/compensation", `{"date":"2020-01-01","rate":"100000 USD","type":"Salary","paidPer":"Year"}`)
	const fields = `"fields":["firstName","lastName","preferredName","birthDate","gender","payRate","mobilePhone"],`
	const some = `"filters":[{"field":"supervisor","given":true},{"field":"lastName","contains":"a"}],` + everyone + `,` + byName
	const mei = `Mei,Tanaka,"'=HYPERLINK(""https://example.com"",""Mei"")",1990-02-03,`
	equal(t, "German", export(o.lena, fields+some, "de"),
		"Vorname;Nachname;Rufname;Geburtsdatum;Geschlecht;Vergütung;Vergütung: Währung;Mobiltelefon\r\n"+
			"Ben;Adler;;;;;;\r\n"+strings.NewReplacer("Mei,", "Mei;", "Tanaka,", "Tanaka;", ")\",", ")\";", "03,", "03;").Replace(mei)+"Weiblich;100000.00;USD;'+1 555-0100\r\n"+"Omar;Adler;;;;;;\r\n"+
			"נועה;\"Levi, \"\"Noa\"\"\";;1991-02-03;;;;\r\n")
	entries := o.ada.want(200, "GET", logPath+"?kind=views", "").at("results").([]any)
	log := ""
	for _, e := range entries[:2] {
		e := e.(map[string]any)
		log += fmt.Sprintf("%v %v %v %v; ", e["by"], e["action"], e["peopleCount"], e["fields"])
	}
	equal(t, "log", log, "Lena Koch export 4 [birthDate firstName gender lastName mobilePhone payRate preferredName supervisor]; Lena Koch view 2 [birthDate gender payRate]; ")

	// A manager gets the same list with what they may see.
	equal(t, "hidden", export(o.meiC, fields+`"filters":[],`+everyone+`,"sort":"lastName","down":false`, "en"),
		"First name,Last name,Preferred name,Date of birth,Gender,Pay,Pay: currency,Mobile phone\r\n"+
			"נועה,\"Levi, \"\"Noa\"\"\",,No access,No access,No access,No access,\r\n"+mei+"Female,100000.00,USD,'+1 555-0100\r\n")

	const body = `{"choices":{"fields":["firstName"],` + noFilters + `,` + everyone + `},"language":"en"}`
	o.jonas.want(403, "POST", reportsPath+"/export", body)
	o.ada.want(400, "POST", reportsPath+"/export", strings.Replace(body, `"en"`, `"xx"`, 1))
	o.ada.want(400, "POST", reportsPath+"/export", strings.Replace(body, `firstName`, `shoeSize`, 1))
	o.exec("INSERT INTO employees (first_name, last_name) SELECT 'P' || n, 'Many' FROM generate_series(1, 9993) n")
	equal(t, "10,000 people", strings.Count(export(o.ada, `"fields":["firstName"],`+noFilters+`,`+everyone, "en"), "\r\n"), 10001)
	o.exec("INSERT INTO employees (first_name, last_name) VALUES ('One', 'More')")
	o.ada.want(413, "POST", reportsPath+"/export", body)
	o.lena.want(413, "POST", reportsPath+"/export", `{"choices":{"fields":["firstName"],`+noFilters+`,`+everyone+`,"sort":"birthDate"},"language":"en"}`)
	refused := o.ada.want(200, "GET", logPath+"?kind=views", "").at("results", 0).(map[string]any)
	equal(t, "too many, and still in the log", fmt.Sprint(refused["by"], refused["action"], refused["fields"]), "Lena Kochview[birthDate]")
}

func TestSavedLists(t *testing.T) {
	t.Parallel()
	o := newStaff(t)
	const path = reportsPath + "/lists"
	names := func(c *client) string {
		t.Helper()
		var all []string
		for _, l := range c.want(200, "GET", path, "").at("lists").([]any) {
			l := l.(map[string]any)
			all = append(all, fmt.Sprintf("%v shared:%v own:%v editable:%v by:%v", l["name"], l["shared"], l["own"], l["editable"], l["owner"]))
		}
		return strings.Join(all, "; ")
	}
	workshop := o.option("department", "Workshop")
	list := func(name string, shared bool, filters string) string {
		return fmt.Sprintf(`{"name":%q,"shared":%v,"choices":{"fields":["firstName","birthDate"],"filters":[%s],%s,%s}}`, name, shared, filters, everyone, byName)
	}
	inWorkshop := `{"field":"department","any":["` + workshop + `"]}`
	private := o.lena.want(201, "POST", path, list(" Secret plans ", false, "")).at("id").(string)
	shared := o.lena.want(201, "POST", path, list("Workshop", true, inWorkshop)).at("id").(string)
	equal(t, "own", names(o.lena), "Secret plans shared:false own:true editable:true by:Lena Koch; Workshop shared:true own:true editable:true by:Lena Koch")
	equal(t, "administrator", names(o.ada), "Workshop shared:true own:false editable:true by:Lena Koch")
	equal(t, "manager", names(o.rosa), "Workshop shared:true own:false editable:false by:Lena Koch")
	equal(t, "choices", asJSON(o.rosa.want(200, "GET", path, "").at("lists", 0, "choices")),
		`{"day":"","down":false,"fields":["firstName","birthDate"],"filters":[{"any":["`+workshop+`"],"field":"department"}],"sort":"firstName","who":"all"}`)

	// Each reader gets their own people, also after the department got another name.
	o.exec("UPDATE list_options SET name = 'Repairs' WHERE id = $1::text::bigint", workshop)
	const choices = `"fields":["firstName","birthDate"],` + everyone + `,` + byName
	equal(t, "HR", listOf(o.lena, choices+`,"filters":[`+inWorkshop+`]`), "2-0; Ben|-; Mei|-")
	equal(t, "manager's people", listOf(o.rosa, choices+`,"filters":[`+inWorkshop+`]`), "1-0; Mei|#")

	for _, c := range []*client{o.ada, o.rosa} {
		c.want(404, "PUT", path+"/"+private, list("Mine", false, ""))
		c.want(404, "DELETE", path+"/"+private, "")
	}
	o.rosa.want(403, "PUT", path+"/"+shared, list("Mine", true, ""))
	o.rosa.want(403, "DELETE", path+"/"+shared, "")
	o.ada.want(204, "PUT", path+"/"+shared, list("Repairs", true, inWorkshop))
	equal(t, "changed by an administrator, and still Lena's", names(o.rosa), "Repairs shared:true own:false editable:false by:Lena Koch")
	// Only its owner takes back that others see it: it would be gone for the administrator.
	o.ada.want(403, "PUT", path+"/"+shared, list("Repairs", false, inWorkshop))
	o.lena.want(204, "PUT", path+"/"+shared, list("Repairs", false, inWorkshop))
	equal(t, "not shared anymore", names(o.rosa)+names(o.ada), "")
	o.lena.want(204, "DELETE", path+"/"+shared, "")
	o.lena.want(404, "DELETE", path+"/"+shared, "")
	o.lena.want(404, "PUT", path+"/x", list("X", false, ""))

	for what, body := range map[string]string{"no name": list("  ", false, ""), "a long name": list(strings.Repeat("x", 101), false, ""), "wrong choices": list("X", false, `{"field":"city"}`)} {
		if got := o.lena.status("POST", path, body); got != 400 {
			t.Errorf("%s: %d", what, got)
		}
	}
	o.jonas.want(403, "GET", path, "")
	o.jonas.want(403, "POST", path, list("X", false, ""))
	o.jonas.want(403, "PUT", path+"/"+private, list("X", false, ""))
	o.jonas.want(403, "DELETE", path+"/"+private, "")

	// The log tells that a list changed, and never its name, which may be private.
	log := asJSON(o.ada.want(200, "GET", logPath+"?kind=changes", "").at("results"))
	equal(t, "in the log", strings.Contains(log, `"subject":"savedList"`), true)
	equal(t, "without names", strings.Contains(log, "Secret plans"), false)
}
