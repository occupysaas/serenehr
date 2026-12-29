package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type asKey struct{}

// As returns a context for changes that a person makes. The database writes the log itself,
// and learns from this which account it was.
func As(ctx context.Context, user string) context.Context {
	return context.WithValue(ctx, asKey{}, user)
}

// sayWho tells the database who uses a connection. Most of the time the connection already
// knows, because only changes have a person.
func sayWho(ctx context.Context, conn *pgx.Conn) (bool, error) {
	user, _ := ctx.Value(asKey{}).(string)
	now, _ := conn.PgConn().CustomData()["user"].(string)
	if user == now {
		return true, nil
	}
	if _, err := conn.Exec(ctx, "SELECT set_config('serenehr.user', $1, false)", user); err != nil {
		// Not used again: it may have the wrong person.
		return false, err
	}
	conn.PgConn().CustomData()["user"] = user
	return true, nil
}
