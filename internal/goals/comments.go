package goals

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
)

const longComment = 10000

func addComment(ctx context.Context, tx pgx.Tx, v *access.Viewer, g *goal, text string) (id int64, err error) {
	err = tx.QueryRow(ctx, "INSERT INTO goal_comments (goal_id, employee_id, author_id, text) VALUES ($1, $2, $3, $4) RETURNING id", g.id, g.employee, v.User.ID, text).Scan(&id)
	return id, err
}
