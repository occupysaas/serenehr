package reports

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

type savedList struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Shared bool   `json:"shared"`
	Own    bool   `json:"own"`
	Owner  string `json:"owner"`
	// Editable says that the reader may change and remove it.
	Editable bool    `json:"editable"`
	Choices  Choices `json:"choices"`
}

// saved answers with the reader's own lists and those that others share.
func (s *Service) saved(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	rows, err := s.DB.Query(r.Context(), `SELECT l.id, l.name, l.shared, l.owner_id = $1, u.name, l.choices
		FROM saved_lists l JOIN users u ON u.id = l.owner_id WHERE l.shared OR l.owner_id = $1 ORDER BY lower(l.name), l.id`, v.User.ID)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]savedList{}, rows, func(row pgx.CollectableRow) (savedList, error) {
		var l savedList
		var id int64
		err := row.Scan(&id, &l.Name, &l.Shared, &l.Own, &l.Owner, &l.Choices)
		l.ID, l.Editable = strconv.FormatInt(id, 10), l.Own || v.User.Administrator
		return l, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"lists": all})
	return nil
}

type listToSave struct {
	Name    string  `json:"name"`
	Shared  bool    `json:"shared"`
	Choices Choices `json:"choices"`
}

func readSaved(w http.ResponseWriter, r *http.Request, v *access.Viewer) (listToSave, error) {
	body, err := httpapi.ReadKnown[listToSave](w, r)
	if err != nil {
		return body, err
	}
	wrong := body.Choices.check(v.Catalog, v.Today, false)
	if body.Choices.Filters == nil {
		body.Choices.Filters = []Filter{}
	}
	if body.Name = strings.TrimSpace(body.Name); body.Name == "" || utf8.RuneCountInString(body.Name) > 100 {
		wrong["name"] = "It must have 1 to 100 characters."
	}
	if len(wrong) > 0 {
		return body, httpapi.Invalid(wrong)
	}
	return body, nil
}

func (s *Service) save(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := readSaved(w, r, v)
	if err != nil {
		return err
	}
	var id int64
	if err := s.DB.QueryRow(r.Context(), "INSERT INTO saved_lists (owner_id, name, shared, choices) VALUES ($1, $2, $3, $4) RETURNING id",
		v.User.ID, body.Name, body.Shared, body.Choices).Scan(&id); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": strconv.FormatInt(id, 10)})
	return nil
}

var errNoList = httpapi.Fail(http.StatusNotFound, "There is no such list.")

// editable finds the list that the path names, and whether it is the reader's own. A private
// one of someone else doesn't exist for the reader.
func editable(r *http.Request, tx pgx.Tx, v *access.Viewer) (id int64, own bool, err error) {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return 0, false, errNoList
	}
	err = tx.QueryRow(r.Context(), "SELECT owner_id = $2 FROM saved_lists WHERE id = $1 AND (shared OR owner_id = $2) FOR UPDATE", id, v.User.ID).Scan(&own)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, errNoList
	}
	if err == nil && !own && !v.User.Administrator {
		err = httpapi.Fail(http.StatusForbidden, "Only its owner and administrators can change this list.")
	}
	return id, own, err
}

func (s *Service) replace(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := readSaved(w, r, v)
	if err != nil {
		return err
	}
	return s.change(w, r, v, func(tx pgx.Tx, id int64, own bool) error {
		if !own && !body.Shared {
			return httpapi.Fail(http.StatusForbidden, "Only its owner can stop sharing a list.")
		}
		_, err := tx.Exec(r.Context(), "UPDATE saved_lists SET name = $2, shared = $3, choices = $4, changed_at = now() WHERE id = $1", id, body.Name, body.Shared, body.Choices)
		return err
	})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.change(w, r, v, func(tx pgx.Tx, id int64, _ bool) error {
		_, err := tx.Exec(r.Context(), "DELETE FROM saved_lists WHERE id = $1", id)
		return err
	})
}

func (s *Service) change(w http.ResponseWriter, r *http.Request, v *access.Viewer, do func(tx pgx.Tx, id int64, own bool) error) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		id, own, err := editable(r, tx, v)
		if err != nil {
			return err
		}
		return do(tx, id, own)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
