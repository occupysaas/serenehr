package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	long     = 200
	longText = 65536
	mostTeam = 50
)

// experiences are the levels of BambooHR's API.
var experiences = []string{"Entry-level", "Mid-level", "Experienced", "Manager/Supervisor", "Senior Manager/Supervisor", "Executive", "Senior Executive"}

// input is what someone sends about an opening. What is left out stays as it is, and an empty
// text takes a value away.
type input struct {
	Title        *string   `json:"title"`
	Status       *string   `json:"status"`
	Department   *string   `json:"department"`
	Place        *string   `json:"place"`
	Location     *string   `json:"location"`
	Employment   *string   `json:"employmentType"`
	Experience   *string   `json:"experience"`
	Compensation *string   `json:"compensation"`
	Description  *string   `json:"description"`
	Code         *string   `json:"internalCode"`
	Lead         *string   `json:"lead"`
	Team         *[]string `json:"team"`
	// ChangedAt is the opening's changedAt as it was read. With it, nobody overwrites what
	// someone else changed since.
	ChangedAt *time.Time `json:"changedAt"`
}

// problems are what is wrong with a request, by field.
type problems map[string]string

func (p problems) err() error {
	if len(p) > 0 {
		return httpapi.Invalid(p)
	}
	return nil
}

// words puts a text into to, without the spaces around it.
func (p problems) words(name string, from, to *string, longest int) {
	if from == nil {
		return
	}
	*to = strings.TrimSpace(*from)
	if utf8.RuneCountInString(*to) > longest {
		p[name] = fmt.Sprintf("It can have at most %d characters.", longest)
	}
}

// option finds a choice of a list by its name. An archived one can only stay where it is.
func (p problems) option(ctx context.Context, tx pgx.Tx, name, list string, from *string, id **int64) error {
	if from == nil {
		return nil
	}
	wanted := strings.TrimSpace(*from)
	if wanted == "" {
		*id = nil
		return nil
	}
	var found int64
	var archived bool
	err := tx.QueryRow(ctx, "SELECT id, archived FROM list_options WHERE list = $1 AND lower(name) = lower($2)", list, wanted).Scan(&found, &archived)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && archived && (*id == nil || **id != found) {
		p[name] = "The list doesn't have this option."
		return nil
	}
	*id = &found
	return err
}

// apply puts what was sent into an opening and says what is wrong with it.
func (in *input) apply(ctx context.Context, tx pgx.Tx, o *opening, today string) (problems, error) {
	wrong := problems{}
	wrong.words("title", in.Title, &o.title, long)
	wrong.words("employmentType", in.Employment, &o.employment, long)
	wrong.words("experience", in.Experience, &o.experience, long)
	wrong.words("compensation", in.Compensation, &o.compensation, long)
	wrong.words("internalCode", in.Code, &o.code, long)
	wrong.words("description", in.Description, &o.description, longText)
	if o.title == "" {
		wrong["title"] = "It is missing."
	}
	if o.employment == "" {
		wrong["employmentType"] = "It is missing."
	}
	if o.experience != "" && !slices.Contains(experiences, o.experience) {
		wrong["experience"] = "It must be one of: " + strings.Join(experiences, ", ") + "."
	}
	if in.Place != nil {
		o.place = slices.Index(places, *in.Place)
	}
	if err := wrong.option(ctx, tx, "department", "department", in.Department, &o.departmentID); err != nil {
		return nil, err
	}
	if err := wrong.option(ctx, tx, "location", "location", in.Location, &o.locationID); err != nil {
		return nil, err
	}
	switch {
	case o.place < 0:
		wrong["place"] = "It must be one of: " + strings.Join(places, ", ") + "."
	case wrong["location"] != "":
	case o.place == 1 && o.locationID != nil:
		wrong["location"] = "A remote job has none."
	case o.place != 1 && o.locationID == nil:
		wrong["location"] = "It is missing."
	}
	if o.chosen == open && o.description == "" {
		wrong["description"] = "An open job needs one."
	}
	return wrong, in.applyPeople(ctx, tx, o, today, wrong)
}

