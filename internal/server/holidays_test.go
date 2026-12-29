package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/occupysaas/serenehr/internal/company"
)

const holidays = "/api/v1/holidays"

func TestHolidays(t *testing.T) {
	t.Parallel()
	s := newSiteOf(t, &company.Company{Now: func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }})
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	id := func(r reply) string { t.Helper(); return fmt.Sprintf("%.0f", r.at("id")) }
	places := ada.want(200, "PUT", "/api/v1/meta/lists/location", `{"options":[{"value":"Denver"},{"value":"Portland"}]}`)
	denver, portland := fmt.Sprintf("%.0f", places.at("options", 0, "id")), fmt.Sprintf("%.0f", places.at("options", 1, "id"))
	shop := fmt.Sprintf("%.0f", ada.want(200, "PUT", "/api/v1/meta/lists/department", `{"options":[{"value":"Shop"}]}`).at("options", 0, "id"))
	own := s.hire(ada, "Mei", "Tanaka", `,"hireDate":"2020-01-01","location":"Denver","country":"united states"`)
	other := s.hire(ada, "Jonas", "Weber", `,"hireDate":"2020-01-01","location":"Portland","country":"DE"`)
	s.link(ada, own, "mei@example.com")

	add := func(name, day, more string) string {
		t.Helper()
		return id(ada.want(201, "POST", holidays, fmt.Sprintf(`{"name":%q,"startDate":%q%s}`, name, day, more)))
	}
	const all = `,"audience":{"mode":"ALL_EMPLOYEES"}`
	first := add("Independence Day", "2026-07-03", all)
	add("Colorado Day", "2026-08-03", `,"audience":{"mode":"FILTERED","filterListValueIds":[`+denver+`]}`)
	add("Portland only", "2026-08-04", `,"isPublic":false,"audience":{"mode":"FILTERED","filterListValueIds":[`+portland+`]}`)
	add("Denver shop", "2026-08-05", `,"audience":{"mode":"FILTERED","filterListValueIds":[`+denver+`,`+shop+`]}`)
	add("In the US", "2026-08-06", `,"countryCodes":["us"]`+all)
	add("In Germany", "2026-08-07", `,"countryCodes":["DE"],"audience":{"mode":"ALL_EMPLOYEES","additionalEmployeeIds":[`+own+`]}`)
	add("Not Mei", "2026-08-10", `,"audience":{"mode":"ALL_EMPLOYEES","exemptEmployeeIds":[`+own+`]}`)
	add("Days off", "2026-12-24", `,"endDate":"2027-01-01","audience":{"mode":"SPECIFIC_EMPLOYEES","specificEmployeeIds":[`+own+`]}`)

	// Mei sees which she has, and nothing of one that isn't public.
	got := mei.want(200, "GET", "/api/serenehr/1/holidays", "")
	applies := map[string]any{}
	for _, h := range got.at("holidays").([]any) {
		h := h.(map[string]any)
		applies[h["name"].(string)] = h["applies"]
	}
	equal(t, "holidays", fmt.Sprint(applies), "map[Colorado Day:true Days off:true Denver shop:false In Germany:true In the US:true Independence Day:true Not Mei:false]")
	equal(t, "options", len(got.at("options").([]any)), 0)
	equal(t, "next year", len(mei.want(200, "GET", "/api/serenehr/1/holidays?year=2027", "").at("holidays").([]any)), 1)
	equal(t, "for an administrator", len(ada.want(200, "GET", "/api/serenehr/1/holidays", "").at("holidays").([]any)), 8)

	workdays := func(employee, start, end string) string {
		return "/api/serenehr/1/employees/" + employee + "/workdays?start=" + start + "&end=" + end
	}
	// 3 to 7 August are all holidays but Wednesday.
	equal(t, "hours", mei.want(200, "GET", workdays(own, "2026-08-03", "2026-08-09"), "").at("hours"), float64(16))
	equal(t, "holiday", mei.want(200, "GET", workdays(own, "2026-08-03", "2026-08-09"), "").at("days", 0, "holiday"), "Colorado Day")
	equal(t, "of Jonas", ada.want(200, "GET", workdays(other, "2026-08-03", "2026-08-09"), "").at("hours"), float64(24))

	// A part-time week from a day on. What is planned isn't told.
	ada.want(200, "POST", people+"/"+own+"/tables/workWeek", `{"date":"2026-06-01","hours":"4, 4,4.50,0,0,0,0"}`)
	ada.want(200, "POST", people+"/"+own+"/tables/workWeek", `{"date":"2026-09-01","hours":"0,0,0,0,0,0,0"}`)
	equal(t, "before", mei.want(200, "GET", workdays(own, "2026-05-25", "2026-05-31"), "").at("hours"), float64(40))
	equal(t, "part-time", mei.want(200, "GET", workdays(own, "2026-06-15", "2026-06-21"), "").at("hours"), 12.5)
	equal(t, "planned, for Mei", mei.want(200, "GET", workdays(own, "2026-09-07", "2026-09-13"), "").at("hours"), 12.5)
	equal(t, "planned, for Ada", ada.want(200, "GET", workdays(own, "2026-09-07", "2026-09-13"), "").at("hours"), float64(0))
	equal(t, "field", mei.want(200, "GET", people+"/"+own+"?fields=workWeek", "").at("workWeek"), "4,4,4.5,0,0,0,0")
	ada.want(406, "POST", people+"/"+own+"/tables/workWeek", `{"date":"2026-06-01","hours":"25,0,0,0,0,0,0"}`)
	ada.want(204, "PUT", "/api/serenehr/1/work-week", `{"hours":"7,7,7,7,7,0,0"}`)
	ada.want(400, "PUT", "/api/serenehr/1/work-week", `{"hours":"7,7"}`)
	equal(t, "the company's", ada.want(200, "GET", workdays(other, "2026-06-15", "2026-06-21"), "").at("hours"), float64(35))
	ada.want(400, "GET", workdays(own, "2026-01-01", "2027-01-02"), "")
	ada.want(400, "GET", workdays(own, "2026-01-02", "2026-01-01"), "")
	ada.want(400, "GET", "/api/serenehr/1/employees/"+own+"/workdays", "")

	// Someone who isn't allowed.
	mei.want(403, "GET", workdays(other, "2026-08-03", "2026-08-09"), "")
	for _, request := range [][2]string{{"GET", holidays}, {"POST", holidays}, {"GET", holidays + "/" + first}, {"PATCH", holidays + "/" + first}, {"DELETE", holidays + "/" + first}, {"PUT", "/api/serenehr/1/work-week"}} {
		mei.want(403, request[0], request[1], `{}`)
		s.anonymous().want(401, request[0], request[1], `{}`)
	}
	s.anonymous().want(401, "GET", "/api/serenehr/1/holidays", "")
	s.addUser("noa@example.com", "Noa Levi", false)
	s.signIn("noa@example.com").want(403, "GET", "/api/serenehr/1/holidays", "")

	// Changing one. The other content type is refused, as the description says.
	ada.want(415, "PATCH", holidays+"/"+first, `{"name":"4th of July"}`)
	patch := s.signIn("ada@example.com")
	patch.header.Set("Content-Type", "application/merge-patch+json")
	changed := patch.want(200, "PATCH", holidays+"/"+first, `{"name":"4th of July","endDate":"2026-07-04","holidayPay":{"mode":"HOURS_BY_STATUS","defaultHours":"8"}}`)
	equal(t, "name", changed.at("name"), "4th of July")
	equal(t, "hours", changed.at("holidayPay", "defaultHours"), "8.00")
	equal(t, "mode stays", changed.at("audience", "mode"), "ALL_EMPLOYEES")
	changed = patch.want(200, "PATCH", holidays+"/"+first, `{"endDate":null,"holidayPay":null}`)
	equal(t, "end", changed.at("endDate"), nil)
	equal(t, "pay", changed.at("holidayPay"), nil)
	for _, body := range []string{`{"name":null}`, `{"name":""}`, `{"globalHolidayUuid":"x"}`, `{"endDate":"2026-07-01"}`, `{"countryCodes":["XX1"]}`, `{"shoes":1}`,
		`{"audience":{"mode":"FILTERED"}}`, `{"audience":{"mode":"ALL_EMPLOYEES","filterListValueIds":[` + denver + `]}}`, `{"audience":{"mode":"SPECIFIC_EMPLOYEES","specificEmployeeIds":[999]}}`,
		`{"holidayPay":{"mode":"MULTIPLIER"}}`, `{"holidayPay":{"mode":"HOURS_BY_STATUS","hoursByEmploymentStatus":[{"employmentStatusListValueId":` + denver + `,"hours":"4"}]}}`} {
		patch.want(422, "PATCH", holidays+"/"+first, body)
	}
	ada.want(422, "POST", holidays, `{"name":"X","startDate":"2026-01-01"}`)
	ada.want(422, "POST", holidays, `{"name":"X"`+all+`}`)
	ada.want(404, "POST", holidays, `{"globalHolidayUuid":"0197f0a0-0000-7000-8000-000000000001"`+all+`}`)

	// Lists.
	names := func(query string) (names string) {
		t.Helper()
		for _, h := range ada.want(200, "GET", holidays+"?"+query, "").at("data").([]any) {
			names += h.(map[string]any)["name"].(string) + ";"
		}
		return names
	}
	equal(t, "filter", names("filter=startDate%20ge%202026-08-05%20and%20isPublic%20eq%20true&orderBy=startDate%20desc&pageSize=2"), "Days off;Not Mei;")
	equal(t, "second page", names("filter=startDate%20ge%202026-08-05&orderBy=startDate%20desc&pageSize=2&page=2"), "In Germany;In the US;")
	equal(t, "name", names("filter=name%20eq%20'days%20off'"), "Days off;")
	page := ada.want(200, "GET", holidays+"?pageSize=3&page=2&select=id,name", "")
	equal(t, "pages", page.at("meta", "totalPages"), float64(3))
	equal(t, "selected", len(page.at("data", 0).(map[string]any)), 2)
	ada.want(200, "GET", page.at("_links", "next", "href").(string), "")
	for _, query := range []string{"pageSize=101", "page=0", "filter=shoes%20eq%201", "filter=name", "filter=name%20eq%20'a'%20and", "orderBy=audience", "select=shoes", "limit=1"} {
		ada.want(422, "GET", holidays+"?"+query, "")
	}
	for range 2 {
		ada.want(204, "DELETE", holidays+"/"+first, "")
	}
	ada.want(404, "GET", holidays+"/"+first, "")
	equal(t, "a normal day", ada.want(200, "GET", workdays(other, "2026-07-03", "2026-07-03"), "").at("hours"), float64(7))
}
