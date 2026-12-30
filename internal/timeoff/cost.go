package timeoff

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/occupysaas/serenehr/internal/calendar"
)

// Amount is a part of an hour or a day in ten-thousandths, so that sums are exact.
type Amount int64

const one Amount = 10000

// ParseAmount reads a number such as -2.5 with at most 4 decimals.
func ParseAmount(text string) (Amount, bool) {
	if !amounts.MatchString(text) {
		return 0, false
	}
	whole, part, _ := strings.Cut(strings.TrimPrefix(text, "-"), ".")
	n, err := strconv.ParseInt(whole+(part + "0000")[:4], 10, 64)
	if strings.HasPrefix(text, "-") {
		n = -n
	}
	return Amount(n), err == nil
}

func (a Amount) String() string {
	sign := ""
	if a < 0 {
		sign, a = "-", -a
	}
	part := strings.TrimRight(strconv.FormatInt(int64(one+a%one), 10)[1:], "0")
	if part != "" {
		part = "." + part
	}
	return sign + strconv.FormatInt(int64(a/one), 10) + part
}

// unreadable stands for text that isn't an amount. Every check refuses it.
const unreadable Amount = math.MinInt64

// MarshalText and UnmarshalText let JSON have amounts as text, as everywhere in the API.
func (a Amount) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

// UnmarshalText doesn't fail, so that the check can name the field.
func (a *Amount) UnmarshalText(text []byte) error {
	var ok bool
	if *a, ok = ParseAmount(string(text)); !ok {
		*a = unreadable
	}
	return nil
}

// fixed has so many decimals, from 0 to 4, rounded half away from zero.
func (a Amount) fixed(decimals int) string {
	step := one
	for range decimals {
		step /= 10
	}
	half := step / 2
	if a < 0 {
		half = -half
	}
	rounded := (a + half) / step * step
	sign := ""
	if rounded < 0 {
		sign, rounded = "-", -rounded
	}
	text := sign + strconv.FormatInt(int64(rounded/one), 10)
	if decimals > 0 {
		text += "." + strconv.FormatInt(int64(one+rounded%one), 10)[1:][:decimals]
	}
	return text
}

// Cost is what a day takes from a balance, or gives to it.
type Cost struct {
	Day    string
	Amount Amount
}

// full is what each working day costs. Days without work aren't in it.
func full(days []calendar.Day, units string) []Cost {
	costs := []Cost{}
	for _, day := range days {
		if day.Hours <= 0 {
			continue
		}
		amount := one
		if units == "hours" {
			amount = Amount(math.Round(day.Hours * float64(one)))
		}
		costs = append(costs, Cost{day.Date, amount})
	}
	return costs
}

// The messages for whoever asks.
const (
	costsNothing = "There is no working day in it."
	costsMore    = "It is more than the working days have."
)

// chosen takes what someone wants of each day. The text says what is wrong with it.
func chosen(full []Cost, want map[string]Amount) ([]Cost, string) {
	costs, left := []Cost{}, 0
	for _, amount := range want {
		if amount != 0 {
			left++
		}
	}
	for _, day := range full {
		amount := want[day.Day]
		if amount == 0 {
			continue
		}
		if amount < 0 || amount > day.Amount {
			return nil, costsMore
		}
		costs = append(costs, Cost{day.Day, amount})
		left--
	}
	switch {
	case left > 0:
		return nil, costsMore
	case len(costs) == 0:
		return nil, costsNothing
	}
	return costs, ""
}

// spread fills the days in their order until total is used up.
func spread(full []Cost, total Amount) ([]Cost, string) {
	costs := []Cost{}
	if total <= 0 || len(full) == 0 {
		return nil, costsNothing
	}
	for _, day := range full {
		if total == 0 {
			break
		}
		amount := min(total, day.Amount)
		costs = append(costs, Cost{day.Day, amount})
		total -= amount
	}
	if total > 0 {
		return nil, costsMore
	}
	return costs, ""
}

// lowest is the smallest balance after any day from the first day of ask on, and which day
// that is. entries are all entries, with the other requests that wait as negative amounts.
func lowest(entries, ask []Cost) (Amount, string) {
	days := map[string]Amount{}
	for _, entry := range entries {
		days[entry.Day] += entry.Amount
	}
	first := ""
	for _, cost := range ask {
		days[cost.Day] -= cost.Amount
		if first == "" || cost.Day < first {
			first = cost.Day
		}
	}
	order := make([]string, 0, len(days))
	for day := range days {
		order = append(order, day)
	}
	slices.Sort(order)
	var balance, low Amount
	when := ""
	for _, day := range order {
		balance += days[day]
		if day >= first && (when == "" || balance < low) {
			low, when = balance, day
		}
	}
	return low, when
}

// inAddition is what a change that waits can take beside the time that it replaces. Only one of
// the two becomes true, so on each day the balance is the lower one of both. change has what
// each day takes more, or less, in the order of the days. The answer is entries for lowest.
func inAddition(change []Cost) []Cost {
	entries := make([]Cost, 0, len(change))
	var more, counted Amount
	for _, day := range change {
		more += day.Amount
		now := max(more, 0)
		entries = append(entries, Cost{day.Day, counted - now})
		counted = now
	}
	return entries
}
