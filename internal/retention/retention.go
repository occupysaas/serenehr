package retention

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on keeping and deleting records, for administrators only.
type Service struct {
	DB       *pgxpool.Pool
	Company  *company.Company
	Settings Settings

	// Transfer reserves one of the places for what holds files in memory: see files.Service.
	Transfer func(http.ResponseWriter, *http.Request, *access.Viewer) (release func(), err error)

	// looked is the day on which Tell last looked for what is due.
	looked string
}

// Routes adds them. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/records", as(administrators(s.overview)))
	mux.HandleFunc("GET "+auth.Path+"/records/people/{id}", as(administrators(s.person)))
	mux.HandleFunc("GET "+auth.Path+"/records/rules", as(administrators(s.rules)))
	mux.HandleFunc("PUT "+auth.Path+"/records/rules", as(administrators(s.setRules)))
	mux.HandleFunc("POST "+auth.Path+"/records/rules/check", as(administrators(s.checkRules)))
	mux.HandleFunc("POST "+auth.Path+"/records/files/{id}/category", as(administrators(s.confirmCategory)))
	mux.HandleFunc("POST "+auth.Path+"/records/delete", as(administrators(s.delete)))
	mux.HandleFunc("POST "+auth.Path+"/records/log/delete", as(administrators(s.deleteLog)))
	mux.HandleFunc("GET "+auth.Path+"/records/deleted", as(administrators(s.deleted)))
	mux.HandleFunc("POST "+auth.Path+"/records/deleted/{id}/allow", as(administrators(s.allow)))
	mux.HandleFunc("GET "+auth.Path+"/records/holds", as(administrators(s.holds)))
	mux.HandleFunc("POST "+auth.Path+"/records/holds", as(administrators(s.addHold)))
	mux.HandleFunc("PATCH "+auth.Path+"/records/holds/{id}", as(administrators(s.changeHold)))
	mux.HandleFunc("POST "+auth.Path+"/records/holds/{id}/end", as(administrators(s.endHold)))
	mux.HandleFunc("POST "+auth.Path+"/records/requests", as(administrators(s.addRequest)))
	mux.HandleFunc("POST "+auth.Path+"/records/requests/{id}/extend", as(administrators(s.extendRequest)))
	mux.HandleFunc("POST "+auth.Path+"/records/requests/{id}/close", as(administrators(s.closeRequest)))
	mux.HandleFunc("GET "+auth.Path+"/records/people/{id}/copy", as(administrators(s.copy)))
	mux.HandleFunc("GET "+auth.Path+"/records/people/{id}/copy/left-out", as(administrators(s.leftOut)))
	mux.HandleFunc("GET "+auth.Path+"/records/people/{id}/versions", as(administrators(s.versions)))
}

// administrators keeps everybody else out. Pay, medical files and all the rest are in one place
// here, so no role gets it.
func administrators(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.User.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
		}
		return h(w, r, v)
	}
}

// conflict is a 409 with a reason that the page understands.
func conflict(reason, message string) error {
	return &httpapi.Error{Status: http.StatusConflict, Message: message, Fields: map[string]string{"reason": reason}}
}

var (
	errChanged = conflict("changed", "This changed meanwhile. Look at it again.")
	errRules   = conflict("rules", "Nothing can be deleted before an administrator has confirmed the rules for keeping records.")
	errNobody  = httpapi.Fail(http.StatusNotFound, "There is no employee with this id.")
)

const peoplePerPage = 50

func (s *Service) action() string {
	if s.Settings.Action == "" {
		return Delete
	}
	return s.Settings.Action
}

func (s *Service) loader(db querier, rules *Rules, today string) *loader {
	return &loader{db: db, today: today, zone: s.Company.ZoneName(), action: s.action(), rules: rules}
}

// atOnce reads several things as they were at one moment.
func (s *Service) atOnce(ctx context.Context, do func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, do)
}

// lock lets nobody else delete, hold or change the rules until the transaction ends.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('serenehr.retention'))")
	return err
}

