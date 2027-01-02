package retention

import (
	"testing"

	"github.com/occupysaas/serenehr/internal/retention/guard"
)

func TestUntil(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		left, made string
		months     int
		want       string
	}{
		{"2024-03-15", "", 36, "2027-03-15"},
		{"2024-02-29", "", 36, "2027-03-01"}, // never a day early
		{"2026-11-30", "", 3, "2027-03-02"},
		{"2020-01-31", "", 360, "2050-01-31"},
		{"2020-01-31", "2019-12-31", 12, "2021-01-31"},
		{"2020-01-31", "2020-02-10", 12, "2021-02-10"}, // a tax form that came later
		{"2020-01-31", "", 0, "2020-01-31"},
	} {
		if got := guard.Until(tt.left, tt.made, tt.months); got != tt.want {
			t.Errorf("guard.Until(%s, %s, %d) = %s, want %s", tt.left, tt.made, tt.months, got, tt.want)
		}
	}
}

func TestFromEnv(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		early, action string
		want          Settings
		bad           bool
	}{
		{"", "", Settings{Action: Delete}, false},
		{"allow", "delete", Settings{Early: true, Action: Delete}, false},
		{"", "redact", Settings{Action: Redact}, false},
		{"yes", "", Settings{}, true},
		{"", "Redact", Settings{}, true},
	} {
		got, err := FromEnv(func(name string) string {
			return map[string]string{"SERENEHR_RETENTION_EARLY": tt.early, "SERENEHR_RETENTION_ACTION": tt.action}[name]
		})
		if (err != nil) != tt.bad || err == nil && got != tt.want {
			t.Errorf("FromEnv(%q, %q) = %v, %v", tt.early, tt.action, got, err)
		}
	}
}
