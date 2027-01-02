package approvals

import (
	"context"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Named is where an account decides by name: in the rule of a kind, or in requests that wait.
type Named struct {
	What  string `json:"what"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// NamedIn finds where somebody is needed to decide, by the number of the account. Steps that are
// over don't need anybody.
func NamedIn(ctx context.Context, db DB, number int64) ([]Named, error) {
	rows, err := db.Query(ctx, `SELECT what, kind, count(*)::integer FROM (
			SELECT 'rule' AS what, kind, steps, 0 AS step FROM approval_rules UNION ALL
			SELECT 'waiting', kind, steps, step FROM approvals WHERE state = 'pending') x
		WHERE EXISTS (SELECT FROM jsonb_array_elements(steps) WITH ORDINALITY s(one, n) WHERE n > step
			AND one -> 'approvers' @> jsonb_build_array(jsonb_build_object('kind', 'person', 'id', $1::text)))
		GROUP BY what, kind ORDER BY what, kind`, strconv.FormatInt(number, 10))
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]Named{}, rows, pgx.RowToStructByPos[Named])
}

// PassOn puts another account where somebody decides by name, and takes the number out of
// everything that is over. Both are numbers. to is 0 if nobody is needed.
func PassOn(ctx context.Context, tx pgx.Tx, number, to int64) error {
	old := Approver{"person", strconv.FormatInt(number, 10)}
	become := Approver{Kind: "person"}
	if to != 0 {
		become.ID = strconv.FormatInt(to, 10)
	}
	names := `steps @? ('$[*].approvers[*] ? (@.kind == "person" && @.id == "' || $1::text || '")')::jsonpath`

	rows, err := tx.Query(ctx, "SELECT kind, steps FROM approval_rules WHERE "+names+" ORDER BY kind FOR UPDATE", old.ID)
	if err != nil {
		return err
	}
	type rule struct {
		Kind  string
		Steps []Step
	}
	rules, err := pgx.CollectRows(rows, pgx.RowToStructByPos[rule])
	if err != nil {
		return err
	}
	for _, r := range rules {
		for i := range r.Steps {
			all := r.Steps[i].Approvers
			at := slices.Index(all, old)
			if at < 0 {
				continue
			}
			// An approver can be in a step once.
			if slices.Contains(all, become) {
				r.Steps[i].Approvers = slices.Delete(all, at, at+1)
			} else {
				all[at] = become
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE approval_rules SET steps = $2 WHERE kind = $1", r.Kind, r.Steps); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx, "SELECT FROM approvals WHERE "+names+" ORDER BY id FOR UPDATE", old.ID); err != nil {
		return err
	}
	if rows, err = tx.Query(ctx, "SELECT id, state, step, steps FROM approvals WHERE "+names+" ORDER BY id", old.ID); err != nil {
		return err
	}
	type request struct {
		ID    int64
		State State
		Step  int
		Steps []Step
	}
	requests, err := pgx.CollectRows(rows, pgx.RowToStructByPos[request])
	if err != nil {
		return err
	}
	for _, r := range requests {
		for i := range r.Steps {
			for j, a := range r.Steps[i].Approvers {
				if a != old {
					continue
				}
				// A second one of the same stays, because decisions have the numbers of the places.
				r.Steps[i].Approvers[j] = Approver{Kind: "person"}
				if r.State == Pending && i >= r.Step {
					r.Steps[i].Approvers[j] = become
				}
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE approvals SET steps = $2 WHERE id = $1", r.ID, r.Steps); err != nil {
			return err
		}
	}
	return nil
}