// begin lets nobody else delete until the transaction ends, and asks again whether v may:
// somebody else could have deleted this administrator while the request waited.
func (s *Service) begin(ctx context.Context, tx pgx.Tx, v *access.Viewer) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	var still bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE id = $1 AND administrator AND active)", v.User.ID).Scan(&still); err != nil {
		return err
	}
	if !still {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
	}
	return nil
}

// note writes what somebody did here into the log.
func note(ctx context.Context, tx querier, action, subject, label string, employees []int64, what []string) error {
	_, err := tx.Exec(ctx, "INSERT INTO log (user_id, action, subject, employees, label, fields) VALUES (log_user(), $1, $2, $3, $4, $5)",
		action, subject, append([]int64{}, employees...), label, logged(what))
	return err
}

// logged are kinds as the log has them: a category of files as everywhere in it.
func logged(kinds []string) []string {
	all := []string{}
	for _, k := range kinds {
		if c := Category(k); c != 0 {
			k = access.FileCategoryField(c)
		}
		all = append(all, k)
	}
	return all
}

func text(id int64) string { return strconv.FormatInt(id, 10) }

type settingsShown struct {
	Early  bool   `json:"early"`
	Action string `json:"action"`
}

type dueShown struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Left  string   `json:"left"`
	Kinds []string `json:"kinds"`
	// Everything says that the profile is due too.
	Everything bool `json:"everything"`
	// Seen has to come back to delete.
	Seen string `json:"seen"`
}

// overview is the page with all that is due.
func (s *Service) overview(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	page := 1
	if text := q.Text("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > 1_000_000 {
			q.Wrong("page", "It must be the number of a page.")
		}
		page = n
	}
	if err := q.Err(); err != nil {
		return err
	}
	answer := struct {
		Confirmed bool          `json:"confirmed"`
		Settings  settingsShown `json:"settings"`
		Due       []dueShown    `json:"due"`
		DueCount  int           `json:"dueCount"`
		Held      int           `json:"held"`
		LogDue    int           `json:"logDue"`
		// LogBefore is the day before which entries of the log are due.
		LogBefore string `json:"logBefore"`
		// LogSeen has to come back to delete them.
		LogSeen string `json:"logSeen"`
		// Requests are those that wait for an answer, the most urgent first.
		Requests []requestShown `json:"requests"`
	}{Settings: settingsShown{s.Settings.Early, s.action()}, Due: []dueShown{}}
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		answer.Confirmed = rules.Confirmed
		if answer.Requests, err = requestsOf(r.Context(), tx, "q.closed_at IS NULL ORDER BY "+answerBy+", q.id LIMIT 500"); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM employees e WHERE on_hold(e.id)").Scan(&answer.Held); err != nil || !rules.Confirmed {
			return err
		}
		people, err := s.loader(tx, rules, v.Today).load(r.Context(), nil)
		if err != nil {
			return err
		}
		for _, p := range people {
			kinds := p.due(v.Today)
			if p.Held || len(kinds) == 0 {
				continue
			}
			answer.DueCount++
			if n := answer.DueCount - 1; n >= (page-1)*peoplePerPage && n < page*peoplePerPage {
				answer.Due = append(answer.Due, dueShown{text(p.ID), p.Name, p.Left, kinds, slices.Contains(kinds, Profile), p.seen(rules)})
			}
		}
		old, err := s.oldLog(r.Context(), tx, rules, v.Today)
		if err == nil {
			answer.LogDue, answer.LogBefore, answer.LogSeen = old.count, old.before, old.seen
		}
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// logBefore is the first day whose entries of the log have to stay.
func logBefore(rules *Rules, today string) string {
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return ""
	}
	return day.AddDate(0, -rules.Periods[Log].Kept, 0).Format(time.DateOnly)
}

type kindShown struct {
	Standing
	// IsDue says that it can be deleted today by the company's rules, and Over that no law
	// asks for it anymore.
	IsDue bool `json:"isDue"`
	Over  bool `json:"over"`
}

