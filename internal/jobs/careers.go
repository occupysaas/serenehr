package jobs

import (
	"bytes"
	_ "embed" // The page's files.
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/serenehr/internal/httpapi"
	"golang.org/x/text/language"
)

var (
	//go:embed careers.html
	careersHTML string
	//go:embed careers.css
	careersCSS []byte
	//go:embed texts.json
	textsJSON []byte

	careers = template.Must(template.New("careers").Parse(careersHTML))
	texts   = func() (all map[string]map[string]string) {
		if err := json.Unmarshal(textsJSON, &all); err != nil {
			panic(err)
		}
		return all
	}()
	// tongues are the languages of the page. The first is for everyone who reads none of them.
	tongues = []string{"en", "de", "fr", "pt-BR", "he"}
	matcher = func() language.Matcher {
		tags := []language.Tag{}
		for _, one := range tongues {
			tags = append(tags, language.MustParse(one))
		}
		return language.NewMatcher(tags)
	}()
)

// careersSize is how many openings a page has.
const careersSize = 100

type fact struct{ Name, Value string }

// shown is an opening on the public page. What isn't for everyone isn't in it.
type shown struct {
	Title, Link, Active string
	Facts               []fact
	Blocks              []block
}

type tongue struct {
	Tag, Name, Link string
	Now             bool
}

type page struct {
	Lang, Dir, Title, Company, Email, Mailto, Home, Previous, Next string
	T                                                              map[string]string
	Missing                                                        bool
	Job                                                            *shown
	Jobs                                                           []shown
	Languages                                                      []tongue
	chosen                                                         string
}

// link is an address on the page. It keeps a language that the visitor chose.
func link(path, chosen string, page int) string {
	q := url.Values{}
	if chosen != "" {
		q.Set("lang", chosen)
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

func newPage(r *http.Request, set settings) *page {
	p := &page{chosen: r.URL.Query().Get("lang")}
	p.Lang = p.chosen
	if texts[p.Lang] == nil {
		p.chosen = ""
		accepted := r.Header.Get("Accept-Language")
		_, i := language.MatchStrings(matcher, accepted[:min(len(accepted), 200)])
		p.Lang = tongues[i]
	}
	p.T, p.Dir = texts[p.Lang], "ltr"
	if p.Lang == "he" {
		p.Dir = "rtl"
	}
	p.Home = link("/careers", p.chosen, 1)
	if set.On {
		// The address alone: a question mark in it would add more to the email.
		p.Company, p.Email, p.Mailto = set.Name, set.Email, url.PathEscape(set.Email)
	}
	return p
}

// day writes a day such as 2026-12-31 in the page's language.
func (p *page) day(text string) string {
	at, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return text
	}
	return strings.NewReplacer("{day}", strconv.Itoa(at.Day()), "{month}", strings.Split(p.T["months"], ",")[at.Month()-1], "{year}", strconv.Itoa(at.Year())).Replace(p.T["date"])
}

// show turns an opening into what everyone may read.
func (p *page) show(o *opening, whole bool) shown {
	one := shown{Title: o.title, Link: link("/careers/"+text(o.id), p.chosen, 1), Active: p.day(o.activeOn)}
	place := p.T[places[o.place]]
	if o.location != nil {
		place = *o.location + " (" + place + ")"
	}
	experience := p.T[o.experience]
	if !whole {
		experience = ""
	}
	for _, f := range []fact{{p.T["location"], place}, {p.T["department"], value(o.department)}, {p.T["employment"], o.employment}, {p.T["experience"], experience}, {p.T["pay"], o.compensation}} {
		if f.Value != "" {
			one.Facts = append(one.Facts, f)
		}
	}
	if whole {
		one.Facts = append(one.Facts, fact{p.T["active"], one.Active})
		one.Blocks = blocks(o.description)
	}
	return one
}

func (p *page) write(w http.ResponseWriter, path string, status int) error {
	for _, one := range tongues {
		p.Languages = append(p.Languages, tongue{one, texts[one]["language"], link(path, one, 1), one == p.Lang})
	}
	var out bytes.Buffer
	if err := careers.Execute(&out, p); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	// An opening that closes is gone at once.
	h.Set("Cache-Control", "no-cache")
	h.Set("Vary", "Accept-Language")
	w.WriteHeader(status)
	_, _ = w.Write(out.Bytes())
	return nil
}

// missing is the same for everything that isn't public, so that nobody learns about plans.
func (p *page) missing(w http.ResponseWriter) error {
	p.Missing, p.Title = true, p.T["closed"]
	return p.write(w, "/careers", http.StatusNotFound)
}

func (s *Service) careersList(w http.ResponseWriter, r *http.Request) error {
	set, err := readSettings(r.Context(), s.DB)
	if err != nil {
		return err
	}
	p := newPage(r, set)
	number := 1
	if text := r.URL.Query().Get("page"); text != "" {
		if number, err = strconv.Atoi(text); err != nil || number < 1 || number > 100000 {
			return p.missing(w)
		}
	}
	if !set.On {
		return p.missing(w)
	}
	all, err := loadList(r.Context(), s.DB, "WHERE "+statusNow+" = 'Open' ORDER BY j.posted_at DESC, j.id DESC LIMIT $2 OFFSET $3", s.Company.Today(), careersSize+1, (number-1)*careersSize)
	if err != nil {
		return err
	}
	if len(all) == 0 && number > 1 {
		return p.missing(w)
	}
	p.Title = p.T["jobs"]
	for _, o := range all[:min(len(all), careersSize)] {
		p.Jobs = append(p.Jobs, p.show(o, false))
	}
	if number > 1 {
		p.Previous = link("/careers", p.chosen, number-1)
	}
	if len(all) > careersSize {
		p.Next = link("/careers", p.chosen, number+1)
	}
	return p.write(w, "/careers", http.StatusOK)
}

func (s *Service) careersJob(w http.ResponseWriter, r *http.Request) error {
	set, err := readSettings(r.Context(), s.DB)
	if err != nil {
		return err
	}
	p := newPage(r, set)
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !set.On || !ok {
		return p.missing(w)
	}
	all, err := load(r.Context(), s.DB, "WHERE "+statusNow+" = 'Open' AND j.id = $2", s.Company.Today(), id)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return p.missing(w)
	}
	job := p.show(all[0], true)
	p.Job, p.Title = &job, job.Title
	return p.write(w, "/careers/"+text(id), http.StatusOK)
}

func careersStyle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(careersCSS)
}
