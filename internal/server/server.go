// Package server is SereneHR's HTTP surface: the health check, the API and the
// web app.
package server

import (
	"io/fs"
	"net/http"
	"net/netip"
	"path"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/audit"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/away"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/calendar"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/customfields"
	"github.com/occupysaas/serenehr/internal/directory"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/files"
	"github.com/occupysaas/serenehr/internal/goals"
	"github.com/occupysaas/serenehr/internal/history"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/imports"
	"github.com/occupysaas/serenehr/internal/jobs"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/reports"
	"github.com/occupysaas/serenehr/internal/requests"
	"github.com/occupysaas/serenehr/internal/retention"
	"github.com/occupysaas/serenehr/internal/reviews"
	"github.com/occupysaas/serenehr/internal/timeoff"
)

// Config is what the server needs.
type Config struct {
	// App holds the built web app, with index.html at its root.
	App fs.FS
	DB  *pgxpool.Pool
	// URL is the site's public address without a final slash. If it's empty,
	// links use the address of each request.
	URL  string
	OIDC auth.OIDCConfig
	// Proxies are the networks of proxies whose X-Forwarded-For is true.
	Proxies []netip.Prefix
	// Company has the time zone and currency. Without it they are UTC and USD.
	Company *company.Company
	// Mail sends notification emails when SMTP is configured.
	Mail *mail.Sender
	// Retention says what may be deleted early, and whether names are only scrubbed.
	Retention retention.Settings
	// BambooHR is only set by tests, to lead requests to a made-up account.
	BambooHR http.RoundTripper
}

// New returns the handler for the whole site.
func New(c Config) (http.Handler, error) {
	// Browsers send the session cookie by themselves, so another site must not
	// be able to make them change anything here.
	crossOrigin := http.NewCrossOriginProtection()
	if c.URL != "" {
		if err := crossOrigin.AddTrustedOrigin(c.URL); err != nil {
			return nil, err
		}
	}
	crossOrigin.SetDenyHandler(httpapi.Handle(func(http.ResponseWriter, *http.Request) error {
		return httpapi.Fail(http.StatusForbidden, "Requests from another site are not allowed.")
	}))
	mux, err := routes(c)
	if err != nil {
		return nil, err
	}
	return secureHeaders(inTime(crossOrigin.Handler(oldAddress(mux)), grace), strings.HasPrefix(c.URL, "https://")), nil
}

// oldAddress also answers the older form of BambooHR's addresses,
// /api/gateway.php/{company}/v1/..., which many programs still use. This server has one
// company, so any name works.
func oldAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path, ok := withoutGateway(r.URL.Path); ok {
			changed := *r.URL
			changed.Path = path
			// The two forms of the address must stay the same.
			if changed.RawPath != "" {
				changed.RawPath, _ = withoutGateway(r.URL.RawPath)
			}
			r = r.WithContext(r.Context())
			r.URL = &changed
		}
		next.ServeHTTP(w, r)
	})
}

func withoutGateway(path string) (string, bool) {
	rest, found := strings.CutPrefix(path, "/api/gateway.php/")
	company, rest, more := strings.Cut(rest, "/")
	if !found || !more || company == "" || !httpapi.Compatible("/api/"+rest) {
		return path, false
	}
	return "/api/" + rest, true
}

