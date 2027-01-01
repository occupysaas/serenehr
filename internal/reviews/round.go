package reviews

import (
	"context"
	"maps"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// input is what someone sends about a round. What is left out stays as it is.
type input struct {
	Name       *string `json:"name"`
	Starts     *string `json:"starts"`
	Ends       *string `json:"ends"`
	SelfDue    *string `json:"selfDue"`
	ManagerDue *string `json:"managerDue"`
	Places     *struct {
		Departments []string `json:"departments"`
		Divisions   []string `json:"divisions"`
		Locations   []string `json:"locations"`
	} `json:"places"`
	// HiredBy is empty for everyone.
	HiredBy   *string     `json:"hiredBy"`
	Overall   *bool       `json:"overall"`
	Levels    *[]level    `json:"levels"`
	Questions *[]question `json:"questions"`
	// Version is the round's as it was read.
	Version *int `json:"version"`
}

func isDay(text string) bool {
	day, err := time.Parse(time.DateOnly, text)
	return err == nil && day.Year() >= 1900
}

// apply puts what was sent into a round and says what is wrong with it.
func (in *input) apply(ctx context.Context, tx pgx.Tx, r *round) (map[string]string, error) {
	wrong := map[string]string{}
	if in.Name != nil {
		r.name = *in.Name
	}
	words(wrong, "name", &r.name, longName, true)
	for _, d := range []struct {
		name string
		from *string
		to   *string
	}{{"starts", in.Starts, &r.starts}, {"ends", in.Ends, &r.ends}, {"selfDue", in.SelfDue, &r.selfDue}, {"managerDue", in.ManagerDue, &r.managerDue}} {
		if d.from != nil {
			*d.to = *d.from
		}
		if !isDay(*d.to) {
			wrong[d.name] = "It must be a day such as 2026-12-31."
		}
	}
	if wrong["starts"] == "" && wrong["ends"] == "" && r.ends < r.starts {
		wrong["ends"] = "It can't be before the first day."
	}
	if wrong["selfDue"] == "" && wrong["managerDue"] == "" && r.managerDue < r.selfDue {
		wrong["managerDue"] = "It can't be before the self-reviews are due."
	}
	if in.HiredBy != nil {
		r.hiredBy = in.HiredBy
		if *in.HiredBy == "" {
			r.hiredBy = nil
		} else if !isDay(*in.HiredBy) {
			wrong["hiredBy"] = "It must be a day such as 2026-12-31."
		}
	}
	if in.Overall != nil {
		r.Overall = *in.Overall
	}
	if in.Levels != nil {
		r.Levels = *in.Levels
	}
	if in.Questions != nil {
		r.Questions = *in.Questions
	}
	maps.Copy(wrong, r.check())
	if in.Places != nil {
		for _, list := range []struct {
			name, list string
			from       []string
			to         *[]int64
		}{{"places.departments", "department", in.Places.Departments, &r.places.Departments}, {"places.divisions", "division", in.Places.Divisions, &r.places.Divisions}, {"places.locations", "location", in.Places.Locations, &r.places.Locations}} {
			ids := []int64{}
			for _, text := range list.from {
				if id, ok := httpapi.ParseID(text); ok && !slices.Contains(ids, id) {
					ids = append(ids, id)
				} else if !ok {
					wrong[list.name] = "The list doesn't have this option."
				}
			}
			slices.Sort(ids)
			// An archived one can stay where it is.
			var known int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM list_options WHERE list = $1 AND id = ANY ($2) AND (NOT archived OR id = ANY ($3))", list.list, ids, *list.to).Scan(&known); err != nil {
				return nil, err
			}
			if known != len(ids) {
				wrong[list.name] = "The list doesn't have this option."
			}
			*list.to = ids
		}
	}
	return wrong, nil
}

func (s *Service) create(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	body, err := httpapi.Read[input](w, req)
	if err != nil {
		return err
	}
	ctx := req.Context()
	r := &round{form: form{Overall: true, Questions: []question{}}}
	r.places = places{[]int64{}, []int64{}, []int64{}}
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		last, err := load(ctx, tx, "ORDER BY r.id DESC LIMIT 1")
		if err != nil {
			return err
		}
		if len(last) > 0 {
			r.form = last[0].form
			body.Levels, body.Questions, body.Overall = nil, nil, nil
		}
		wrong, err := body.apply(ctx, tx, r)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		if err := tx.QueryRow(ctx, `INSERT INTO review_rounds (name, starts, ends, self_due, manager_due, places, hired_by, overall, scale, created_by)
			VALUES ($1, $2::text::date, $3::text::date, $4::text::date, $5::text::date, $6, $7::text::date, $8, $9, $10) RETURNING id`,
			r.name, r.starts, r.ends, r.selfDue, r.managerDue, r.places, r.hiredBy, r.Overall, r.Levels, v.User.ID).Scan(&r.id); err != nil {
			return err
		}
		return writeQuestions(ctx, tx, r.id, r.Questions)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": text(r.id)})
	return nil
}

