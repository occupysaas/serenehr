package away

import (
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// event is an entry of a calendar that takes whole days. End is the last one.
type event struct{ UID, Title, Start, End string }

// writeCalendar writes events in the iCalendar format, RFC 5545.
func writeCalendar(w io.Writer, name string, now time.Time, events []event) error {
	var out strings.Builder
	line := func(text string) {
		// A line has at most 75 bytes. The next ones begin with a space.
		for size := 75; len(text) > size; size = 74 {
			at := size
			for !utf8.RuneStart(text[at]) {
				at--
			}
			out.WriteString(text[:at] + "\r\n ")
			text = text[at:]
		}
		out.WriteString(text + "\r\n")
	}
	day := func(text string) string { return strings.ReplaceAll(text, "-", "") }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//OccupySaaS//SereneHR//EN")
	line("X-WR-CALNAME:" + escape(name))
	// How often to look again, for the apps that ask. RFC 7986 has the first form.
	line("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	line("X-PUBLISHED-TTL:PT1H")
	for _, e := range events {
		line("BEGIN:VEVENT")
		line("UID:" + e.UID)
		line("DTSTAMP:" + now.UTC().Format("20060102T150405Z"))
		line("DTSTART;VALUE=DATE:" + day(e.Start))
		line("DTEND;VALUE=DATE:" + day(addDays(e.End, 1)))
		line("SUMMARY:" + escape(e.Title))
		// Someone else's absence doesn't make one busy.
		line("TRANSP:TRANSPARENT")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	_, err := io.WriteString(w, out.String())
	return err
}

// escape makes any text safe inside of a line.
func escape(text string) string {
	text = strings.NewReplacer(`\`, `\\`, ",", `\,`, ";", `\;`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`).Replace(text)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
