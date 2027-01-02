package reviews

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/away"
	"github.com/occupysaas/serenehr/internal/notifications"
)

// reminderHour is when reminders go out, in the company's time zone.
const reminderHour = 9

// told is something that somebody was told about a round, or needn't be told anymore.
type told struct {
	round           int64
	user, what, due string
	days            int
}

func compareTold(a, b told) int {
	return cmp.Or(cmp.Compare(a.round, b.round), cmp.Compare(a.user, b.user), cmp.Compare(a.what, b.what), cmp.Compare(a.due, b.due), cmp.Compare(a.days, b.days))
}

// nearest is the nearest reminder before a date that was reached: 7 days, 2 days, or the day itself
// and any after it.
func nearest(due, today string) (days int, reached bool) {
	for _, days := range []int{0, 2, 7} {
		if at, err := time.Parse(time.DateOnly, due); err == nil && at.AddDate(0, 0, -days).Format(time.DateOnly) <= today {
			return days, true
		}
	}
	return 0, false
}

// news collects what to write down, and which of it gets a message.
type news struct {
	known map[told]bool
	all   []told
	send  map[told]bool
	// with is the date of the message that says it too, if it has none of its own.
	with map[told]string
}

func (n *news) add(t told, send bool) {
	n.all = append(n.all, t)
	n.send[t] = send
}

// Kinds are the messages that this package makes.
func (s *Service) Kinds() []string {
	return []string{notifications.KindReviewToWrite, notifications.KindReviewDue, notifications.KindReviewOpen, notifications.KindReviewsLate}
}

// Tell makes the messages about rounds that run: that somebody has something to write, that it is
// due, and for those who run rounds that something is missing after its date. Who gets them is
// asked again when they are sent.
func (s *Service) Tell(ctx context.Context) error {
	now := s.Company.Time()
	today, morning := now.Format(time.DateOnly), now.Hour() >= reminderHour
	n := &news{known: map[told]bool{}, send: map[told]bool{}, with: map[told]string{}}
	var rounds []*round
	var all map[int64]*board
	if err := s.atOnce(ctx, func(tx pgx.Tx) (err error) {
		if rounds, err = load(ctx, tx, "WHERE r.started_at IS NOT NULL AND r.ended_at IS NULL ORDER BY r.id"); err != nil || len(rounds) == 0 {
			return err
		}
		if all, err = boards(ctx, tx, rounds, today, nil); err != nil {
			return err
		}
		ids := []int64{}
		for _, r := range rounds {
			ids = append(ids, r.id)
		}
		rows, err := tx.Query(ctx, "SELECT round_id, replace(user_id::text, '-', ''), what, coalesce(due::text, ''), days FROM review_told WHERE round_id = ANY ($1)", ids)
		if err != nil {
			return err
		}
		var one told
		if _, err := pgx.ForEachRow(rows, []any{&one.round, &one.user, &one.what, &one.due, &one.days}, func() error {
			n.known[one] = true
			return nil
		}); err != nil {
			return err
		}
		return n.writers(ctx, tx, rounds, all, today, morning)
	}); err != nil {
		return err
	}
	if morning {
		if err := s.late(ctx, n, rounds, all, today); err != nil {
			return err
		}
	}
	if len(n.all) == 0 {
		return nil
	}
	return n.save(ctx, s, now)
}