// changing locks the round in the path, and lets do change it if it still has the version that
// the person read.
func (s *Service) changing(w http.ResponseWriter, req *http.Request, version *int, do func(pgx.Tx, *round) error) error {
	if version == nil {
		return httpapi.Invalid(map[string]string{"version": "It is missing."})
	}
	if err := pgx.BeginFunc(req.Context(), s.DB, func(tx pgx.Tx) error {
		r, err := find(req, tx, true)
		if err != nil {
			return err
		}
		if r.version != *version {
			return errChanged
		}
		return do(tx, r)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) change(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	body, err := httpapi.Read[input](w, req)
	if err != nil {
		return err
	}
	ctx := req.Context()
	return s.changing(w, req, body.Version, func(tx pgx.Tx, r *round) error {
		switch r.state() {
		case ended:
			return errEnded
		case running:
			if body.Starts != nil || body.Ends != nil || body.Places != nil || body.HiredBy != nil || body.Overall != nil || body.Levels != nil || body.Questions != nil {
				return errStarted
			}
		}
		before := slices.Clone(r.Questions)
		wrong, err := body.apply(ctx, tx, r)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		if !slices.Equal(before, r.Questions) {
			r.formVersion++
			if err := writeQuestions(ctx, tx, r.id, r.Questions); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE review_rounds SET name = $2, starts = $3::text::date, ends = $4::text::date, self_due = $5::text::date, manager_due = $6::text::date,
			places = $7, hired_by = $8::text::date, overall = $9, scale = $10, form_version = $11, version = version + 1, changed_at = now() WHERE id = $1`,
			r.id, r.name, r.starts, r.ends, r.selfDue, r.managerDue, r.places, r.hiredBy, r.Overall, r.Levels, r.formVersion)
		return err
	})
}

func (s *Service) remove(w http.ResponseWriter, req *http.Request, _ *access.Viewer) error {
	q := httpapi.ReadQuery(req)
	version := q.Int("version", 0, 1, math.MaxInt32)
	if err := q.Err(); err != nil {
		return err
	}
	if version == 0 {
		return wrongField("version", "It says which version of the round is deleted.")
	}
	if err := pgx.BeginFunc(req.Context(), s.DB, func(tx pgx.Tx) error {
		r, err := find(req, tx, true)
		if err != nil {
			return err
		}
		if r.state() != draft {
			return errStarted
		}
		if version != r.version {
			return errChanged
		}
		_, err = tx.Exec(req.Context(), "DELETE FROM review_rounds WHERE id = $1", r.id)
		return err
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// line is a round in the list.
type line struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Starts     string `json:"starts"`
	Ends       string `json:"ends"`
	SelfDue    string `json:"selfDue"`
	ManagerDue string `json:"managerDue"`
}

func asLine(r *round) line {
	return line{text(r.id), r.name, r.state(), r.starts, r.ends, r.selfDue, r.managerDue}
}

// counted is a round with how far it is.
type counted struct {
	line
	numbers
}

// list has the rounds, newest first. Whoever has the permission but can't see everyone's job gets
// only what is missing.
func (s *Service) list(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	answer := struct {
		Rounds  []counted `json:"rounds"`
		More    bool      `json:"hasMore"`
		Manage  bool      `json:"manage"`
		Missing []string  `json:"missing"`
	}{Rounds: []counted{}, Manage: manages(v), Missing: missing(v)}
	if !answer.Manage {
		if !v.May(access.ManageReviews) || v.Away() {
			return errForbidden
		}
		httpapi.JSON(w, http.StatusOK, answer)
		return nil
	}
	q := httpapi.ReadQuery(req)
	page := q.Int("page", 1, 1, 1_000_000)
	if err := q.Err(); err != nil {
		return err
	}
	all, err := load(req.Context(), s.DB, "ORDER BY r.id DESC LIMIT $1 OFFSET $2", pageSize+1, (page-1)*pageSize)
	if err != nil {
		return err
	}
	answer.More = len(all) > pageSize
	all = all[:min(len(all), pageSize)]
	standing, err := boards(req.Context(), s.DB, all, v.Today, nil)
	if err != nil {
		return err
	}
	for _, r := range all {
		answer.Rounds = append(answer.Rounds, counted{asLine(r), standing[r.id].count()})
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) details(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	r, err := find(req, s.DB, false)
	if err != nil {
		return err
	}
	unfinished, opens := 0, 0
	if r.state() == running {
		b, err := boardOf(req.Context(), s.DB, r, v.Today)
		if err != nil {
			return err
		}
		for id := range b.standings {
			if len(b.unfinished(r, id)) > 0 {
				unfinished++
			}
			if b.opensAtEnd(id) {
				opens++
			}
		}
	}
	httpapi.JSON(w, http.StatusOK, struct {
		line
		form
		// Unfinished is how many people are still to get a self-review or a manager's review.
		Unfinished int `json:"unfinished"`
		// Opens is about how many people something opens when the round ends.
		Opens   int                 `json:"opens"`
		Places  map[string][]string `json:"places"`
		HiredBy *string             `json:"hiredBy"`
		Version int                 `json:"version"`
	}{asLine(r), r.form, unfinished, opens, map[string][]string{"departments": texts(r.places.Departments), "divisions": texts(r.places.Divisions), "locations": texts(r.places.Locations)}, r.hiredBy, r.version})
	return nil
}