type movedShown struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Earlier  []string `json:"earlier"`
}

// person is all kinds of records about somebody.
func (s *Service) person(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errNobody
	}
	answer := struct {
		ID        string        `json:"id"`
		Name      string        `json:"name"`
		Left      string        `json:"left"`
		Redacted  bool          `json:"redacted"`
		Held      bool          `json:"held"`
		Confirmed bool          `json:"confirmed"`
		Settings  settingsShown `json:"settings"`
		Kinds     []kindShown   `json:"kinds"`
		// Moved are files that keep the longer periods of a category they were in.
		Moved []movedShown `json:"moved"`
		// PassOn is what somebody else has to decide before the account can go.
		PassOn []approvals.Named `json:"passOn"`
		Seen   string            `json:"seen"`
		// Requests are all that somebody made, the newest first.
		Requests []requestShown `json:"requests"`
	}{Settings: settingsShown{s.Settings.Early, s.action()}, Kinds: []kindShown{}, Moved: []movedShown{}, PassOn: []approvals.Named{}}
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		people, err := s.loader(tx, rules, v.Today).load(r.Context(), []int64{id})
		if err != nil {
			return err
		}
		if len(people) == 0 {
			return errNobody
		}
		if answer.Requests, err = requestsOf(r.Context(), tx, "q.employee_id = $1 ORDER BY q.id DESC LIMIT 100", id); err != nil {
			return err
		}
		p := people[0]
		answer.ID, answer.Name, answer.Left, answer.Redacted, answer.Held, answer.Confirmed, answer.Seen = text(p.ID), p.Name, p.Left, p.Redacted, p.Held, rules.Confirmed, p.seen(rules)
		for i := range p.Kinds {
			k := p.Kinds[i]
			answer.Kinds = append(answer.Kinds, kindShown{k, p.isDue(&k, v.Today), k.Required != "" && k.Required <= v.Today})
		}
		rows, err := tx.Query(r.Context(), `SELECT f.id::text, f.name, f.category_id::text, f.earlier::text[] FROM employee_files f
			WHERE f.employee_id = $1 AND f.earlier <> '{}' ORDER BY f.id LIMIT 200`, id)
		if err != nil {
			return err
		}
		if answer.Moved, err = pgx.AppendRows(answer.Moved, rows, pgx.RowToStructByPos[movedShown]); err != nil || p.user == "" {
			return err
		}
		var number int64
		if err := tx.QueryRow(r.Context(), "SELECT number FROM users WHERE id = $1", p.user).Scan(&number); err != nil {
			return err
		}
		answer.PassOn, err = approvals.NamedIn(r.Context(), tx, number)
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

type periodShown struct {
	Kind string `json:"kind"`
	// Name is the one of a category of files.
	Name     string `json:"name,omitempty"`
	Required *int   `json:"required"`
	Kept     *int   `json:"kept"`
	// US are the periods for the US.
	US periodUS `json:"us"`
}

type periodUS struct {
	Required int `json:"required"`
	Kept     int `json:"kept"`
	// Sources are the rules that ask for the required part, such as 29 CFR 516.5.
	Sources []string `json:"sources"`
}

