package goals

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const longComment = 10000

type comment struct {
	ID      string `json:"id"`
	Author  *int64 `json:"authorUserId"`
	Created string `json:"createdAt"`
	Text    string `json:"text"`
	Edit    bool   `json:"canEdit"`
	Delete  bool   `json:"canDelete"`

	name *string
}

func addComment(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, text string) (id int64, err error) {
	err = tx.QueryRow(ctx, "INSERT INTO goal_comments (goal_id, employee_id, author_id, text) VALUES ($1, $2, $3, $4) RETURNING id", g.id, g.employee, v.User.ID, text).Scan(&id)
	return id, err
}

// comments reads those of a goal that the viewer may see, newest first.
func comments(ctx context.Context, db querier, v *access.Viewer, g *goal, where string, args ...any) ([]comment, error) {
	may := may(v, g)
	rows, err := db.Query(ctx, `SELECT c.id, u.number, c.created_at, c.text, coalesce(c.author_id = $2, false), coalesce(e.name, u.name, $3)
		FROM goal_comments c LEFT JOIN users u ON u.id = c.author_id
			LEFT JOIN LATERAL (SELECT coalesce(nullif(preferred_name, ''), first_name) || ' ' || last_name AS name FROM employees WHERE user_id = u.id) e ON true
		WHERE c.goal_id = $1 `+where, append([]any{g.id, v.User.ID, fields.Redacted}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]comment{}, rows, func(row pgx.CollectableRow) (comment, error) {
		var c comment
		var id int64
		var at time.Time
		var own bool
		err := row.Scan(&id, &c.Author, &at, &c.Text, &own, &c.name)
		c.ID, c.Created = text(id), utc(at)
		c.Edit, c.Delete = may.Comment && own, may.Comment && (own || v.User.Administrator)
		return c, err
	})
}

// newest are the last comments in the order in which they were written.
func newest(ctx context.Context, db querier, v *access.Viewer, g *goal) ([]comment, error) {
	all, err := comments(ctx, db, v, g, "ORDER BY c.id DESC LIMIT $4", most)
	slices.Reverse(all)
	return all, err
}

func (s *Service) listComments(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	var all []comment
	if err := s.atOnce(r.Context(), func(tx pgx.Tx) error {
		g, _, err := find(r, tx, v, false)
		if err == nil {
			all, err = newest(r.Context(), tx, v, g)
		}
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"comments": all})
	return nil
}

func readComment(w http.ResponseWriter, r *http.Request) (string, error) {
	body, err := httpapi.ReadKnown[struct {
		Text string `json:"text"`
	}](w, r)
	if err != nil {
		return "", err
	}
	wrong := problems{}
	text := wrong.words("text", body.Text, longComment)
	return text, wrong.err()
}

// onComments does something to the comments of the goal in the path. do returns the id of the
// one to answer with, or 0.
func (s *Service) onComments(r *http.Request, v *access.Viewer, do func(context.Context, pgx.Tx, *goal) (int64, error)) (*comment, error) {
	ctx := r.Context()
	var answer *comment
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		g, may, err := find(r, tx, v, true)
		if err != nil {
			return err
		}
		if !may.Comment {
			return cannot(g)
		}
		id, err := do(ctx, tx, g)
		if err != nil || id == 0 {
			return err
		}
		all, err := comments(ctx, tx, v, g, "AND c.id = $4", id)
		if err == nil {
			answer = &all[0]
		}
		return err
	})
	return answer, err
}

func (s *Service) comment(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	text, err := readComment(w, r)
	if err != nil {
		return err
	}
	c, err := s.onComments(r, v, func(ctx context.Context, tx pgx.Tx, g *goal) (int64, error) { return addComment(ctx, tx, v, g, text) })
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, c)
	return nil
}

// theComment finds the one in the path, among those of a goal.
func theComment(r *http.Request, tx pgx.Tx, v *access.Viewer, g *goal) (int64, comment, error) {
	missing := httpapi.Fail(http.StatusNotFound, "There is no such comment.")
	id, ok := httpapi.ParseID(r.PathValue("commentId"))
	if !ok {
		return 0, comment{}, missing
	}
	all, err := comments(r.Context(), tx, v, g, "AND c.id = $4", id)
	if err != nil {
		return 0, comment{}, err
	}
	if len(all) == 0 {
		return 0, comment{}, missing
	}
	return id, all[0], nil
}

func (s *Service) changeComment(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	text, err := readComment(w, r)
	if err != nil {
		return err
	}
	c, err := s.onComments(r, v, func(ctx context.Context, tx pgx.Tx, g *goal) (int64, error) {
		id, c, err := theComment(r, tx, v, g)
		if err != nil {
			return 0, err
		}
		if !c.Edit {
			return 0, httpapi.Fail(http.StatusForbidden, "Only whoever wrote a comment can change it.")
		}
		_, err = tx.Exec(ctx, "UPDATE goal_comments SET text = $2, changed_at = now() WHERE id = $1", id, text)
		return id, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, c)
	return nil
}

func (s *Service) removeComment(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if _, err := s.onComments(r, v, func(ctx context.Context, tx pgx.Tx, g *goal) (int64, error) {
		id, c, err := theComment(r, tx, v, g)
		if err != nil {
			return 0, err
		}
		if !c.Delete {
			return 0, httpapi.Fail(http.StatusForbidden, "Only whoever wrote a comment and administrators can delete it.")
		}
		if err := s.mayGo(ctx, tx, v, g, commentMade, id); err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, "DELETE FROM goal_comments WHERE id = $1", id)
		return 0, err
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
