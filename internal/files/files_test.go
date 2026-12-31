package files

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/occupysaas/serenehr/internal/httpapi"
)

func TestCleanFileName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "offer-letter.pdf", "offer-letter.pdf"},
		{"unix path", "../../etc/passwd", "passwd"},
		{"windows path", `C:\Users\hr\docs\w4.pdf`, "w4.pdf"},
		{"hebrew with RLM U+200F", "חוזה\u200f העסקה.pdf", "חוזה העסקה.pdf"},
		{"bidi override", "report\u202egnp.exe", "reportgnp.exe"},
		{"control chars and NUL", "a\x00b\r\nc\td.txt", "abcd.txt"},
		{"leading dots", "...hidden.txt", "hidden.txt"},
		{"only junk falls back to file", "../../\u202e\x00\u200f...", "file"},
		{"long name keeps extension", strings.Repeat("a", 250) + ".pdf", strings.Repeat("a", 196) + ".pdf"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := CleanFileName(tc.in); got != tc.want {
				t.Errorf("CleanFileName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestContentDisposition(t *testing.T) {
	t.Parallel()
	got := contentDisposition("חוזה\u200f \"draft\";.pdf")
	if !strings.HasPrefix(got, `attachment; filename="`) {
		t.Fatalf("unexpected header: %s", got)
	}
	if strings.Contains(got, "\r") || strings.Contains(got, "\n") || strings.Contains(got, "\u200f") {
		t.Fatalf("unsafe chars in header: %q", got)
	}
	if !strings.Contains(got, "filename*=UTF-8''") {
		t.Fatalf("missing UTF-8 filename*: %s", got)
	}
}

func TestSlugifyRunes(t *testing.T) {
	t.Parallel()
	// 40 Hebrew letters = 80 UTF-8 bytes; cutting at 64 bytes would split a rune in half.
	hebrew := strings.Repeat("אבגדה", 16) // 80 runes, 160 bytes
	got := slugify(hebrew)
	if !utf8.ValidString(got) {
		t.Fatalf("slugify(%q) produced invalid UTF-8: %q", hebrew, got)
	}
	if runes := len([]rune(got)); runes != 64 {
		t.Fatalf("slugify(hebrew) rune len = %d, want 64", runes)
	}

	accented := strings.Repeat("éàü", 25) // 75 runes, 150 bytes
	gotAcc := slugify(accented)
	if !utf8.ValidString(gotAcc) || len([]rune(gotAcc)) != 64 {
		t.Fatalf("slugify(accented) = %q (valid=%v, runes=%d)", gotAcc, utf8.ValidString(gotAcc), len([]rune(gotAcc)))
	}

	// Trailing dash right at rune 64 is trimmed.
	withDash := strings.Repeat("a", 63) + " " + "bbbb"
	if gotDash := slugify(withDash); gotDash != strings.Repeat("a", 63) {
		t.Fatalf("slugify trailing dash = %q, want 63 'a's", gotDash)
	}
}

func TestTransferLimiter(t *testing.T) {
	t.Parallel()
	lim := newTransferLimiter(3, 2)

	// User A can take 2 slots, then hits per-user cap (3rd fails immediately with wait=0).
	rA1, ok, err := lim.acquire(t.Context(), "user-a", 0)
	if err != nil || !ok {
		t.Fatalf("A1: ok=%v err=%v", ok, err)
	}
	rA2, ok, err := lim.acquire(t.Context(), "user-a", 0)
	if err != nil || !ok {
		t.Fatalf("A2: ok=%v err=%v", ok, err)
	}
	if _, ok, err := lim.acquire(t.Context(), "user-a", 0); err != nil || ok {
		t.Fatalf("A3 should be refused by per-user cap: ok=%v err=%v", ok, err)
	}

	// User B is NOT starved by user A: takes global slot #3.
	rB1, ok, err := lim.acquire(t.Context(), "user-b", 0)
	if err != nil || !ok {
		t.Fatalf("B1: ok=%v err=%v", ok, err)
	}
	// Global cap (3) is now full: user C is refused immediately with wait=0.
	if _, ok, err := lim.acquire(t.Context(), "user-c", 0); err != nil || ok {
		t.Fatalf("C1 should be refused by global cap: ok=%v err=%v", ok, err)
	}

	// Cancelled context while waiting returns context.Canceled immediately.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok, err := lim.acquire(ctx, "user-c", defaultTransferWait); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("cancelled acquire: ok=%v err=%v", ok, err)
	}

	// Releasing A1 wakes up a waiting caller deterministically.
	gotC := make(chan func(), 1)
	go func() {
		rel, ok, err := lim.acquire(t.Context(), "user-c", defaultTransferWait)
		if err != nil || !ok {
			t.Errorf("waiting C1: ok=%v err=%v", ok, err)
			return
		}
		gotC <- rel
	}()
	rA1()
	rC1 := <-gotC
	rC1()
	rA2()
	rB1()

	// Calling acquireTransfer when full sets Retry-After and returns 503.
	zero := 0 * defaultTransferWait
	svc := &Service{MaxTransfers: 1, MaxTransfersPerUser: 1, TransferWait: &zero}
	req := httptest.NewRequest(http.MethodPost, "/api/serenehr/1/employees/1/files", nil)
	w1 := httptest.NewRecorder()
	rel1, err := svc.acquireTransfer(w1, req, "u1")
	if err != nil {
		t.Fatalf("first acquireTransfer: %v", err)
	}
	defer rel1()

	w2 := httptest.NewRecorder()
	_, err = svc.acquireTransfer(w2, req, "u2")
	var apiErr *httpapi.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("second acquireTransfer err = %v, want 503", err)
	}
	if got := w2.Header().Get("Retry-After"); got != transferRetryAfterSeconds {
		t.Fatalf("Retry-After = %q, want %q", got, transferRetryAfterSeconds)
	}
}

func TestReadUploadAbortedReturns400(t *testing.T) {
	t.Parallel()
	svc := &Service{}
	// Multipart body truncated right in the middle of the file part (no closing boundary).
	truncated := "--testboundary\r\n" +
		"Content-Disposition: form-data; name=\"category\"\r\n\r\n1\r\n" +
		"--testboundary\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"cut.pdf\"\r\n\r\n" +
		"%PDF-1.4 truncated-bytes-without-ending"
	req := httptest.NewRequest(http.MethodPost, "/api/serenehr/1/employees/1/files", strings.NewReader(truncated))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=testboundary")
	w := httptest.NewRecorder()

	_, err := svc.readUpload(w, req)
	var apiErr *httpapi.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		t.Fatalf("aborted upload err = %v, want 400 *httpapi.Error", err)
	}
}

// lateBody is a request body whose time has run out.
type lateBody struct{ until time.Time }

func (b *lateBody) EndBy(at time.Time)       { b.until = at }
func (b *lateBody) Read([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }
func (b *lateBody) Close() error             { return nil }

func TestReadUploadGetsATimeLimit(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"multipart/form-data; boundary=testboundary", ""} {
		body := &lateBody{}
		req := httptest.NewRequest(http.MethodPost, "/api/serenehr/1/employees/1/files", body)
		req.Header.Set("Content-Type", kind)
		_, err := (&Service{}).readUpload(httptest.NewRecorder(), req)
		if body.until.IsZero() {
			t.Errorf("%q: the upload has no time limit", kind)
		}
		var apiErr *httpapi.Error
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusRequestTimeout {
			t.Errorf("%q: late upload err = %v, want 408", kind, err)
		}
	}
}