// applyPeople sets the lead and the team. Whoever is new there must work here.
func (in *input) applyPeople(ctx context.Context, tx pgx.Tx, o *opening, today string, wrong problems) error {
	led := o.lead
	before := slices.Clone(o.team)
	if o.lead != nil {
		before = append(before, *o.lead)
	}
	read := func(name, value string) int64 {
		id, ok := httpapi.ParseID(value)
		if !ok {
			wrong[name] = "It must be the id of an employee."
		}
		return id
	}
	if in.Lead != nil {
		id := read("lead", *in.Lead)
		o.lead = &id
	}
	if in.Team != nil {
		if len(*in.Team) > mostTeam {
			wrong["team"] = fmt.Sprintf("It can have at most %d people.", mostTeam)
			return nil
		}
		o.team = []int64{}
		for _, one := range *in.Team {
			if id := read("team", one); !slices.Contains(o.team, id) {
				o.team = append(o.team, id)
			}
		}
	}
	added := slices.DeleteFunc(slices.Clone(o.team), func(id int64) bool { return slices.Contains(before, id) })
	if in.Lead != nil && (led == nil || *led != *o.lead) {
		added = append(added, *o.lead)
	}
	known, err := people(ctx, tx, today, added)
	if err != nil {
		return err
	}
	for _, id := range added {
		if known[id].here {
			continue
		}
		if in.Lead != nil && *o.lead == id {
			wrong["lead"] = "Nobody with this id works here."
		} else {
			wrong["team"] = "Nobody with this id works here."
		}
	}
	return nil
}

// add writes a new opening.
func add(ctx context.Context, tx pgx.Tx, v *access.Viewer, o *opening, questions map[string]string) error {
	var asked any
	if len(questions) > 0 {
		asked = questions
	}
	if err := tx.QueryRow(ctx, `INSERT INTO job_openings (title, status, department_id, place, location_id, employment_type, experience, compensation, description, internal_code,
			questions, lead_id, posted_at, active_on, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, CASE WHEN $2 = 'Open' THEN now() END, $13::text::date, $14) RETURNING id`,
		o.title, o.chosen, o.departmentID, o.place, o.locationID, o.employment, o.experience, o.compensation, o.description, o.code,
		asked, o.lead, v.Today, v.User.ID).Scan(&o.id); err != nil {
		return err
	}
	return setTeam(ctx, tx, o)
}

// setTeam writes only who joined or left the team, so that the log tells just that.
func setTeam(ctx context.Context, tx pgx.Tx, o *opening) error {
	if _, err := tx.Exec(ctx, "DELETE FROM job_teams WHERE opening_id = $1 AND employee_id <> ALL ($2)", o.id, o.team); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO job_teams SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING", o.id, o.team)
	return err
}

var errForbidden = httpapi.Fail(http.StatusForbidden, "You don't have permission to manage job openings.")

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	body, err := httpapi.Read[input](w, r)
	if err != nil {
		return err
	}
	o := &opening{chosen: draft, place: -1, team: []int64{}}
	if body.Status != nil {
		o.chosen = *body.Status
	}
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		wrong, err := body.apply(r.Context(), tx, o, v.Today)
		if err != nil {
			return err
		}
		if o.chosen != draft && o.chosen != open {
			wrong["status"] = "A new opening is Draft or Open."
		}
		if body.Lead == nil {
			wrong["lead"] = "It is missing."
		}
		if err := wrong.err(); err != nil {
			return err
		}
		return add(r.Context(), tx, v, o, nil)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": text(o.id)})
	return nil
}

var errDeleted = httpapi.Fail(http.StatusConflict, "This opening is deleted. Bring it back first.")

