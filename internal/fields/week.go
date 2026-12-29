package fields

import (
	"regexp"
	"strconv"
	"strings"
)

// Hours is how long someone works on each weekday, from Monday to Sunday.
type Hours [7]float64

var hours = regexp.MustCompile(`^\d{1,2}(\.\d{1,2})?$`)

// ParseWeek reads hours such as 8,8,8,8,8,0,0.
func ParseWeek(text string) (Hours, bool) {
	var week Hours
	days := strings.Split(text, ",")
	if len(days) != 7 {
		return week, false
	}
	for i, day := range days {
		day = strings.TrimSpace(day)
		value, err := strconv.ParseFloat(day, 64)
		if err != nil || !hours.MatchString(day) || value > 24 {
			return week, false
		}
		week[i] = value
	}
	return week, true
}

func (h Hours) String() string {
	var days []string
	for _, value := range h {
		days = append(days, strconv.FormatFloat(value, 'f', -1, 64))
	}
	return strings.Join(days, ",")
}