// writers finds who wasn't told yet that they have something to write, and whom to remind.
func (n *news) writers(ctx context.Context, tx pgx.Tx, rounds []*round, all map[int64]*board, today string, morning bool) error {
	accounts, err := accountsOf(ctx, tx, nil)
	if err != nil {
		return err
	}
	var reminders bool
	if err := tx.QueryRow(ctx, "SELECT reminders FROM company_settings").Scan(&reminders); err != nil {
		return err
	}
	type waiting struct {
		writer int64
		start  told
		// due are the reminders that are to be sent today, the earliest date first.
		due []told
	}
	everyone, ids := []waiting{}, []int64{}
	for _, r := range rounds {
		b := all[r.id]
		dates := map[int64]map[string]bool{}
		for id, one := range b.standings {
			for _, d := range one.Duties {
				if d.Done || accounts[d.Writer] == "" {
					continue
				}
				if dates[d.Writer] == nil {
					dates[d.Writer] = map[string]bool{}
				}
				dates[d.Writer][r.due(b.choices[id], d.Kind)] = true
			}
		}
		for writer, due := range dates {
			user := accounts[writer]
			w := waiting{writer: writer, start: told{r.id, user, notifications.KindReviewToWrite, "", 0}}
			for _, day := range slices.Sorted(maps.Keys(due)) {
				if days, reached := nearest(day, today); reached && !n.known[told{r.id, user, notifications.KindReviewDue, day, days}] {
					w.due = append(w.due, told{r.id, user, notifications.KindReviewDue, day, days})
				}
			}
			if !n.known[w.start] || len(w.due) > 0 {
				everyone, ids = append(everyone, w), append(ids, writer)
			}
		}
	}
	leave, err := away.Until(ctx, tx, ids, today)
	if err != nil {
		return err
	}
	for _, w := range everyone {
		_, onLeave := leave[w.writer]
		first := !n.known[w.start]
		if first {
			n.add(w.start, true)
		}
		// Nothing is written down for who is on leave, so that the reminder comes when they are back.
		if onLeave || !first && !(morning && reminders) {
			continue
		}
		for i, one := range w.due {
			n.add(one, !first && i == 0)
			if !first && i > 0 {
				n.with[one] = w.due[0].due
			}
		}
	}
	return nil
}

// late finds the dates that have passed, and who should know that something is missing. A date
// counts as told too if nothing was missing, so that nobody hears of it when somebody is added.
func (s *Service) late(ctx context.Context, n *news, rounds []*round, all map[int64]*board, today string) error {
	var candidates []string
	manage := map[string]bool{}
	for _, r := range rounds {
		b := all[r.id]
		missing := map[string]bool{}
		for kind, due := range map[Kind]string{Self: r.selfDue, Manager: r.managerDue} {
			if r.asks(string(kind)) && due < today {
				missing[due] = false
			}
		}
		for id := range b.standings {
			for _, kind := range b.late(r, id, today) {
				missing[r.due(b.choices[id], kind)] = true
			}
		}
		if len(missing) == 0 {
			continue
		}
		if candidates == nil {
			rows, err := s.DB.Query(ctx, `SELECT replace(u.id::text, '-', '') FROM users u WHERE u.active AND (u.administrator OR EXISTS (SELECT FROM roles r WHERE $1 = ANY (r.permissions)
				AND (r.kind <> 'custom' OR EXISTS (SELECT FROM role_members m WHERE m.role_id = r.id AND m.user_id = u.id))))`, string(access.ManageReviews))
			if err != nil {
				return err
			}
			if candidates, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
		}
		for _, user := range candidates {
			due := []told{}
			for _, day := range slices.Sorted(maps.Keys(missing)) {
				if one := (told{r.id, user, notifications.KindReviewsLate, day, 0}); !n.known[one] {
					due = append(due, one)
				}
			}
			if len(due) == 0 {
				continue
			}
			if _, asked := manage[user]; !asked {
				v, err := s.viewer(ctx, user)
				if err != nil {
					return err
				}
				manage[user] = v != nil && manages(v)
			}
			if !manage[user] {
				continue
			}
			sent := ""
			for _, one := range due {
				n.add(one, missing[one.due] && sent == "")
				if missing[one.due] && sent != "" {
					n.with[one] = sent
				} else if missing[one.due] {
					sent = one.due
				}
			}
		}
	}
	return nil
}

