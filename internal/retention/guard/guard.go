// Package guard keeps the ordinary pages, the API and imports from deleting what has to be kept
// about somebody who left. It is apart from retention, which needs the packages that ask here.
package guard

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// The kinds of records that can be deleted elsewhere than on the page for it.
const (
	Job       = "job"
	Pay       = "pay"
	TimeOff   = "timeOff"
	Reviews   = "reviews"
	Custom    = "custom"
	Voluntary = "voluntary"
	// File is the kind of every category in retention_periods.
	File = "file"
)

// VoluntaryColumns are those of employees that no law asks for, and JobColumns those that go with
// the job. The others stay until the whole person goes, and count as job for who empties them.
var (
	VoluntaryColumns = []string{"pronouns", "marital_status", "mobile_phone", "home_phone", "home_email", "linkedin_url"}
	JobColumns       = []string{"birth_date", "gender", "address1", "address2", "city", "state", "zipcode", "country", "work_email", "work_phone", "work_extension"}
)

// FileKind is the kind of the files in a category.
func FileKind(category int64) string { return File + ":" + strconv.FormatInt(category, 10) }

// Until is the day on which so many months are over: counted from the day somebody left, or the
// day on which a record was made if that is later. A day that a month doesn't have is the next
// one that there is, so nothing is ever due too early.
func Until(left, made string, months int) string {
	from, err := time.Parse(time.DateOnly, max(left, made))
	if err != nil {
		return "9999-12-31"
	}
	return from.AddDate(0, months, 0).Format(time.DateOnly)
}

var moments = regexp.MustCompile(`\{([^}]*)\}`)

// Days turns each {x} in SQL into the day of the moment x in a time zone.
func Days(sql, zone string) string {
	return moments.ReplaceAllString(sql, "($1 AT TIME ZONE '"+strings.ReplaceAll(zone, "'", "''")+"')::date")
}

// Guard knows the company's day.
type Guard struct{ today, zone string }

// At is the guard for today.
func At(c *company.Company, today string) Guard {
	if c == nil {
		c = &company.Company{}
	}
	return Guard{today, c.ZoneName()}
}

// Made is the SQL that finds the latest day on which something was made, with its arguments. It
// has {x} for the company's day of a moment x. Without it the day somebody left counts.
type Made struct {
	SQL  string
	Args []any
}

// conflict has the reasons that the page for deleting has too.
func conflict(reason, message string) error {
	return &httpapi.Error{Status: http.StatusConflict, Message: message, Fields: map[string]string{"reason": reason}}
}

var (
	errRules    = conflict("rules", "This person left. Before something of theirs is deleted, an administrator has to confirm the rules for keeping records.")
	errRequired = conflict("required", "This person left, and this has to be kept for some time.")
)

// Refused says whether an error is a refusal of Allow.
func Refused(err error) bool { return err == errRules || err == errRequired }

// Allow says whether something about an employee may be deleted now. About somebody who works
// here it may. Ask before deleting, in the same transaction. Of several kinds the longest time
// counts.
func (g Guard) Allow(ctx context.Context, tx pgx.Tx, employee int64, made Made, kinds ...string) error {
	var left *string
	if err := tx.QueryRow(ctx, "SELECT "+fields.Find("terminationDate").Select()+" FROM "+fields.From+" WHERE e.id = $2", g.today, employee).Scan(&left); err != nil || left == nil {
		return err
	}
	// Nobody changes the rules until this is done. Whoever deletes people has a lock for it that
	// they take before the one of a person, and here it would come after.
	var confirmed bool
	if err := tx.QueryRow(ctx, "SELECT confirmed_at IS NOT NULL FROM retention_settings FOR SHARE").Scan(&confirmed); err != nil {
		return err
	}
	if !confirmed {
		return errRules
	}
	var months *int
	if err := tx.QueryRow(ctx, "SELECT max(required) FROM retention_periods WHERE CASE WHEN kind = '"+File+"' THEN kind || ':' || category_id ELSE kind END = ANY($1)", kinds).Scan(&months); err != nil {
		return err
	}
	if months == nil {
		return errRequired
	}
	day := ""
	if made.SQL != "" {
		if err := tx.QueryRow(ctx, "SELECT coalesce(to_char(("+Days(made.SQL, g.zone)+")::date, 'YYYY-MM-DD'), '')", made.Args...).Scan(&day); err != nil {
			return err
		}
	}
	if Until(*left, day, *months) > g.today {
		return errRequired
	}
	return nil
}
