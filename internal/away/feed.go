package away

import (
	"bytes"
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
)

func (s *Service) feed(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if v.NotHere() {
		return errNotHere
	}
	type feed struct {
		Team     bool       `json:"team"`
		Created  time.Time  `json:"createdAt"`
		LastUsed *time.Time `json:"lastUsedAt"`
	}
	var answer struct {
		Allowed bool  `json:"allowed"`
		Feed    *feed `json:"feed"`
	}
	if err := s.DB.QueryRow(r.Context(), "SELECT away_feeds FROM company_settings").Scan(&answer.Allowed); err != nil {
		return err
	}
	var one feed
	err := s.DB.QueryRow(r.Context(), "SELECT team, created_at, last_used_at FROM away_feeds WHERE user_id = $1", v.User.ID).Scan(&one.Team, &one.Created, &one.LastUsed)
	if err == nil {
		answer.Feed = &one
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) addFeed(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if v.NotHere() {
		return errNotHere
	}
	body, err := httpapi.ReadKnown[struct {
		Team     *bool
		Language string
	}](w, r)
	if err != nil {
		return err
	}
	if body.Team == nil {
		return httpapi.Invalid(map[string]string{"team": "It is missing."})
	}
	if !mail.Known(body.Language) {
		return httpapi.Invalid(map[string]string{"language": "It must be a language of the interface, such as en."})
	}
	secret := auth.NewSecret()
	if err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		// Whoever switches feeds off at this moment waits, and then ends this one too.
		var allowed bool
		if err := tx.QueryRow(r.Context(), "SELECT away_feeds FROM company_settings FOR SHARE").Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return httpapi.Fail(http.StatusConflict, "Calendar addresses are switched off for the company.")
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO away_feeds (user_id, secret_hash, team, language) VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id) DO UPDATE SET secret_hash = excluded.secret_hash, team = excluded.team, language = excluded.language, created_at = now(), last_used_at = NULL`,
			v.User.ID, auth.HashSecret(secret), *body.Team, body.Language)
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"address": s.Accounts.Origin(r) + auth.Path + "/calendar/" + secret + ".ics"})
	return nil
}

func (s *Service) endFeed(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if _, err := s.DB.Exec(r.Context(), "DELETE FROM away_feeds WHERE user_id = $1", v.User.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readFeed answers calendar apps. They can't sign in, so the address is the key. It is taken
// out of the request before anything can fail, because errors are logged with their address.
func (s *Service) readFeed(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutSuffix(r.PathValue("file"), ".ics")
	r = r.WithContext(r.Context())
	address := *r.URL
	address.Path, address.RawPath = auth.Path+"/calendar/", ""
	r.URL, r.RequestURI = &address, address.Path
	r.SetPathValue("file", "")
	w.Header().Set("X-Robots-Tag", "noindex")
	var err error = errNoFeed
	if ok {
		err = s.writeFeed(w, r, secret)
	}
	if err != nil {
		httpapi.WriteError(w, r, err)
	}
}

var errNoFeed = httpapi.Fail(http.StatusNotFound, "There is no calendar at this address.")

func (s *Service) writeFeed(w http.ResponseWriter, r *http.Request, secret string) error {
	hash := auth.HashSecret(secret)
	var id, language string
	var team bool
	err := s.DB.QueryRow(r.Context(), "SELECT user_id::text, team, language FROM away_feeds WHERE secret_hash = $1", hash).Scan(&id, &team, &language)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoFeed
	}
	if err != nil {
		return err
	}
	user, ok, err := s.Accounts.ByID(r.Context(), id)
	if err != nil {
		return err
	}
	if !ok {
		return errNoFeed
	}
	v, err := access.Load(r.Context(), s.DB, user, s.Company.Today())
	if err != nil {
		return err
	}
	all, err := s.visible(r.Context(), v)
	if errors.Is(err, errNotHere) {
		return errNoFeed
	}
	if err != nil {
		return err
	}
	if !team {
		all = pick(all, v, Filter{Employees: []int64{v.Employee}})
	}
	// Whoever has the address gets no more than colleagues do, whatever its owner may see.
	for i := range all {
		all[i].Private = false
	}
	first, last := Window(v.Today)
	if all, err = s.absent(r.Context(), all, first, last); err != nil {
		return err
	}
	events, used := []event{}, map[string]bool{}
	for _, p := range all {
		for _, a := range p.Absences {
			key := "away.event"
			if a.Start == a.End && len(a.Parts) == 1 {
				key = "away.eventPart"
			}
			title := strings.ReplaceAll(mail.Translate(language, key), "{name}", p.Name)
			// The id mostly stays the same while the window moves. A request that leaves out a day
			// of work is in two absences, and apps show only one of two events with the same id.
			uid := "away-" + strconv.FormatInt(a.Request, 10)
			if used[uid] {
				uid += "-" + a.Start
			}
			used[uid] = true
			events = append(events, event{uid + "@serenehr", title, a.Start, a.End})
		}
	}
	slices.SortStableFunc(events, func(a, b event) int { return cmp.Compare(a.Start, b.Start) })
	var out bytes.Buffer
	if err := writeCalendar(&out, mail.Translate(language, "away.title"), s.Company.Time(), events); err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), "UPDATE away_feeds SET last_used_at = now() WHERE secret_hash = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')", hash); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(out.Bytes())
	return nil
}
