package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// visit opens a page as someone without an account, and returns its status, headers and text.
func (s *site) visit(path, language string) (int, http.Header, string) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), "GET", s.url+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if language != "" {
		req.Header.Set("Accept-Language", language)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(body)
}

// page is visit for a page that must be there.
func (s *site) page(path, language string) string {
	s.t.Helper()
	status, _, body := s.visit(path, language)
	if status != 200 {
		s.t.Fatalf("GET %s = %d %s", path, status, body)
	}
	return body
}

func has(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s has no %q:\n%s", what, part, text)
		}
	}
}

func lacks(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(strings.ToLower(text), strings.ToLower(part)) {
			t.Errorf("%s has %q:\n%s", what, part, text)
		}
	}
}

const (
	careersOn       = `{"on":true,"name":"Fjord Bikes","email":"jobs@example.com"}`
	careersSettings = "/api/serenehr/1/careers-settings"
)

func careersPath(job string) string { return "/careers" + strings.TrimPrefix(job, jobsPath) }

func TestCareers(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	job := addJob(o.ada, "Mechanic", o.mei, `,"status":"Open","department":"Workshop","compensation":"$25 an hour","internalCode":"SECRET-7","team":["`+o.omar+`"]`)
	for _, path := range []string{"/careers", "/careers/", careersPath(job)} {
		status, _, _ := o.visit(path, "")
		equal(t, "off: "+path, status, 404)
	}
	o.ada.want(204, "PUT", careersSettings, careersOn)
	list, one := o.page("/careers", ""), o.page(careersPath(job), "")
	has(t, "list", list, "Fjord Bikes", "Mechanic", "Bergen", "Workshop", `href="`+careersPath(job)+`"`, "June 15, 2026", `<html lang="en" dir="ltr">`)
	has(t, "job", one, "Fjord Bikes", "Mechanic", "Bergen", "On-site", "Full-Time", "$25 an hour", "Repair bikes.", "June 15, 2026", "mailto:jobs@example.com", `href="/careers"`)
	for _, page := range []string{list, one} {
		lacks(t, "the page", page, "<script", "http://", "https://", "SECRET-7", "Mei", "Omar", "style=")
	}
	_, header, _ := o.visit("/careers", "")
	equal(t, "no cookie", header.Get("Set-Cookie"), "")
	equal(t, "asked again", header.Get("Cache-Control"), "no-cache")
	equal(t, "kind", header.Get("Content-Type"), "text/html; charset=utf-8")
	equal(t, "language matters", header.Get("Vary"), "Accept-Language")
	_, header, css := o.visit("/careers/style.css", "")
	equal(t, "stylesheet", header.Get("Content-Type"), "text/css; charset=utf-8")
	has(t, "stylesheet", css, "prefers-color-scheme: dark")
	status, _, _ := o.visit("/careers?page=x", "")
	equal(t, "no such page", status, 404)

	o.ada.want(204, "PUT", careersSettings, `{"on":true,"name":"Fjord Bikes","email":"a?bcc=x@example.com"}`)
	has(t, "nobody else gets the email", o.page(careersPath(job), ""), `href="mailto:a%3Fbcc=x@example.com?subject=Mechanic"`)
	o.ada.want(204, "PUT", careersSettings, `{"on":true,"name":"Fjord Bikes","email":""}`)
	lacks(t, "without an address", o.page(careersPath(job), ""), "mailto:")
	o.exec("INSERT INTO job_openings (title, status, employment_type, place, active_on, description, posted_at) SELECT 'More', 'Open', 'x', 1, '2026-06-15', 'x', now() FROM generate_series(1, 100)")
	equal(t, "a page", strings.Count(o.page("/careers", ""), "<li>"), 100)
	has(t, "a link to the next", o.page("/careers?lang=de", ""), "page=2", "lang=de")
	second := o.page("/careers?page=2", "")
	equal(t, "the rest", strings.Count(second, "<li>"), 1)
	has(t, "the oldest", second, "Mechanic")
	status, _, _ = o.visit("/careers?page=3", "")
	equal(t, "after the last", status, 404)
	o.exec("DELETE FROM job_openings")
	has(t, "nothing", o.page("/careers", ""), "no open jobs")
}

// From outside nobody can tell a plan from a number that was never used.
func TestCareersHides(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.ada.want(204, "PUT", careersSettings, careersOn)
	paths := map[string]string{"unknown": "/careers/99999", "no number": "/careers/abc", "zero": "/careers/01"}
	for _, status := range []string{"Draft", "On Hold", "Filled", "Canceled"} {
		job := addJob(o.ada, "Hidden "+status, o.mei, `,"status":"Open"`)
		o.ada.want(204, "PATCH", job, fmt.Sprintf(`{"status":%q}`, status))
		paths[status] = careersPath(job)
	}
	gone := addJob(o.ada, "Hidden and deleted", o.mei, `,"status":"Open"`)
	o.ada.want(204, "DELETE", gone, "")
	paths["deleted"] = careersPath(gone)
	old := addJob(o.ada, "Hidden old", o.mei, `,"status":"Open"`)
	paths["old"] = careersPath(old)
	o.now.set(t, "2026-08-14T12:00:00Z")
	has(t, "day 60", o.page("/careers", ""), "Hidden old")
	o.now.set(t, "2026-08-15T12:00:00Z")

	var first string
	for what, path := range paths {
		status, header, body := o.visit(path, "")
		header.Del("Date")
		all := fmt.Sprint(status, header, body)
		if first == "" {
			first = all
			equal(t, what, status, 404)
			has(t, what, body, "isn’t open")
		}
		equal(t, what, all, first)
	}
	lacks(t, "the list", o.page("/careers", ""), "Hidden")
	o.meiC.want(204, "POST", old+"/still-hiring", "")
	has(t, "still hiring", o.page(careersPath(old), ""), "Hidden old")
}

func TestCareersText(t *testing.T) {
	t.Parallel()
	o := newCrew(t)
	o.ada.want(204, "PUT", careersSettings, `{"on":true,"name":"<b>Fjord</b>","email":"jobs@example.com"}`)
	job := addJob(o.ada, `<script>alert(1)</script>`, o.mei, `,"status":"Open","compensation":"<img src=x onerror=alert(1)>"`)
	o.ada.want(204, "PATCH", job, `{"description":"<script>alert(2)</script>\n\n- עברית\n- \"quoted\"\n\njavascript:alert(3)"}`)
	for _, page := range []string{o.page("/careers", ""), o.page(careersPath(job), "")} {
		lacks(t, "the page", page, "<script", "<img", "<b>")
		has(t, "the page", page, "&lt;script&gt;alert(1)", `dir="auto"`)
	}
	has(t, "a list", o.page(careersPath(job), ""), `<li dir="auto">עברית</li>`)
	for language, want := range map[string][]string{
		"de":                     {`lang="de" dir="ltr"`, "Offene Stellen", "15. Juni 2026"},
		"ja, he;q=0.8, en;q=0.5": {`lang="he" dir="rtl"`},
		"fr-CA":                  {`lang="fr" dir="ltr"`, "15 juin 2026"},
		"pt":                     {`lang="pt-BR" dir="ltr"`, "15 de junho de 2026"},
		"ja":                     {`lang="en"`},
		"en;q=0.1, de;q=0.9":     {`lang="de"`},
		"en;;q=x, de":            {`lang="en"`},
	} {
		has(t, language, o.page("/careers", language), want...)
	}
	has(t, "chosen", o.page("/careers?lang=he", "de"), `lang="he"`)
	has(t, "stays chosen", o.page("/careers?lang=he", "de"), careersPath(job)+"?lang=he")
}