// changing finds an opening that isn't deleted, locks it and lets do change it.
func (s *Service) changing(w http.ResponseWriter, r *http.Request, v *access.Viewer, do func(pgx.Tx, *opening, Rights) error) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		o, rights, err := find(r, tx, v, true)
		if err != nil {
			return err
		}
		if o.deleted {
			return errDeleted
		}
		return do(tx, o, rights)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) change(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.Read[input](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return s.changing(w, r, v, func(tx pgx.Tx, o *opening, rights Rights) error {
		if body.ChangedAt != nil && !body.ChangedAt.Equal(o.changedAt) {
			return httpapi.Fail(http.StatusConflict, "Someone else changed this opening meanwhile.")
		}
		body.ChangedAt = nil
		// The status that counts today, sent back unchanged, is no change. But one that went on
		// hold by itself can be put on hold on purpose.
		if body.Status != nil && *body.Status == o.status && !o.expired() {
			body.Status = nil
		}
		pausing := body.Status != nil && (*body.Status == onHold || *body.Status == filled)
		text := body
		text.Status = nil
		if !rights.Edit && text != (input{}) || pausing && !rights.Pause || !rights.Manage && (body.Status != nil && !pausing || body.Lead != nil || body.Team != nil) {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to change this in the opening.")
		}
		// Changing the text of one that went on hold by itself doesn't publish it again.
		active := o.status == open
		if body.Status != nil {
			o.chosen, active = *body.Status, *body.Status == open
		}
		wrong, err := body.apply(ctx, tx, o, v.Today)
		if err != nil {
			return err
		}
		if !slices.Contains(statuses, o.chosen) {
			wrong["status"] = "It must be one of: " + strings.Join(statuses, ", ") + "."
		}
		if err := wrong.err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE job_openings SET title = $2, status = $3, department_id = $4, place = $5, location_id = $6, employment_type = $7, experience = $8,
				compensation = $9, description = $10, internal_code = $11, lead_id = $12, posted_at = CASE WHEN $3 = 'Open' THEN coalesce(posted_at, now()) ELSE posted_at END,
				active_on = CASE WHEN $13 THEN $14::text::date ELSE active_on END, changed_at = now() WHERE id = $1`,
			o.id, o.title, o.chosen, o.departmentID, o.place, o.locationID, o.employment, o.experience, o.compensation, o.description, o.code, o.lead, active, v.Today); err != nil {
			return err
		}
		if body.Team == nil {
			return nil
		}
		return setTeam(ctx, tx, o)
	})
}

func (s *Service) confirm(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.changing(w, r, v, func(tx pgx.Tx, o *opening, _ Rights) error {
		// Everyone who sees it may.
		if o.chosen != open {
			return httpapi.Fail(http.StatusConflict, "This opening isn't open.")
		}
		_, err := tx.Exec(r.Context(), "UPDATE job_openings SET active_on = $2::text::date WHERE id = $1", o.id, v.Today)
		return err
	})
}

// mark deletes an opening or brings it back.
func (s *Service) mark(w http.ResponseWriter, r *http.Request, v *access.Viewer, set string) error {
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		o, rights, err := find(r, tx, v, true)
		if err != nil {
			return err
		}
		if !rights.Manage {
			return errForbidden
		}
		_, err = tx.Exec(r.Context(), "UPDATE job_openings SET deleted_at = "+set+", changed_at = now() WHERE id = $1", o.id)
		return err
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.mark(w, r, v, "coalesce(deleted_at, now())")
}

func (s *Service) restore(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	return s.mark(w, r, v, "NULL")
}

// settings are those of the careers page.
type settings struct {
	On    bool   `json:"on"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func readSettings(ctx context.Context, db querier) (set settings, err error) {
	err = db.QueryRow(ctx, "SELECT careers, company_name, careers_email FROM company_settings").Scan(&set.On, &set.Name, &set.Email)
	return set, err
}

func (s *Service) settings(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	set, err := readSettings(r.Context(), s.DB)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, set)
	return nil
}

func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	body, err := httpapi.Read[settings](w, r)
	if err != nil {
		return err
	}
	wrong := problems{}
	wrong.words("name", &body.Name, &body.Name, long)
	wrong.words("email", &body.Email, &body.Email, long)
	if body.On && body.Name == "" {
		wrong["name"] = "The careers page needs the company's name."
	}
	if a, err := mail.ParseAddress(body.Email); body.Email != "" && (err != nil || a.Address != body.Email) {
		wrong["email"] = "It must be an email address."
	}
	if err := wrong.err(); err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), "UPDATE company_settings SET careers = $1, company_name = $2, careers_email = $3", body.On, body.Name, body.Email); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
