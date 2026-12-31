package imports

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/occupysaas/serenehr/internal/fields"
)

// How dates are written: with the year, the day or the month first.
const (
	ymd = "ymd"
	dmy = "dmy"
	mdy = "mdy"
)

var (
	yearFirst = regexp.MustCompile(`^(\d{4})([-/.])(\d{1,2})([-/.])(\d{1,2})$`)
	yearLast  = regexp.MustCompile(`^(\d{1,2})([-/.])(\d{1,2})([-/.])(\d{4})$`)
)

// parts are the three numbers of a date, if it has the form.
func parts(form *regexp.Regexp, text string) (a, b, c int, ok bool) {
	m := form.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil || m[2] != m[4] {
		return 0, 0, 0, false
	}
	a, _ = strconv.Atoi(m[1])
	b, _ = strconv.Atoi(m[3])
	c, _ = strconv.Atoi(m[5])
	return a, b, c, true
}

// dateOrder looks at all dates together, because 03/04/2026 alone can be read in two ways. If
// they can all be, it isn't sure. If they contradict each other, there is no order.
func dateOrder(values []string) (order string, sure bool) {
	last, dayFirst, monthFirst, both := false, false, false, false
	for _, text := range values {
		a, b, _, ok := parts(yearLast, text)
		if !ok || a > 12 && b > 12 {
			continue
		}
		last = true
		switch {
		case a > 12:
			dayFirst = true
		case b > 12:
			monthFirst = true
		case a != b:
			both = true
		}
	}
	switch {
	case !last:
		return ymd, true
	case dayFirst && monthFirst:
		return "", false
	case monthFirst:
		return mdy, true
	default:
		return dmy, dayFirst || !both
	}
}

// readDate turns a date into one like 2026-12-31. One with the year first needs no order.
func readDate(text, order string) (string, bool) {
	year, month, day, ok := parts(yearFirst, text)
	if !ok {
		switch order {
		case dmy:
			day, month, year, ok = parts(yearLast, text)
		case mdy:
			month, day, year, ok = parts(yearLast, text)
		}
	}
	date := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	if !ok || !fields.ValidDate(date) {
		return "", false
	}
	return date, true
}

var (
	number    = regexp.MustCompile(`^\d+(?:[.,]\d+)*$`)
	currency  = regexp.MustCompile(`^([A-Za-z]{3})?([^A-Za-z]*?)([A-Za-z]{3})?$`)
	thousands = map[string]*regexp.Regexp{
		".": regexp.MustCompile(`^(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?$`),
		",": regexp.MustCompile(`^(?:\d{1,3}(?:\.\d{3})+|\d+)(?:,\d+)?$`),
	}
	signs = map[string]string{"€": "EUR", "£": "GBP", "$": ""}
	// dollars are the currencies that write "$".
	dollars = []string{"USD", "CAD", "AUD", "NZD", "SGD", "HKD", "TWD"}
)

// amount takes the currency off a number. It is a code, a sign or "".
func amount(text string) (digits, code, sign string, ok bool) {
	text = strings.Map(func(r rune) rune {
		// Spaces and apostrophes only group digits.
		if unicode.IsSpace(r) || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, text)
	m := currency.FindStringSubmatch(text)
	if m == nil || m[1] != "" && m[3] != "" {
		return "", "", "", false
	}
	digits, code = m[2], strings.ToUpper(m[1]+m[3])
	for s := range signs {
		if rest, found := strings.CutPrefix(digits, s); found {
			digits, sign = rest, s
		} else if rest, found := strings.CutSuffix(digits, s); found {
			digits, sign = rest, s
		}
		if sign != "" {
			break
		}
	}
	return digits, code, sign, number.MatchString(digits)
}

// decimalMark looks at all amounts together, because 52.000 alone can be read in two ways. If
// they all can be, it isn't sure. If they contradict each other, there is none.
func decimalMark(values []string) (mark string, sure bool) {
	seen := map[string]bool{}
	both := false
	other := map[string]string{".": ",", ",": "."}
	for _, text := range values {
		digits, _, _, ok := amount(text)
		if !ok {
			continue
		}
		at := strings.LastIndexAny(digits, ".,")
		if at < 0 {
			continue
		}
		last := digits[at : at+1]
		before, after := digits[:at], digits[at+1:]
		switch {
		case strings.Contains(before, last):
			// It comes more than once, so it groups digits.
			seen[other[last]] = true
		case strings.Contains(before, other[last]), len(after) != 3, len(before) > 3, before[0] == '0':
			seen[last] = true
		default:
			both = true
		}
	}
	switch {
	case seen["."] && seen[","]:
		return "", false
	case seen[","]:
		return ",", true
	default:
		return ".", seen["."] || !both
	}
}

// readNumber turns a number into one like 52000.00, with the digits after the mark as they are.
func readNumber(digits, mark string) (string, bool) {
	form := thousands[mark]
	if form == nil || !form.MatchString(digits) {
		return "", false
	}
	if mark == "," {
		digits = strings.ReplaceAll(digits, ".", "")
		return strings.ReplaceAll(digits, ",", "."), true
	}
	return strings.ReplaceAll(digits, ",", ""), true
}

// readAmount turns an amount into one like 52000.00 USD. company is the currency of those that
// name none.
func readAmount(text, mark, company string) (string, bool) {
	digits, code, sign, ok := amount(text)
	if !ok {
		return "", false
	}
	switch {
	case sign == "$" && code == "":
		code = company
		fallthrough
	case sign == "$":
		if !slices.Contains(dollars, code) {
			return "", false
		}
	case sign != "" && code != "" && code != signs[sign]:
		return "", false
	case sign != "":
		code = signs[sign]
	case code == "":
		code = company
	}
	digits, ok = readNumber(digits, mark)
	if !ok {
		return "", false
	}
	return fields.CleanMoney(digits+" "+code, company)
}
