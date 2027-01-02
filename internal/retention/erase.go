package retention

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/reports"
)

// mostErased is how many people can be deleted at once.
const mostErased = 50

type eraseSent struct {
	People []struct {
		ID    string   `json:"id"`
		Kinds []string `json:"kinds"`
		Seen  string   `json:"seen"`
	} `json:"people"`
	// Typed is the name of the person, or the number of people if there are several.
	Typed string `json:"typed"`
	// PassTo is the number of the account that decides instead.
	PassTo string `json:"passTo"`
	Reason string `json:"reason"`
	// Request is the one of the person for deletion.
	Request string `json:"request"`
}

// chosen is a person with the kinds that should go.
type chosen struct {
	id    int64
	kinds []string
	seen  string
}

func (in *eraseSent) read() (all []chosen, passTo, request int64, err error) {
	wrong := map[string]string{}
	if len(in.People) < 1 || len(in.People) > mostErased {
		wrong["people"] = "Choose 1 to " + strconv.Itoa(mostErased) + " people."
	}
	for _, one := range in.People {
		id, ok := httpapi.ParseID(one.ID)
		if !ok || slices.ContainsFunc(all, func(c chosen) bool { return c.id == id }) {
			wrong["people"] = "It must have each employee once."
		}
		if len(one.Kinds) == 0 {
			wrong["kinds"] = "Choose what to delete."
		}
		kinds := slices.Clone(one.Kinds)
		slices.Sort(kinds)
		all = append(all, chosen{id, slices.Compact(kinds), one.Seen})
	}
	in.Reason = words(wrong, "reason", in.Reason, 1000, false)
	number := func(name, text string) (id int64) {
		if text != "" {
			var ok bool
			if id, ok = httpapi.ParseID(text); !ok {
				wrong[name] = "There is no such one."
			}
		}
		return id
	}
	passTo, request = number("passTo", in.PassTo), number("request", in.Request)
	if request != 0 && len(all) > 1 {
		wrong["request"] = "A request is about one person."
	}
	if len(wrong) > 0 {
		return nil, 0, 0, httpapi.Invalid(wrong)
	}
	return all, passTo, request, nil
}

// may says why a kind of a person's records can't be deleted now, or nil.
func (s *Service) may(p *Person, kind, today, reason string, asked bool) error {
	k := p.find(kind)
	switch {
	case k == nil || k.Count == 0 || p.Redacted:
		return errChanged
	case p.Left == "" && (!asked || kind != Voluntary):
		return conflict("here", "This person works here.")
	case p.Left == "" || p.isDue(k, today) || asked && k.Required <= today:
		return nil
	case !s.Settings.Early && k.Required > today:
		return conflict("required", "The law still asks for some of this.")
	case !s.Settings.Early:
		return conflict("kept", "The company's rules still keep some of this.")
	case reason == "":
		return httpapi.Invalid(map[string]string{"reason": "Say why it is deleted before its time."})
	}
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[eraseSent](w, r)
	if err != nil {
		return err
	}
	people, passTo, request, err := in.read()
	if err != nil {
		return err
	}
	ids := make([]int64, len(people))
	for i, one := range people {
		ids[i] = one.id
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := s.begin(r.Context(), tx, v); err != nil {
			return err
		}
		// Whoever adds something about them waits, and then there is nobody to add it to.
		if _, err := lockPeople(r.Context(), tx, ids); err != nil {
			return err
		}
		rules, err := LoadRules(r.Context(), tx)
		if err != nil {
			return err
		}
		if !rules.Confirmed {
			return errRules
		}
		found, err := s.loader(tx, rules, v.Today).load(r.Context(), ids)
		if err != nil {
			return err
		}
		if len(found) != len(people) {
			return errChanged
		}
		typed := strings.TrimSpace(in.Typed)
		if len(found) == 1 && !strings.EqualFold(typed, strings.TrimSpace(found[0].Name)) || len(found) > 1 && typed != strconv.Itoa(len(found)) {
			return httpapi.Invalid(map[string]string{"typed": "This isn't the same."})
		}
		asked := false
		if request != 0 {
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM record_requests WHERE id = $1 AND employee_id = $2 AND deletion AND closed_at IS NULL)", request, ids[0]).Scan(&asked); err != nil {
				return err
			}
			if !asked {
				return errChanged
			}
		}
		users := []string{}
		for _, one := range people {
			p := found[slices.IndexFunc(found, func(p *Person) bool { return p.ID == one.id })]
			if p.ID == v.Employee {
				return conflict("yourself", "Another administrator has to do this.")
			}
			if p.Held {
				return conflict("held", "This person is on hold.")
			}
			if p.seen(rules) != one.seen {
				return errChanged
			}
			for _, kind := range one.kinds {
				if err := s.may(p, kind, v.Today, in.Reason, asked); err != nil {
					return err
				}
			}
			if slices.Contains(one.kinds, Profile) && slices.ContainsFunc(p.Kinds, func(k Standing) bool { return k.Count > 0 && !slices.Contains(one.kinds, k.Kind) }) {
				return conflict("profile", "The profile goes last, together with everything that is left.")
			}
			if p.user != "" && slices.Contains(one.kinds, Account) {
				users = append(users, p.user)
			}
		}
		if err := s.passOn(r.Context(), tx, v, users, passTo); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "SELECT set_config('serenehr.erasing', 'on', true)"); err != nil {
			return err
		}
		for _, one := range people {
			if err := s.erase(r.Context(), tx, v, one, in.Reason); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"deleted": len(people)})
	return nil
}

