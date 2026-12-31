// Package bamboohr reads from a company's BambooHR account while it moves to SereneHR. The
// person gives the key with each request, and nothing of it or of the answers is kept.
//
// The operations and names are those of the API description in BambooHR's MIT-licensed
// libraries: BambooHR/bhr-api-python, commit fc42f13a26808132c8adea7d199c853cfb6eee48.
package bamboohr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	domain = ".bamboohr.com"
	// mostBytes is how much one answer can have.
	mostBytes = 16 << 20
	// longest is how long one answer can take.
	longest = 60 * time.Second
	// mostWait is the longest wait that we pass on.
	mostWait = 600
)

var sitePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// Site is the name of an account from what somebody typed: the name, or the address with it.
// Nothing else is ever put before BambooHR's domain, so a request can't go anywhere else.
func Site(text string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(text))
	if rest, ok := strings.CutPrefix(name, "https://"); ok {
		name, _, _ = strings.Cut(rest, "/")
	}
	name = strings.TrimSuffix(name, domain)
	return name, sitePattern.MatchString(name)
}

// Client sends requests to BambooHR.
type Client struct {
	// Transport is only set by tests. Nil is the usual one.
	Transport http.RoundTripper
}

// refused is an error for the page, with a reason that it translates. It never has anything
// that BambooHR sent.
func refused(status int, reason, message string) *httpapi.Error {
	return &httpapi.Error{Status: status, Message: message, Fields: map[string]string{"reason": reason}}
}

func reasonOf(err error) string {
	var known *httpapi.Error
	if errors.As(err, &known) {
		return known.Fields["reason"]
	}
	return ""
}

// get reads one address. into gets numbers as they were written.
func (c *Client) get(ctx context.Context, site, key, path string, query url.Values, into any) error {
	down := func() error {
		if err := ctx.Err(); err != nil {
			return err // Whoever asked is gone.
		}
		return refused(http.StatusBadGateway, "down", "BambooHR didn't answer.")
	}
	limited, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	address := url.URL{Scheme: "https", Host: site + domain, Path: "/api/v1/" + path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(limited, http.MethodGet, address.String(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(key, "x")
	req.Header.Set("Accept", "application/json")
	// A redirect could take the key to another server.
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return down()
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusOK:
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return refused(http.StatusUnprocessableEntity, "moved", "There is no account at this address.")
	case res.StatusCode == http.StatusUnauthorized:
		return refused(http.StatusUnprocessableEntity, "key", "BambooHR doesn't accept this key.")
	case res.StatusCode == http.StatusForbidden:
		return refused(http.StatusUnprocessableEntity, "forbidden", "This key may not read this.")
	case res.StatusCode == http.StatusNotFound:
		return refused(http.StatusUnprocessableEntity, "missing", "BambooHR doesn't have this.")
	case res.StatusCode == http.StatusTooManyRequests, res.StatusCode == http.StatusServiceUnavailable:
		busy := refused(http.StatusTooManyRequests, "busy", "BambooHR asks to wait.")
		if wait := waitFor(res.Header.Get("Retry-After"), time.Now()); wait > 0 {
			busy.Fields["wait"] = strconv.Itoa(wait)
		}
		return busy
	case res.StatusCode == http.StatusBadRequest && query.Get("page[after]") != "":
		return refused(http.StatusUnprocessableEntity, "cursor", "The list has to be read from the start again.")
	default:
		return down()
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, mostBytes+1))
	if len(data) > mostBytes {
		return refused(http.StatusBadGateway, "tooLarge", "BambooHR's answer is too large.")
	}
	if err != nil {
		return down()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(into) != nil {
		return unreadable()
	}
	return nil
}

func unreadable() error {
	return refused(http.StatusBadGateway, "unreadable", "BambooHR's answer can't be read.")
}

// waitFor reads Retry-After, which is a number of seconds or a time. 0 is that it doesn't say.
func waitFor(text string, now time.Time) int {
	seconds, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		at, err := http.ParseTime(text)
		if err != nil {
			return 0
		}
		seconds = int(at.Sub(now).Seconds())
	}
	return min(max(seconds, 0), mostWait)
}
