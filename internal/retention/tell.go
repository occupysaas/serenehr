package retention

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/notifications"
)

const (
	// tellHour is when messages go out, in the company's time zone.
	tellHour = 9
	// week is how many days before the last day to answer the first message comes.
	week = 7
)

// Kinds are the messages that this package makes.
func (s *Service) Kinds() []string {
	return []string{notifications.KindRecordsDue, notifications.KindRecordsRequestDue}
}

// Tell makes the messages for administrators: once in a month that something is due, and that
// somebody waits for an answer. None says whom it is about.
func (s *Service) Tell(ctx context.Context) error {
	now := s.Company.Time()
	if now.Hour() < tellHour {
		return nil
	}
	today := now.Format(time.DateOnly)
	if err := s.tellRequests(ctx, now, today); err != nil {
		return err
	}
	return s.tellDue(ctx, now, today)
}

func (s *Service) tellDue(ctx context.Context, now time.Time, today string) error {
	// Working out what is due reads everything, and it only changes with the day, or by hand.
	if s.looked == today {
		return nil
	}
	month := today[:8] + "01"
	const open = "SELECT confirmed_at IS NOT NULL AND (told IS NULL OR told < $1::text::date) FROM retention_settings"
	var untold, due bool
	if err := s.DB.QueryRow(ctx, open, month).Scan(&untold); err != nil || !untold {
		return err
	}
	due, err := s.anythingDue(ctx, today)
	if err != nil {
		return err
	}
	s.looked = today
	if !due {
		return nil
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Another server can have been faster.
		done, err := tx.Exec(ctx, "UPDATE retention_settings SET told = $2::text::date WHERE told IS NULL OR told < $1::text::date", month, today)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		return tellAdministrators(ctx, tx, notifications.Message{Kind: notifications.KindRecordsDue, Link: "/records"}, now)
	})
}

// anythingDue says whether there is something to delete.
func (s *Service) anythingDue(ctx context.Context, today string) (due bool, err error) {
	err = s.atOnce(ctx, func(tx pgx.Tx) error {
		rules, err := LoadRules(ctx, tx)
		if err != nil || !rules.Confirmed {
			return err
		}
		people, err := s.loader(tx, rules, today).load(ctx, nil)
		if err != nil {
			return err
		}
		for _, p := range people {
			due = due || !p.Held && len(p.due(today)) > 0
		}
		if due {
			return nil
		}
		old, err := s.oldLog(ctx, tx, rules, today)
		due = err == nil && old.count > 0
		return err
	})
	return due, err
}

// tellRequests tells a week before the last day to answer, and on that day. If both are over,
// only the second one counts.
func (s *Service) tellRequests(ctx context.Context, now time.Time, today string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE record_requests q SET told_week = true, told_day = q.told_day OR `+answerBy+` <= $1::text::date
			WHERE q.closed_at IS NULL AND (NOT q.told_day AND `+answerBy+` <= $1::text::date OR NOT q.told_week AND `+answerBy+` <= $1::text::date + $2::int)
			RETURNING q.id, q.employee_id, `+answerBy+`::text`, today, week)
		if err != nil {
			return err
		}
		var all []notifications.Message
		m := notifications.Message{Kind: notifications.KindRecordsRequestDue, Link: "/records"}
		if _, err := pgx.ForEachRow(rows, []any{&m.Round, &m.About, &m.Due}, func() error {
			if m.Days = week; m.Due <= today {
				m.Days = 0
			}
			all = append(all, m)
			return nil
		}); err != nil {
			return err
		}
		for _, m := range all {
			if err := tellAdministrators(ctx, tx, m, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func tellAdministrators(ctx context.Context, tx pgx.Tx, m notifications.Message, now time.Time) error {
	rows, err := tx.Query(ctx, "SELECT id::text FROM users WHERE administrator AND active ORDER BY number")
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	all := []notifications.Message{}
	for _, user := range users {
		m.User = user
		all = append(all, m)
	}
	return notifications.Add(ctx, tx, all, now)
}

// Still says whether a message is still true. It is asked before each try.
func (s *Service) Still(ctx context.Context, m notifications.Message) (still bool, err error) {
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE id = $1::text::uuid AND administrator AND active)", m.User).Scan(&still); err != nil || !still {
		return false, err
	}
	today := s.Company.Today()
	if m.Kind == notifications.KindRecordsDue {
		return s.anythingDue(ctx, today)
	}
	// On the day, the message of the week before isn't true anymore.
	err = s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM record_requests q WHERE q.id = $1 AND q.closed_at IS NULL AND "+answerBy+" = $2::text::date AND ($3 = 0 OR $2::text > $4))", m.Round, m.Due, m.Days, today).Scan(&still)
	return still, err
}
