package calendar

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Put makes a holiday what an import says, in its transaction, or adds it if id is 0. bad has
// what can't be, by the names of BambooHR's API, and then nothing is written. It asks nobody for
// access.
func (s *Service) Put(ctx context.Context, tx pgx.Tx, id int64, h *Holiday) (now int64, changed bool, bad map[string]string, err error) {
	if err := h.check(ctx, tx); err != nil {
		var problem *httpapi.Error
		if errors.As(err, &problem) {
			return id, false, problem.Fields, nil
		}
		return 0, false, nil, err
	}
	if id == 0 {
		err := tx.QueryRow(ctx, `INSERT INTO holidays (name, starts, ends, public, countries, audience, pay)
			VALUES ($1, $2::text::date, $3::text::date, $4, $5, $6, $7) RETURNING id`, h.Name, h.Start, h.End, h.Public, h.Countries, h.Audience, h.Pay).Scan(&now)
		return now, err == nil, nil, err
	}
	old, err := one(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return 0, false, nil, err
	}
	says := func(h Holiday) (string, error) {
		text, err := json.Marshal([]any{h.Name, h.Start, h.End, h.Public, h.Countries, h.Audience, h.Pay})
		return string(text), err
	}
	was, err := says(old)
	if err != nil {
		return 0, false, nil, err
	}
	will, err := says(*h)
	if err != nil || was == will {
		return id, false, nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE holidays SET name = $2, starts = $3::text::date, ends = $4::text::date, public = $5, countries = $6, audience = $7, pay = $8, updated_at = now() WHERE id = $1`,
		id, h.Name, h.Start, h.End, h.Public, h.Countries, h.Audience, h.Pay)
	return id, err == nil, nil, err
}
