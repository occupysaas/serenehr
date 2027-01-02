package retention

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

type personShown struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type holdShown struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Reason    string        `json:"reason"`
	Everybody bool          `json:"everybody"`
	People    []personShown `json:"people"`
	By        *string       `json:"by"`
	At        time.Time     `json:"at"`
	EndedBy   *string       `json:"endedBy"`
	EndedAt   *time.Time    `json:"endedAt"`
}

func (s *Service) holds(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	rows, err := s.DB.Query(r.Context(), `SELECT h.id::text, h.name, h.reason, h.everybody,
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', e.id::text, 'name', `+fields.Find("displayName").Select()+`) ORDER BY e.id) FROM hold_people p JOIN employees e ON e.id = p.employee_id WHERE p.hold_id = h.id), '[]'),
			coalesce(u.name, $1), h.created_at, CASE WHEN h.ended_at IS NOT NULL THEN coalesce(x.name, $1) END, h.ended_at
		FROM holds h LEFT JOIN users u ON u.id = h.created_by LEFT JOIN users x ON x.id = h.ended_by
		ORDER BY h.ended_at DESC NULLS FIRST, h.id DESC LIMIT 200`, fields.Redacted)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]holdShown{}, rows, pgx.RowToStructByPos[holdShown])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"holds": all})
	return nil
}

// words checks a text that somebody wrote.
func words(wrong map[string]string, name, text string, most int, needed bool) string {
	text = strings.TrimSpace(text)
	switch {
	case needed && text == "":
		wrong[name] = "It is missing."
	case utf8.RuneCountInString(text) > most:
		wrong[name] = "It is too long."
	}
	return text
}

