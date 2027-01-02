package retention

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// logAtOnce is how many entries of the log one transaction deletes.
const logAtOnce = 10_000

// dueLog is the SQL for the entries l of the log that are due, where $1 is the first day that
// stays and $2 the time zone. The database refuses to delete any other.
const dueLog = "l.at < $1::text::date::timestamp AT TIME ZONE $2 AND log_may_go(l.at, l.user_id, l.employees, l.account)"

// oldLog is how much of the log is due.
type oldLog struct {
	count  int
	before string
	zone   string
	seen   string
}

func (s *Service) oldLog(ctx context.Context, db querier, rules *Rules, today string) (*oldLog, error) {
	l := &oldLog{before: logBefore(rules, today), zone: s.Company.ZoneName()}
	err := db.QueryRow(ctx, "SELECT count(*) FROM log l WHERE "+dueLog, l.before, l.zone).Scan(&l.count)
	sum := sha256.Sum256(fmt.Append(nil, rules.Version, l.before, l.count))
	l.seen = hex.EncodeToString(sum[:8])
	return l, err
}

// deleteLog deletes the entries of the log that are due.
func (s *Service) deleteLog(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[struct {
		Seen  string `json:"seen"`
		Typed string `json:"typed"`
	}](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var old *oldLog
	deleted, more := 0, true
	for more && err == nil {
		err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			if err := s.begin(ctx, tx, v); err != nil {
				return err
			}
			rules, err := LoadRules(ctx, tx)
			if err != nil {
				return err
			}
			if !rules.Confirmed {
				return errRules
			}
			if old == nil {
				now, err := s.oldLog(ctx, tx, rules, v.Today)
				if err != nil {
					return err
				}
				if now.count == 0 || now.seen != in.Seen {
					return errChanged
				}
				if strings.TrimSpace(in.Typed) != strconv.Itoa(now.count) {
					return httpapi.Invalid(map[string]string{"typed": "This isn't the same."})
				}
				old = now
			}
			done, err := tx.Exec(ctx, "DELETE FROM log WHERE id IN (SELECT l.id FROM log l WHERE "+dueLog+" ORDER BY l.id LIMIT $3)", old.before, old.zone, logAtOnce)
			if err != nil {
				return err
			}
			more = done.RowsAffected() == logAtOnce
			if !more {
				_, err = tx.Exec(ctx, "UPDATE erased SET reason = '' WHERE reason <> '' AND at < $1::text::date::timestamp AT TIME ZONE $2 AND NOT on_hold(employee_id)", old.before, old.zone)
			}
			if err == nil {
				deleted += int(done.RowsAffected())
			}
			return err
		})
	}
	if deleted > 0 {
		// What is gone is written down, also if the rest failed or nobody waits anymore.
		if noted := note(context.WithoutCancel(ctx), s.DB, "remove", "records", strconv.Itoa(deleted), nil, []string{Log}); err == nil {
			err = noted
		}
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"deleted": deleted})
	return nil
}
