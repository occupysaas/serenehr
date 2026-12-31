package server

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// A handler can end a request earlier than its speed would. Here the sender stops halfway
// and would otherwise have an hour.
func TestBodyEndsWhenTheHandlerSays(t *testing.T) {
	t.Parallel()
	got := make(chan error, 1)
	server := httptest.NewServer(inTime(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := r.Body.(interface{ EndBy(time.Time) })
		if !ok {
			got <- errors.New("the body has no EndBy")
			return
		}
		body.EndBy(time.Now().Add(50 * time.Millisecond))
		_, err := io.ReadAll(r.Body)
		got <- err
		w.WriteHeader(http.StatusRequestTimeout)
	}), time.Hour))
	defer server.Close()
	body, send := io.Pipe()
	defer func() { _ = send.Close() }()
	go func() { _, _ = send.Write([]byte("half")) }()
	req, err := http.NewRequestWithContext(t.Context(), "POST", server.URL, body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err == nil {
		_ = res.Body.Close()
	}
	if err := <-got; !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("reading ended with %v", err)
	}
}