func routes(c Config) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	// Also asks the database, so that a proxy sends nobody to a server without one.
	mux.HandleFunc("GET /healthz", httpapi.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := c.DB.Ping(r.Context()); err != nil {
			return httpapi.Fail(http.StatusServiceUnavailable, "The database can't be reached.")
		}
		httpapi.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	}))
	origin := func(r *http.Request) string {
		if c.URL != "" {
			return c.URL
		}
		return "http://" + r.Host
	}
	accounts := &auth.Service{DB: c.DB, Proxies: c.Proxies, Origin: origin}
	accounts.Routes(mux)
	if c.Company == nil {
		c.Company = &company.Company{}
	}
	viewer := func(h access.Handler) func(http.ResponseWriter, *http.Request, auth.User) error {
		return func(w http.ResponseWriter, r *http.Request, u auth.User) error {
			v, err := access.Load(r.Context(), c.DB, u, c.Company.Today())
			if err != nil {
				return err
			}
			return h(w, r, v)
		}
	}
	as := func(h access.Handler) http.HandlerFunc { return accounts.Require(viewer(h)) }
	browser := func(h access.Handler) http.HandlerFunc { return accounts.RequireSession(viewer(h)) }
	rounds := &reviews.Service{DB: c.DB, Company: c.Company}
	rounds.Routes(mux, as)
	(&access.Service{DB: c.DB, Reviews: rounds.Has}).Routes(mux, as)
	(&customfields.Service{DB: c.DB}).Routes(mux, as)
	rows := &history.Service{DB: c.DB, Company: c.Company}
	rows.Routes(mux, as)
	staff := &employees.Service{DB: c.DB, History: rows, Company: c.Company}
	staff.Routes(mux, as)
	holidays := &calendar.Service{DB: c.DB}
	holidays.Routes(mux, as)
	absences := &timeoff.Service{DB: c.DB, Company: c.Company}
	absences.Routes(mux, as)
	// Uploads and copies share the places for files in memory.
	papers := &files.Service{DB: c.DB, Company: c.Company}
	papers.Routes(mux, as)
	accountsThere := bamboohr.Client{Transport: c.BambooHR}
	(&imports.Service{DB: c.DB, Employees: staff, TimeOff: absences, Calendar: holidays, Files: papers, BambooHR: &accountsThere}).Routes(mux, as)
	(&bamboohr.Service{Client: accountsThere}).Routes(mux, as)
	(&audit.Service{DB: c.DB}).Routes(mux, as)
	(&approvals.Service{DB: c.DB}).Routes(mux, as)
	(&requests.Service{DB: c.DB, Company: c.Company}).Routes(mux, as)
	(&away.Service{DB: c.DB, Company: c.Company, Accounts: accounts}).Routes(mux, as, browser)
	(&directory.Service{DB: c.DB}).Routes(mux, as)
	(&reports.Service{DB: c.DB}).Routes(mux, as)
	(&goals.Service{DB: c.DB, Company: c.Company}).Routes(mux, as)
	(&retention.Service{DB: c.DB, Company: c.Company, Settings: c.Retention, Transfer: papers.Transfer}).Routes(mux, as)
	(&jobs.Service{DB: c.DB, Company: c.Company, Origin: origin}).Routes(mux, as)
	(&notifications.Service{DB: c.DB, Company: c.Company, Mail: c.Mail, Site: c.URL}).Routes(mux, as)
	if err := accounts.OIDCRoutes(mux, c.URL, c.OIDC); err != nil {
		return nil, err
	}
	// API paths never fall back to the web app: a program that asks for a
	// missing operation must not get a page with status 200.
	// Programs written for BambooHR call paths under /api too.
	missing := httpapi.Handle(func(http.ResponseWriter, *http.Request) error {
		return httpapi.Fail(http.StatusNotFound, "There is nothing at this address.")
	})
	mux.HandleFunc("/api/", missing)
	mux.Handle("/", webApp(c.App))
	return mux, nil
}

// webApp serves the built files. Any other path gets index.html, because the
// web app does its own routing.
func webApp(app fs.FS) http.Handler {
	files := http.FileServerFS(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(app, name); err == nil && !info.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				// Vite puts a content hash in these names.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(app, "index.html")
		if err != nil {
			http.Error(w, "The web app has not been built. Run `npm run build` in web/ and build the server again.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

// secureHeaders limits what a page can load and who can use it. https is for a
// site with such an address: browsers then never go there without it.
func secureHeaders(next http.Handler, https bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
