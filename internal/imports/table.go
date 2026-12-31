// Package imports puts people from a file into SereneHR. The file comes with each step and is
// never kept.
package imports

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/web/src/locales"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

const (
	mostPeople  = 5000
	mostColumns = 200
)

// Table is what a file has: the names of its columns, and a line for each person.
type Table struct {
	Header []string
	Lines  []Line
}

// Line has as many cells as the header.
type Line struct {
	// Number is where it starts in the file. The first line is 1.
	Number int
	Cells  []string
}

// unreadable is an error about the file. The interface translates it by the reason.
func unreadable(reason string, line int, format string, values ...any) error {
	about := map[string]string{"reason": reason}
	if line > 0 {
		about["line"] = strconv.Itoa(line)
	}
	return &httpapi.Error{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, values...), Fields: about}
}

// ReadTable reads a CSV file. An error is an *httpapi.Error that says which line is wrong.
func ReadTable(data []byte) (*Table, error) {
	text, err := decode(data)
	if err != nil {
		return nil, err
	}
	lines := reader(text, separator(text))
	var t Table
	for {
		cells, err := lines.Read()
		if err == io.EOF {
			break
		}
		var wrong *csv.ParseError
		if errors.As(err, &wrong) {
			return nil, unreadable("quotes", wrong.StartLine, "Line %d can't be read. A quotation mark is in the wrong place, or one is missing.", wrong.StartLine)
		}
		if err != nil {
			return nil, err
		}
		if blank(cells) {
			continue
		}
		for i, cell := range cells {
			cells[i] = strings.TrimSpace(withoutMark(strings.TrimSpace(cell)))
		}
		if t.Header == nil {
			if len(cells) > mostColumns {
				return nil, unreadable("columns", 0, "A file can have at most %d columns.", mostColumns)
			}
			t.Header = cells
			continue
		}
		number, _ := lines.FieldPos(0)
		if len(cells) > len(t.Header) {
			return nil, unreadable("cells", number, "Line %d has %d cells, but there are only %d columns.", number, len(cells), len(t.Header))
		}
		if len(t.Lines) == mostPeople {
			return nil, unreadable("people", 0, "A file can have at most 5,000 people.")
		}
		cells = append(cells, make([]string, len(t.Header)-len(cells))...)
		t.Lines = append(t.Lines, Line{number, cells})
	}
	if len(t.Lines) == 0 {
		return nil, unreadable("empty", 0, "There are no people in this file. The first line has the names of the columns, and each line below it is a person.")
	}
	joinCurrencies(&t)
	return &t, nil
}

// currencyColumns are the forms of the name that our own reports give a currency, such as
// "{name}: currency".
var currencyColumns = sync.OnceValue(func() (all []string) {
	for _, l := range locales.Languages() {
		all = append(all, mail.Translate(l.Code, "reports.currency"))
	}
	return all
})

// joinCurrencies puts an amount and its currency into one cell. Our own reports have two
// columns for them, so that a spreadsheet can add up the amounts.
func joinCurrencies(t *Table) {
	for i := len(t.Header) - 1; i > 0; i-- {
		amount := t.Header[i-1]
		if amount == "" || !slices.ContainsFunc(currencyColumns(), func(form string) bool {
			return strings.ReplaceAll(form, "{name}", amount) == t.Header[i]
		}) {
			continue
		}
		t.Header = slices.Delete(t.Header, i, i+1)
		for at := range t.Lines {
			cells := t.Lines[at].Cells
			// Both say "No access" for someone who may not see them.
			if cells[i-1] != "" && cells[i] != "" && cells[i] != cells[i-1] {
				cells[i-1] += " " + cells[i]
			}
			t.Lines[at].Cells = slices.Delete(cells, i, i+1)
		}
	}
}

func blank(cells []string) bool {
	return !slices.ContainsFunc(cells, func(cell string) bool { return strings.TrimSpace(cell) != "" })
}

// decode reads UTF-8, UTF-16 with its mark, and what Windows wrote before.
func decode(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xfe")), bytes.HasPrefix(data, []byte("\xfe\xff")):
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)
		if err != nil {
			return "", unreadable("notCsv", 0, "The file isn't a CSV file.")
		}
		data = decoded
	case utf8.Valid(data):
		data = bytes.TrimPrefix(data, []byte("\ufeff"))
	default:
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return "", unreadable("notCsv", 0, "The file isn't a CSV file.")
		}
		data = decoded
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", unreadable("notCsv", 0, "The file isn't a CSV file: it has zero bytes.")
	}
	return string(data), nil
}

func reader(text string, separator rune) *csv.Reader {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = separator
	r.FieldsPerRecord = -1
	return r
}

// separator finds what is between the cells: whichever gives the most of the first lines as
// many cells as the header, and then the most cells.
func separator(text string) rune {
	best, bestSame, bestWidth := ',', 0, 1
	for _, candidate := range []rune{',', ';', '\t'} {
		r := reader(text, candidate)
		width, same := 0, 0
		for range 20 {
			cells, err := r.Read()
			if err != nil {
				break
			}
			if width == 0 && !blank(cells) {
				width = len(cells)
			}
			if len(cells) == width {
				same++
			}
		}
		if width > 1 && (same > bestSame || same == bestSame && width > bestWidth) {
			best, bestSame, bestWidth = candidate, same, width
		}
	}
	return best
}

// Our reports put an apostrophe before what a spreadsheet could run as a formula: see harmless
// in internal/reports. These find it again.
var (
	markAtStart = regexp.MustCompile(`^'([\t\r\n]|[\s"]*[=+\-@＝＋－＠])`)
	markInside  = regexp.MustCompile(`([,;\t\r\n][\s"]*)'([=+\-@＝＋－＠])`)
)

func withoutMark(text string) string {
	return markInside.ReplaceAllString(markAtStart.ReplaceAllString(text, "$1"), "$1$2")
}