func (s *Service) rules(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	answer := struct {
		Confirmed bool          `json:"confirmed"`
		Preset    string        `json:"preset"`
		Version   int           `json:"version"`
		At        *time.Time    `json:"at"`
		By        *string       `json:"by"`
		Periods   []periodShown `json:"periods"`
	}{Periods: []periodShown{}}
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		answer.Confirmed, answer.Preset, answer.Version, answer.At, answer.By = rules.Confirmed, rules.Preset, rules.Version, rules.at, rules.by
		us := rules.usPeriods()
		for _, kind := range rules.kinds() {
			one := periodShown{Kind: kind, US: periodUS{us[kind].Required, us[kind].Kept, rules.sources(kind)}}
			for _, c := range rules.files {
				if c.id == Category(kind) {
					one.Name = c.name
				}
			}
			if p, ok := rules.Periods[kind]; ok {
				one.Required, one.Kept = &p.Required, &p.Kept
			}
			answer.Periods = append(answer.Periods, one)
		}
		return nil
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

type rulesSent struct {
	Version int    `json:"version"`
	Preset  string `json:"preset"`
	Periods []struct {
		Kind     string `json:"kind"`
		Required *int   `json:"required"`
		Kept     *int   `json:"kept"`
	} `json:"periods"`
}

// read checks what somebody sent against the kinds that there are.
func (in *rulesSent) read(rules *Rules) (map[string]Period, error) {
	periods := map[string]Period{}
	for _, one := range in.Periods {
		if one.Required != nil && one.Kept != nil {
			periods[one.Kind] = Period{*one.Required, *one.Kept}
		}
	}
	wrong := rules.check(periods)
	if in.Preset != "us" && in.Preset != "other" {
		wrong["preset"] = "It must be us or other."
	}
	if len(wrong) > 0 {
		return nil, httpapi.Invalid(wrong)
	}
	return periods, nil
}

// checkRules says how many people more would be due with other rules.
func (s *Service) checkRules(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[rulesSent](w, r)
	if err != nil {
		return err
	}
	more := 0
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		periods, err := in.read(rules)
		if err != nil {
			return err
		}
		now, err := s.loader(tx, rules, v.Today).load(r.Context(), nil)
		if err != nil {
			return err
		}
		then, err := s.loader(tx, rules.with(periods), v.Today).load(r.Context(), nil)
		more = moreDue(now, then, v.Today)
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"more": more})
	return nil
}

func (s *Service) setRules(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[rulesSent](w, r)
	if err != nil {
		return err
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lock(r.Context(), tx); err != nil {
			return err
		}
		// A category that somebody adds meanwhile would have no periods.
		if _, err := tx.Exec(r.Context(), "LOCK TABLE employee_file_categories IN SHARE MODE"); err != nil {
			return err
		}
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		if in.Version != rules.Version {
			return errChanged
		}
		periods, err := in.read(rules)
		if err != nil {
			return err
		}
		var changed []string
		for _, kind := range rules.kinds() {
			if was, ok := rules.Periods[kind]; !ok || was != periods[kind] {
				changed = append(changed, kind)
			}
		}
		if len(changed) == 0 && rules.Preset == in.Preset {
			return nil
		}
		action := "change"
		if !rules.Confirmed {
			action = "add"
		}
		rules.Periods, rules.Preset = periods, in.Preset
		if err := rules.save(r.Context(), tx, v.User.ID); err != nil {
			return err
		}
		return note(r.Context(), tx, action, "retention_rules", "", nil, changed)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// confirmCategory lets a file that was moved have the periods of the category it is in now.
func (s *Service) confirmCategory(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}
	// What the page showed: somebody can move the file again meanwhile.
	in, err := httpapi.ReadKnown[struct {
		Category string   `json:"category"`
		Earlier  []string `json:"earlier"`
	}](w, r)
	if err != nil {
		return err
	}
	slices.Sort(in.Earlier)
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lock(r.Context(), tx); err != nil {
			return err
		}
		var employee, category int64
		var earlier []string
		if err := tx.QueryRow(r.Context(), "SELECT employee_id, category_id, earlier::text[] FROM employee_files WHERE id = $1 FOR UPDATE", id).Scan(&employee, &category, &earlier); err != nil {
			if err == pgx.ErrNoRows {
				return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
			}
			return err
		}
		if len(earlier) == 0 {
			return nil
		}
		if slices.Sort(earlier); text(category) != in.Category || !slices.Equal(earlier, in.Earlier) {
			return errChanged
		}
		if _, err := tx.Exec(r.Context(), "UPDATE employee_files SET earlier = '{}' WHERE id = $1", id); err != nil {
			return err
		}
		return note(r.Context(), tx, "change", "retention_rules", "#"+text(id), []int64{employee}, []string{FileKind(category)})
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
