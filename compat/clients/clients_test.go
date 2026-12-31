//go:build clients

// Package clients runs BambooHR's own libraries, as they are published, against SereneHR.
// It needs Docker or Podman: scripts/test-local.sh clients.
package clients

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/server"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

const password = "correct horse battery"

func TestPython(t *testing.T) { t.Parallel(); check(t, "python") }
func TestPHP(t *testing.T)    { t.Parallel(); check(t, "php") }

func check(t *testing.T, client string) {
	name := "serenehr-client-" + client
	if out, err := exec.CommandContext(t.Context(), "docker", "build", "-q", "-t", name, client).CombinedOutput(); err != nil {
		t.Fatalf("build the image: %v\n%s", err, out)
	}

	db := storetest.New(t)
	// Nobody approves what they asked for themselves, so it takes two.
	for email, name := range map[string]string{"ada@example.com": "Ada Bello", "omar@example.com": "Omar Haddad"} {
		if _, err := auth.AddUser(t.Context(), db, auth.User{Email: email, Name: name, Administrator: true}, password); err != nil {
			t.Fatal(err)
		}
	}
	// A colleague may see that someone is away, but not why.
	if _, err := auth.AddUser(t.Context(), db, auth.User{Email: "kim@example.com", Name: "Kim Lund"}, password); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO employees (first_name, last_name, hire_date, user_id) SELECT 'Kim', 'Lund', '2020-01-01', id FROM users WHERE email = 'kim@example.com'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), "UPDATE company_settings SET away_everyone = true"); err != nil {
		t.Fatal(err)
	}
	handler, err := server.New(server.Config{App: fstest.MapFS{}, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	used := &record{}
	// Both libraries refuse http.
	srv := httptest.NewTLSServer(used.around(handler))
	t.Cleanup(srv.Close)

	// The libraries can't do these yet: a key, and a policy to give.
	jar, _ := cookiejar.New(nil)
	browser := srv.Client()
	browser.Jar = jar
	post := func(path, body string) map[string]string {
		t.Helper()
		answer, err := browser.Post(srv.URL+"/api/serenehr/1"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = answer.Body.Close() }()
		if answer.StatusCode >= 300 {
			t.Fatalf("%s: %s", path, answer.Status)
		}
		var all map[string]any
		_ = json.NewDecoder(answer.Body).Decode(&all)
		texts := map[string]string{}
		for name, value := range all {
			texts[name] = fmt.Sprint(value)
		}
		return texts
	}
	post("/session", fmt.Sprintf(`{"email":"omar@example.com","password":%q}`, password))
	approver := post("/tokens", `{"name":"Library"}`)["token"]
	post("/session", fmt.Sprintf(`{"email":"kim@example.com","password":%q}`, password))
	colleague := post("/tokens", `{"name":"Library"}`)["token"]
	post("/session", fmt.Sprintf(`{"email":"ada@example.com","password":%q}`, password))
	key := post("/tokens", `{"name":"Library"}`)["token"]
	category := post("/time-off/types", `{"name":"Vacation","units":"days"}`)["id"]
	policy := post("/time-off/types/"+category+"/policies", `{"name":"Full-time","kind":"manual"}`)["id"]
	growing := post("/time-off/types/"+category+"/policies", `{"name":"Growing","kind":"accruing","schedule":{"every":"month","carryOver":"01-01","levels":[{"after":0,"unit":"days","amount":"1"}]}}`)["id"]

	site := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(site, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	var photo bytes.Buffer
	if err := png.Encode(&photo, blank()); err != nil {
		t.Fatal(err)
	}
	write("photo.png", photo.Bytes())
	// The temporary folder is only for its owner, and the container may be someone else.
	if err := os.Chmod(site, 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--network=host", "-v", site+":/site:ro", "-e", "SITE="+srv.URL,
		"-e", "SSL_CERT_FILE=/site/ca.pem", "-e", "API_KEY="+key, "-e", "APPROVER_KEY="+approver, "-e", "COLLEAGUE_KEY="+colleague, "-e", "CATEGORY="+category, "-e", "POLICY="+policy, "-e", "GROWING="+growing, name).CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "done") {
		t.Fatalf("%v\n%s\nRefused requests:\n%s", err, out, strings.Join(used.refused, "\n"))
	}
	for _, missing := range used.missing(t) {
		t.Errorf("%s wasn't used: add it to compat/clients/%s", missing, client)
	}
}

func blank() image.Image { return image.NewGray(image.Rect(0, 0, 200, 200)) }

// record keeps which requests worked, and what was wrong about the others.
type record struct {
	sync.Mutex
	worked, refused []string
}

func (r *record) around(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		request := req.Method + " " + req.URL.Path
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		status := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(status, req)
		r.Lock()
		defer r.Unlock()
		if status.status < 400 {
			r.worked = append(r.worked, request)
		} else {
			r.refused = append(r.refused, fmt.Sprintf("%d %s?%s %.300q", status.status, request, req.URL.RawQuery, body))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Unwrap is for http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// missing lists the operations of BambooHR's API that SereneHR has and that never worked.
func (r *record) missing(t *testing.T) []string {
	t.Helper()
	var contract struct {
		Paths map[string]map[string]json.RawMessage
	}
	var operations struct{ Built map[string][]string }
	for name, into := range map[string]any{"openapi.json": &contract, "operations.json": &operations} {
		data, err := os.ReadFile("../../api/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, into); err != nil {
			t.Fatal(err)
		}
	}
	at := map[string]string{}
	for path, methods := range contract.Paths {
		for method, raw := range methods {
			var one struct{ OperationID string }
			if json.Unmarshal(raw, &one) == nil && one.OperationID != "" {
				at[one.OperationID] = strings.ToUpper(method) + " " + path
			}
		}
	}
	var missing []string
	r.Lock()
	defer r.Unlock()
	for _, item := range operations.Built {
		for _, id := range item {
			if at[id] == "" {
				t.Fatalf("%s isn't in the contract", id)
			}
			pattern := regexp.MustCompile("^" + regexp.MustCompile(`\\\{\w+\\\}`).ReplaceAllString(regexp.QuoteMeta(at[id]), `[^/]+`) + "$")
			found := false
			for _, request := range r.worked {
				found = found || pattern.MatchString(request)
			}
			if !found {
				missing = append(missing, id)
			}
		}
	}
	return missing
}