// save writes down what people are told, and makes a message of what no other server told them.
func (n *news) save(ctx context.Context, s *Service, now time.Time) error {
	// Two servers write in the same order, so that they don't wait for each other.
	slices.SortFunc(n.all, compareTold)
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rounds, users, whats, dues, days, withs := []int64{}, []string{}, []string{}, []string{}, []int{}, []string{}
		for _, one := range n.all {
			rounds, users, whats, dues, days, withs = append(rounds, one.round), append(users, one.user), append(whats, one.what), append(dues, one.due), append(days, one.days), append(withs, n.with[one])
		}
		// Somebody may have deleted the round or the account meanwhile.
		rows, err := tx.Query(ctx, `INSERT INTO review_told (round_id, user_id, what, due, days, told_with)
			SELECT x.round, u.id, x.what, nullif(x.due, '')::date, x.days, nullif(x.told_with, '')::date FROM unnest($1::bigint[], $2::text[], $3::text[], $4::text[], $5::int[], $6::text[]) WITH ORDINALITY x(round, account, what, due, days, told_with, n)
				JOIN users u ON u.id = x.account::uuid JOIN review_rounds r ON r.id = x.round ORDER BY x.n
			ON CONFLICT DO NOTHING RETURNING round_id, replace(user_id::text, '-', ''), what, coalesce(due::text, ''), days`, rounds, users, whats, dues, days, withs)
		if err != nil {
			return err
		}
		messages := []notifications.Message{}
		var one told
		if _, err := pgx.ForEachRow(rows, []any{&one.round, &one.user, &one.what, &one.due, &one.days}, func() error {
			if n.send[one] {
				m := notifications.Message{Kind: one.what, User: one.user, Round: one.round, Due: one.due, Days: one.days, Link: "/reviews"}
				if one.what == notifications.KindReviewsLate {
					m.Link = "/reviews?round=" + text(one.round)
				}
				messages = append(messages, m)
			}
			return nil
		}); err != nil {
			return err
		}
		return notifications.Add(ctx, tx, messages, now)
	})
}

// forget lets Tell say something again that somebody wasn't told after all.
func (s *Service) forget(ctx context.Context, m notifications.Message) error {
	_, err := s.DB.Exec(ctx, "DELETE FROM review_told WHERE round_id = $1 AND user_id = $2::text::uuid AND what = $3", m.Round, m.User, m.Kind)
	return err
}

// forgetWith lets Tell say what a message would have said too, as the message isn't sent: nothing
// of its own date is left.
func (s *Service) forgetWith(ctx context.Context, m notifications.Message) error {
	_, err := s.DB.Exec(ctx, "DELETE FROM review_told WHERE round_id = $1 AND user_id = $2::text::uuid AND what = $3 AND told_with = nullif($4, '')::date", m.Round, m.User, m.Kind, m.Due)
	return err
}

