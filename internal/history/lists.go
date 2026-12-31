package history

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

func (s *Service) tables(w http.ResponseWriter, _ *http.Request, v *access.Viewer) error {
	type field struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Alias string `json:"alias"`
		Type  string `json:"type"`
	}
	type table struct {
		Alias  string  `json:"alias"`
		Fields []field `json:"fields"`
	}
	all := []table{}
	for _, t := range v.Catalog.Tables() {
		one := table{Alias: t.Name, Fields: []field{}}
		for _, c := range t.Columns {
			if t.Custom && !v.MaySeeAny(c.Field) {
				continue
			}
			one.Fields = append(one.Fields, field{c.Field.ID, c.Field.Label, c.Name, c.Field.Type})
		}
		if t.Custom && len(one.Fields) == 0 {
			continue
		}
		all = append(all, one)
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

type listOption struct {
	ID         int64      `json:"id"`
	Archived   string     `json:"archived"`
	Created    *time.Time `json:"createdDate"`
	ArchivedAt *time.Time `json:"archivedDate"`
	Manageable string     `json:"manageable"`
	Name       string     `json:"name"`
}

type list struct {
	ID         int          `json:"id"`
	FieldID    int          `json:"fieldId"`
	Name       string       `json:"name"`
	Alias      string       `json:"alias"`
	Manageable string       `json:"manageable"`
	Multiple   string       `json:"multiple"`
	Options    []listOption `json:"options"`
}

var yesNo = map[bool]string{true: "yes", false: "no"}

func (s *Service) readList(ctx context.Context, f *fields.Field) (list, error) {
	one := list{ID: f.ID, FieldID: f.ID, Name: f.Label, Alias: f.Name, Manageable: yesNo[f.List], Multiple: yesNo[f.Type == fields.MultiList], Options: []listOption{}}
	if !f.List {
		for i, name := range f.Options {
			one.Options = append(one.Options, listOption{ID: int64(i + 1), Archived: "no", Manageable: "no", Name: name})
		}
		return one, nil
	}
	rows, err := s.DB.Query(ctx, "SELECT id, archived, created_at, archived_at, name FROM list_options WHERE list = $1 ORDER BY lower(name)", f.Name)
	if err != nil {
		return one, err
	}
	one.Options, err = pgx.AppendRows(one.Options, rows, func(row pgx.CollectableRow) (listOption, error) {
		o := listOption{Manageable: "yes"}
		var archived bool
		err := row.Scan(&o.ID, &archived, &o.Created, &o.ArchivedAt, &o.Name)
		o.Archived = yesNo[archived]
		return o, err
	})
	return one, err
}

var errLists = httpapi.Fail(http.StatusForbidden, "You don't have permission to see the lists.")

func (s *Service) lists(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.May(access.ManageLists) {
		return errLists
	}
	q := httpapi.ReadQuery(r)
	q.OneOf("format", "json")
	if err := q.Err(); err != nil {
		return err
	}
	all := []list{}
	for _, f := range v.Catalog.All() {
		if !f.IsList() {
			continue
		}
		one, err := s.readList(r.Context(), f)
		if err != nil {
			return err
		}
		all = append(all, one)
	}
	for _, t := range v.Catalog.Tables() {
		if !t.Custom {
			continue
		}
		for _, c := range t.Columns {
			if !c.Field.IsList() {
				continue
			}
			one, err := s.readList(r.Context(), c.Field)
			if err != nil {
				return err
			}
			all = append(all, one)
		}
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

func (s *Service) setList(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.May(access.ManageLists) {
		return errLists
	}
	q := httpapi.ReadQuery(r)
	q.OneOf("format", "json")
	if err := q.Err(); err != nil {
		return err
	}
	f := v.Catalog.Find(r.PathValue("listFieldId"))
	if f == nil || !f.IsList() {
		return httpapi.Fail(http.StatusNotFound, "There is no list with this id.")
	}
	if !f.List {
		return httpapi.Fail(http.StatusMethodNotAllowed, "The options of this list can't be changed.")
	}
	body, err := httpapi.Read[struct {
		Options []struct {
			ID       int64
			Value    string
			Archived string
		}
	}](w, r)
	if err != nil {
		return err
	}
	if len(body.Options) == 0 {
		return httpapi.Fail(http.StatusBadRequest, "There is nothing to change.")
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		for _, o := range body.Options {
			o.Value = strings.TrimSpace(o.Value)
			if o.Archived != "" && o.Archived != "yes" && o.Archived != "no" {
				return httpapi.Invalid(map[string]string{"archived": "It must be yes or no."})
			}
			if len([]rune(o.Value)) > 100 || strings.ContainsFunc(o.Value, func(r rune) bool { return r < ' ' }) || o.ID == 0 && o.Value == "" {
				return httpapi.Invalid(map[string]string{"value": "It must be a name of at most 100 characters."})
			}
			if o.ID == 0 {
				if _, err := tx.Exec(r.Context(), `INSERT INTO list_options (list, name, archived, archived_at)
					VALUES ($1, $2, $3, CASE WHEN $3 THEN now() END)`, f.Name, o.Value, o.Archived == "yes"); err != nil {
					return err
				}
				continue
			}
			tag, err := tx.Exec(r.Context(), `UPDATE list_options SET name = coalesce(nullif($3, ''), name),
					archived = CASE $4 WHEN 'yes' THEN true WHEN 'no' THEN false ELSE archived END,
					archived_at = CASE WHEN $4 = 'yes' THEN coalesce(archived_at, now()) ELSE archived_at END
				WHERE id = $1 AND list = $2`, o.ID, f.Name, o.Value, o.Archived)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpapi.Fail(http.StatusNotFound, "The list has no option with the id "+strconv.FormatInt(o.ID, 10)+".")
			}
		}
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "list_options_name_key" {
		return &httpapi.Error{Status: http.StatusConflict, Message: "The list already has this option.", Fields: map[string]string{"value": "The list already has it."}}
	}
	if err != nil {
		return err
	}
	one, err := s.readList(r.Context(), f)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, one)
	return nil
}