// passOn gives what accounts decide by name to another one, and their shared lists to whoever
// deletes them.
func (s *Service) passOn(ctx context.Context, tx pgx.Tx, v *access.Viewer, users []string, to int64) error {
	if to != 0 && len(users) > 0 {
		var usable bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users u WHERE u.number = $2 AND u.active AND u.id <> ALL ($3::uuid[])) AND NOT EXISTS (SELECT FROM "+fields.From+
			" JOIN users u ON u.id = e.user_id WHERE u.number = $2 AND "+fields.Find("status").Select()+" <> 'Active')", v.Today, to, users).Scan(&usable); err != nil {
			return err
		}
		if !usable {
			return httpapi.Invalid(map[string]string{"passTo": "Choose somebody who can sign in."})
		}
	}
	for _, user := range users {
		var number int64
		if err := tx.QueryRow(ctx, "SELECT number FROM users WHERE id = $1", user).Scan(&number); err != nil {
			return err
		}
		named, err := approvals.NamedIn(ctx, tx, number)
		if err != nil {
			return err
		}
		if len(named) > 0 && to == 0 {
			return conflict("passOn", "Somebody else has to decide first what this person decides by name.")
		}
		if err := approvals.PassOn(ctx, tx, number, to); err != nil {
			return err
		}
		if err := forget(ctx, tx, user, number); err != nil {
			return err
		}
		if err := unfilter(ctx, tx, user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE saved_lists SET owner_id = $2 WHERE owner_id = $1 AND shared", user, v.User.ID); err != nil {
			return err
		}
	}
	return nil
}

// erase deletes kinds of records about somebody, and writes down that it did.
func (s *Service) erase(ctx context.Context, tx pgx.Tx, v *access.Viewer, one chosen, reason string) error {
	whole := slices.Contains(one.kinds, Profile)
	var id int64
	if err := tx.QueryRow(ctx, "INSERT INTO erased (employee_id, kinds, whole, action, by, reason) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id",
		one.id, one.kinds, whole, s.action(), v.User.ID, reason).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO erased_sources (erased_id, site, source) SELECT $1, site, source FROM imported_ids WHERE kind = 'person' AND employee_id = $2", id, one.id); err != nil {
		return err
	}
	for _, kind := range one.kinds {
		if c := Category(kind); c != 0 {
			// An import knows them, and brings them again when it may.
			if _, err := tx.Exec(ctx, "UPDATE imported_files i SET erased_id = $3 FROM employee_files f WHERE f.id = i.file_id AND f.employee_id = $1 AND f.category_id = $2", one.id, c, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM employee_files WHERE employee_id = $1 AND category_id = $2", one.id, c); err != nil {
				return err
			}
		}
	}
	if slices.Contains(one.kinds, Voluntary) {
		if err := unask(ctx, tx, one.id); err != nil {
			return err
		}
	}
	for _, k := range Kinds {
		if !slices.Contains(one.kinds, k.Key) {
			continue
		}
		if k.Key == Profile {
			if err := s.leave(ctx, tx, one.id); err != nil {
				return err
			}
		}
		for _, p := range k.Parts {
			if p.Employee == "" || p.Counted || p.With != "" && s.action() != Redact {
				continue
			}
			if s.redacts(p) {
				if err := clear(ctx, tx, p, one.id); err != nil {
					return err
				}
				continue
			}
			do := "DELETE FROM " + p.Table + " t"
			if p.Columns != nil {
				do = "UPDATE " + p.Table + " t SET " + strings.Join(p.Columns, " = NULL, ") + " = NULL"
			}
			do += " WHERE (" + p.Employee + ") = $1"
			if p.Where != "" {
				do += " AND " + p.Where
			}
			if _, err := tx.Exec(ctx, do, one.id); err != nil {
				return err
			}
		}
	}
	if whole && s.action() == Redact {
		if err := nameless(ctx, tx, one.id); err != nil {
			return err
		}
	} else if !whole {
		// Programs that ask for changes read this person again.
		if _, err := tx.Exec(ctx, "UPDATE employees SET changed_at = now() WHERE id = $1", one.id); err != nil {
			return err
		}
	}
	return note(ctx, tx, "remove", "records", "", []int64{one.id}, one.kinds)
}