// accountsOf finds the active accounts of employees. nil is everyone.
func accountsOf(ctx context.Context, db querier, ids []int64) (map[int64]string, error) {
	all := map[int64]string{}
	rows, err := db.Query(ctx, "SELECT e.id, replace(u.id::text, '-', '') FROM employees e JOIN users u ON u.id = e.user_id WHERE u.active AND ($1::bigint[] IS NULL OR e.id = ANY ($1))", ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var user string
	_, err = pgx.ForEachRow(rows, []any{&id, &user}, func() error {
		all[id] = user
		return nil
	})
	return all, err
}

// viewer is somebody as they would sign in now, or nil if they can't.
func (s *Service) viewer(ctx context.Context, user string) (*access.Viewer, error) {
	u, ok, err := (&auth.Service{DB: s.DB}).ByID(ctx, user)
	if err != nil || !ok {
		return nil, err
	}
	return access.Load(ctx, s.DB, u, s.Company.Today())
}

// tellOpened makes the messages that both sides can read something new about these people.
func (b *board) tellOpened(ctx context.Context, tx pgx.Tx, r *round, readers map[int64]int64) error {
	ids := []int64{}
	for id, reader := range readers {
		ids = append(ids, id, reader)
	}
	accounts, err := accountsOf(ctx, tx, ids)
	if err != nil {
		return err
	}
	all := []notifications.Message{}
	for id, reader := range readers {
		for _, one := range []struct {
			to  int64
			new bool
		}{{id, b.final(id, Manager)}, {reader, b.final(id, Self)}} {
			if user := accounts[one.to]; one.new && user != "" {
				all = append(all, notifications.Message{Kind: notifications.KindReviewOpen, User: user, Round: r.id, About: id, Link: "/reviews/" + text(r.id) + "/" + text(id)})
			}
		}
	}
	slices.SortFunc(all, func(a, b notifications.Message) int {
		return cmp.Or(cmp.Compare(a.About, b.About), strings.Compare(a.User, b.User))
	})
	return notifications.Add(ctx, tx, all, time.Time{})
}

// Still says whether a message is still true for who gets it. It is asked before each try.
func (s *Service) Still(ctx context.Context, m notifications.Message) (bool, error) {
	v, err := s.viewer(ctx, m.User)
	if err != nil || v == nil {
		return false, err
	}
	switch m.Kind {
	case notifications.KindReviewToWrite, notifications.KindReviewDue:
		return s.stillToWrite(ctx, m, v)
	}
	still := false
	err = s.atOnce(ctx, func(tx pgx.Tx) error {
		rounds, err := load(ctx, tx, "WHERE r.id = $1", m.Round)
		if err != nil || len(rounds) == 0 {
			return err
		}
		r := rounds[0]
		if m.Kind == notifications.KindReviewsLate {
			if r.state() != running || !manages(v) {
				return nil
			}
			b, err := boardOf(ctx, tx, r, v.Today)
			if err != nil {
				return err
			}
			for id := range b.standings {
				still = still || slices.ContainsFunc(b.late(r, id, v.Today), func(k Kind) bool { return r.due(b.choices[id], k) == m.Due })
			}
			return nil
		}
		b, err := boardFor(ctx, tx, r, v.Today, m.About)
		if err != nil {
			return err
		}
		c := b.choices[m.About]
		still = c != nil && c.opened && slices.ContainsFunc(b.papers[m.About], func(p paper) bool {
			return p.kind != Note && p.writer != v.Employee && mayRead(reader{employee: v.Employee, here: !v.NotHere()}, m.About, p, c)
		})
		return nil
	})
	if err == nil && !still && m.Kind == notifications.KindReviewsLate {
		err = s.forgetWith(ctx, m)
	}
	return still, err
}

func (s *Service) stillToWrite(ctx context.Context, m notifications.Message, v *access.Viewer) (bool, error) {
	still, leave, done := false, false, false
	if err := s.atOnce(ctx, func(tx pgx.Tx) error {
		write, _, standings, err := mine(ctx, tx, v)
		if err != nil {
			return err
		}
		still = slices.ContainsFunc(write, func(d duty) bool {
			return d.round.id == m.Round && !d.Done && (m.Kind == notifications.KindReviewToWrite || d.round.due(standings[m.Round].choices[d.about], d.Kind) == m.Due)
		})
		done = !still
		if !still || m.Kind == notifications.KindReviewToWrite {
			return nil
		}
		// A nearer reminder has a message of its own.
		days, _ := nearest(m.Due, v.Today)
		var reminders bool
		if err := tx.QueryRow(ctx, "SELECT reminders FROM company_settings").Scan(&reminders); err != nil {
			return err
		}
		if still = reminders && days == m.Days; !still {
			return nil
		}
		until, err := away.Until(ctx, tx, []int64{v.Employee}, v.Today)
		_, leave = until[v.Employee]
		return err
	}); err != nil {
		return false, err
	}
	if leave || !still && m.Kind == notifications.KindReviewToWrite {
		return false, s.forget(ctx, m)
	}
	if done {
		return false, s.forgetWith(ctx, m)
	}
	return still, nil
}
