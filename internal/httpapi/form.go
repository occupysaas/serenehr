package httpapi

import (
	"bufio"
	"bytes"
	"io"
	"mime"
	"net/http"
)

// IsForm says whether the body is a form with parts. BambooHR's PHP library sends one without
// saying so: its first line is the boundary, which this puts into the header. The error is one
// from reading that line.
func IsForm(r *http.Request) (bool, error) {
	const form = "multipart/form-data"
	if r.Header.Get("Content-Type") != "" {
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		return kind == form, nil
	}
	body := bufio.NewReader(r.Body)
	r.Body = struct {
		io.Reader
		io.Closer
	}{body, r.Body}
	start, err := body.Peek(2 + 70 + 2) // dashes, the longest boundary, end of the line
	line, _, found := bytes.Cut(start, []byte("\r\n"))
	boundary, dashes := bytes.CutPrefix(line, []byte("--"))
	if !found || !dashes {
		if err == io.EOF {
			err = nil
		}
		return false, err
	}
	r.Header.Set("Content-Type", mime.FormatMediaType(form, map[string]string{"boundary": string(boundary)}))
	return true, nil
}