// lockPeople waits for whoever changes these people right now, and finds those who exist. nil
// is everybody.
func lockPeople(ctx context.Context, tx pgx.Tx, ids []int64) ([]int64, error) {
	rows, err := tx.Query(ctx, "SELECT id FROM employees WHERE $1::bigint[] IS NULL OR id = ANY($1) ORDER BY id FOR UPDATE", ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

const mostHeld = 2000

// readPeople turns ids from a request into numbers.
func readPeople(wrong map[string]string, name string, all []string) []int64 {
	ids := []int64{}
	for _, one := range all {
		id, ok := httpapi.ParseID(one)
		if !ok {
			wrong[name] = "It must have ids of employees."
			return nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > mostHeld {
		wrong[name] = "There are too many."
	}
	return ids
}

var errNoPerson = httpapi.Invalid(map[string]string{"people": "One of them doesn't exist."})

func (s *Service) addHold(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	in, err := httpapi.ReadKnown[struct {
		Name      string   `json:"name"`
		Reason    string   `json:"reason"`
		Everybody bool     `json:"everybody"`
		People    []string `json:"people"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	name, reason := words(wrong, "name", in.Name, 200, true), words(wrong, "reason", in.Reason, 5000, false)
	ids := readPeople(wrong, "people", in.People)
	if in.Everybody == (len(ids) > 0) && wrong["people"] == "" {
		wrong["people"] = "Choose some people, or everybody."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	var id int64
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lock(r.Context(), tx); err != nil {
			return err
		}
		wanted := ids
		if in.Everybody {
			wanted = nil
		}
		found, err := lockPeople(r.Context(), tx, wanted)
		if err != nil {
			return err
		}
		if !in.Everybody && len(found) < len(ids) {
			return errNoPerson
		}
		if err := tx.QueryRow(r.Context(), "INSERT INTO holds (name, reason, everybody, created_by) VALUES ($1, $2, $3, $4) RETURNING id", name, reason, in.Everybody, v.User.ID).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "INSERT INTO hold_people (hold_id, employee_id) SELECT $1, unnest($2::bigint[])", id, ids); err != nil {
			return err
		}
		return note(r.Context(), tx, "add", "holds", name, ids, nil)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": text(id)})
	return nil
}

// openHold finds the hold that the path names and locks it.
func openHold(r *http.Request, tx pgx.Tx) (id int64, name string, everybody bool, err error) {
	missing := httpapi.Fail(http.StatusNotFound, "There is no hold with this id.")
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return 0, "", false, missing
	}
	if err := lock(r.Context(), tx); err != nil {
		return 0, "", false, err
	}
	var ended bool
	err = tx.QueryRow(r.Context(), "SELECT name, everybody, ended_at IS NOT NULL FROM holds WHERE id = $1", id).Scan(&name, &everybody, &ended)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", false, missing
	}
	if err == nil && ended {
		err = errChanged
	}
	return id, name, everybody, err
}

// changeHold gives a hold another name or reason, or adds people. Nobody is taken out: for that
// the hold has to end.
func (s *Service) changeHold(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	in, err := httpapi.ReadKnown[struct {
		Name   *string  `json:"name"`
		Reason *string  `json:"reason"`
		Add    []string `json:"add"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	changed := []string{}
	if in.Name != nil {
		*in.Name = words(wrong, "name", *in.Name, 200, true)
		changed = append(changed, "name")
	}
	if in.Reason != nil {
		*in.Reason = words(wrong, "reason", *in.Reason, 5000, false)
		changed = append(changed, "reason")
	}
	ids := readPeople(wrong, "people", in.Add)
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		id, name, everybody, err := openHold(r, tx)
		if err != nil {
			return err
		}
		if everybody && len(ids) > 0 {
			return httpapi.Invalid(map[string]string{"people": "It covers everybody already."})
		}
		found, err := lockPeople(r.Context(), tx, ids)
		if err != nil {
			return err
		}
		if len(found) < len(ids) {
			return errNoPerson
		}
		if len(ids) > 0 {
			changed = append(changed, "people")
		}
		if len(changed) == 0 {
			return nil
		}
		if _, err := tx.Exec(r.Context(), "UPDATE holds SET name = coalesce($2, name), reason = coalesce($3, reason) WHERE id = $1", id, in.Name, in.Reason); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "INSERT INTO hold_people (hold_id, employee_id) SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING", id, ids); err != nil {
			return err
		}
		if in.Name != nil {
			name = *in.Name
		}
		return note(r.Context(), tx, "change", "holds", name, ids, changed)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// endHold also deletes the earlier versions of everybody whom no other hold covers.
func (s *Service) endHold(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		id, name, _, err := openHold(r, tx)
		if err != nil {
			return err
		}
		var ids []int64
		if err := tx.QueryRow(r.Context(), "SELECT ARRAY(SELECT employee_id FROM hold_people WHERE hold_id = $1 ORDER BY employee_id)", id).Scan(&ids); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE holds SET ended_at = now(), ended_by = $2 WHERE id = $1", id, v.User.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "DELETE FROM kept_versions k WHERE NOT on_hold(k.employee_id)"); err != nil {
			return err
		}
		return note(r.Context(), tx, "remove", "holds", name, ids, nil)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type versionShown struct {
	ID      string          `json:"id"`
	Source  string          `json:"source"`
	Removed bool            `json:"removed"`
	By      *string         `json:"by"`
	At      time.Time       `json:"at"`
	Was     json.RawMessage `json:"was"`
}

// versions is what was there before changes during a hold, newest first.
func (s *Service) versions(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errNobody
	}
	q := httpapi.ReadQuery(r)
	before, whole := int64(0), q.OneOf("format", "json") == "json"
	if text := q.Text("before"); text != "" {
		if before, ok = httpapi.ParseID(text); !ok {
			q.Wrong("before", "It must be the id of a version.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	most, was := peoplePerPage+1, "k.was - 'data'" // without the bytes of a photo
	if whole {
		most, was = 1_000_000, "k.was"
	}
	answer := struct {
		Versions []versionShown `json:"versions"`
		More     bool           `json:"more"`
	}{Versions: []versionShown{}}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM employees WHERE id = $1)", id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNobody
		}
		rows, err := tx.Query(r.Context(), "SELECT k.id::text, k.source, k.removed, coalesce(u.name, $4), k.at, "+was+` FROM kept_versions k LEFT JOIN users u ON u.id = k.user_id
			WHERE k.employee_id = $1 AND ($2 = 0 OR k.id < $2) ORDER BY k.id DESC LIMIT $3`, id, before, most, fields.Redacted)
		if err != nil {
			return err
		}
		if answer.Versions, err = pgx.AppendRows(answer.Versions, rows, pgx.RowToStructByPos[versionShown]); err != nil {
			return err
		}
		if len(answer.Versions) == 0 {
			return nil
		}
		return note(r.Context(), tx, "view", "records", "", []int64{id}, []string{"earlierVersions"})
	}); err != nil {
		return err
	}
	if !whole && len(answer.Versions) > peoplePerPage {
		answer.Versions, answer.More = answer.Versions[:peoplePerPage], true
	}
	if whole {
		w.Header().Set("Content-Disposition", `attachment; filename="versions-`+text(id)+`.json"`)
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}