// leave takes somebody out of what others have, before the profile goes.
func (s *Service) leave(ctx context.Context, tx pgx.Tx, id int64) error {
	// What they were still writing is nobody's. What was final stays with whom it is about.
	if _, err := tx.Exec(ctx, "DELETE FROM review_papers WHERE writer_id = $1 AND done_at IS NULL", id); err != nil {
		return err
	}
	if err := scrub(ctx, tx, id); err != nil {
		return err
	}
	return unlink(ctx, tx, id)
}

type erasedShown struct {
	ID       string     `json:"id"`
	Employee string     `json:"employee"`
	Sources  []string   `json:"sources"`
	Kinds    []string   `json:"kinds"`
	Whole    bool       `json:"whole"`
	Action   string     `json:"action"`
	By       *string    `json:"by"`
	At       time.Time  `json:"at"`
	Reason   string     `json:"reason"`
	Allowed  *time.Time `json:"allowed"`
}

// deleted is the list of what was deleted, newest first.
func (s *Service) deleted(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	q := httpapi.ReadQuery(r)
	file, before := q.OneOf("format", "csv") == "csv", int64(0)
	if text := q.Text("before"); text != "" {
		var ok bool
		if before, ok = httpapi.ParseID(text); !ok {
			q.Wrong("before", "It must be the id of a deletion.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	var most *int
	if !file {
		n := peoplePerPage + 1
		most = &n
	}
	rows, err := s.DB.Query(r.Context(), `SELECT x.id::text, x.employee_id::text, ARRAY(SELECT source FROM erased_sources WHERE erased_id = x.id ORDER BY site, source),
			x.kinds, x.whole, x.action, coalesce(u.name, $3), x.at, x.reason, x.allowed_at
		FROM erased x LEFT JOIN users u ON u.id = x.by WHERE $1 = 0 OR x.id < $1 ORDER BY x.id DESC LIMIT $2`, before, most, fields.Redacted)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]erasedShown{}, rows, pgx.RowToStructByPos[erasedShown])
	if err != nil {
		return err
	}
	if !file {
		more := len(all) > peoplePerPage
		if more {
			all = all[:peoplePerPage]
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"deleted": all, "more": more})
		return nil
	}
	// For restoring an old backup: it says what to delete again.
	out := bytes.NewBufferString("\ufeff")
	lines := csv.NewWriter(out)
	lines.UseCRLF = true
	_ = lines.Write([]string{"employee", "bamboohr", "kinds", "whole", "action", "day", "reason"})
	for _, x := range all {
		_ = lines.Write([]string{x.Employee, strings.Join(x.Sources, " "), strings.Join(x.Kinds, " "), strconv.FormatBool(x.Whole), x.Action, x.At.In(s.Company.Time().Location()).Format(time.DateOnly), reports.Harmless(x.Reason)})
	}
	lines.Flush()
	if err := lines.Error(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="deleted.csv"`)
	_, err = w.Write(out.Bytes())
	return err
}

// allow lets an import bring somebody again, such as after they were hired again.
func (s *Service) allow(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	missing := httpapi.Fail(http.StatusNotFound, "There is no deletion with this id.")
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return missing
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var employee int64
		var allowed bool
		if err := tx.QueryRow(r.Context(), "SELECT employee_id, allowed_at IS NOT NULL FROM erased WHERE id = $1 FOR UPDATE", id).Scan(&employee, &allowed); errors.Is(err, pgx.ErrNoRows) {
			return missing
		} else if err != nil || allowed {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE erased SET allowed_at = now(), allowed_by = $2 WHERE id = $1", id, v.User.ID); err != nil {
			return err
		}
		return note(r.Context(), tx, "change", "records", "", []int64{employee}, []string{"importAgain"})
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
