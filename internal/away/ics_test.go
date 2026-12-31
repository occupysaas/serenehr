package away

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWriteCalendar(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("שלום ", 40)
	var out bytes.Buffer
	if err := writeCalendar(&out, "Who is away", time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC), []event{
		{"away-1@serenehr", "Adler, Noa; \\ and\r\nmore\x07", "2026-07-06", "2026-07-10"},
		{"away-2@serenehr", long, "2026-12-31", "2026-12-31"},
	}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Count(text, "\n") != strings.Count(text, "\r\n") || !strings.HasSuffix(text, "END:VCALENDAR\r\n") {
		t.Error("lines must end with CRLF")
	}
	for line := range strings.SplitSeq(text, "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Errorf("%d bytes, or a letter that is cut in two: %q", len(line), line)
		}
	}
	whole := strings.ReplaceAll(text, "\r\n ", "")
	for _, want := range []string{"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:", `SUMMARY:Adler\, Noa\; \\ and\nmore` + "\r\n", "SUMMARY:" + long + "\r\n", "DTSTART;VALUE=DATE:20260706\r\nDTEND;VALUE=DATE:20260711\r\n",
		"DTSTART;VALUE=DATE:20261231\r\nDTEND;VALUE=DATE:20270101\r\n", "UID:away-1@serenehr\r\n", "DTSTAMP:20260615T120000Z\r\n"} {
		if !strings.Contains(whole, want) {
			t.Errorf("no %q in\n%s", want, whole)
		}
	}
	if strings.Count(whole, "TRANSP:TRANSPARENT\r\n") != 2 || strings.Contains(whole, "METHOD") {
		t.Error("events must not block one's own time, and they aren't invitations")
	}
}
