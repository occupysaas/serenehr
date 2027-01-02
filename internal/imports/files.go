package imports

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/files"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/retention/guard"
)

// Files of an account are copied one by one, and nothing that is here is changed. Names of files are
// never in an error, because they can say why somebody was ill.

// mayFiles is for administrators, because names and categories can be medical before anybody here
// has said so.
func mayFiles(v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can import files.")
	}
	return nil
}

func readFiles[T any](w http.ResponseWriter, r *http.Request, v *access.Viewer, site func(*T) *string) (*T, error) {
	if err := mayFiles(v); err != nil {
		return nil, err
	}
	in, err := httpapi.ReadKnownUpTo[T](w, r, mostBytes)
	if err != nil {
		return nil, err
	}
	name, ok := bamboohr.Site(*site(&in))
	if !ok {
		return nil, httpapi.Invalid(map[string]string{"site": "It must be the name of an account, or its address."})
	}
	*site(&in) = name
	return &in, nil
}

// medicalOnes is the end of what is noted for a category with medical files. If ours isn't medical
// anymore, somebody has to say again where its files go.
const medicalOnes = "/medical"

// fileCategories are ours by BambooHR's ids, if files can go there.
func fileCategories(ctx context.Context, db querier, known *ids) (map[string]string, error) {
	rows, err := db.Query(ctx, "SELECT id::text, is_medical FROM employee_file_categories WHERE NOT archived")
	if err != nil {
		return nil, err
	}
	medical := map[string]bool{}
	var id string
	var is bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &is}, func() error {
		medical[id] = is
		return nil
	}); err != nil {
		return nil, err
	}
	all := map[string]string{}
	for what, n := range known.all {
		ours, needs := strings.CutSuffix(n.ours, medicalOnes)
		if is, there := medical[ours]; what.kind == "fileCategory" && there && (is || !needs) {
			all[what.source] = ours
		}
	}
	return all, nil
}

// overviewFiles compares the lists with what was copied before.
func (s *Service) overviewFiles(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	type body struct {
		Site  string `json:"site"`
		Files []struct {
			ID       string `json:"id"`
			Size     int64  `json:"size"`
			Category string `json:"category"`
			// Person says whose it is, so that what was deleted here is left out.
			Person string `json:"person"`
		} `json:"files"`
	}
	in, err := readFiles(w, r, v, func(b *body) *string { return &b.Site })
	if err != nil {
		return err
	}
	ctx := r.Context()
	known, err := loadIDs(ctx, s.DB, in.Site)
	if err != nil {
		return err
	}
	here, err := loadThem(ctx, s.DB, v, known)
	if err != nil {
		return err
	}
	answer := struct {
		// Here and Deleted are how many were copied before, and are still here or not.
		Here    int `json:"here"`
		Deleted int `json:"deleted"`
		// Erased are how many belong to records that were deleted with all of their kind.
		Erased int `json:"erased"`
		// Known are all of these, and Changed are those with another size now.
		Known      []string          `json:"known"`
		Changed    []string          `json:"changed"`
		Categories map[string]string `json:"categories"`
		// People are the names of those who are here.
		People map[string]string `json:"people"`
	}{Known: []string{}, Changed: []string{}, People: map[string]string{}}
	if answer.Categories, err = fileCategories(ctx, s.DB, known); err != nil {
		return err
	}
	erased, err := loadErased(ctx, s.DB, in.Site)
	if err != nil {
		return err
	}
	for source, id := range here.ids {
		answer.People[source] = here.names[id]
	}
	type copied struct {
		size int64
		here bool
	}
	was := map[string]copied{}
	rows, err := s.DB.Query(ctx, "SELECT f.source, f.size, f.file_id IS NOT NULL FROM imported_files f LEFT JOIN erased x ON x.id = f.erased_id WHERE f.site = $1 AND x.allowed_at IS NULL", in.Site)
	if err != nil {
		return err
	}
	var source string
	var one copied
	if _, err := pgx.ForEachRow(rows, []any{&source, &one.size, &one.here}, func() error {
		was[source] = one
		return nil
	}); err != nil {
		return err
	}
	for _, f := range in.Files {
		if c := answer.Categories[f.Category]; erased.whole(f.Person) || c != "" && erased.kinds(f.Person)[guard.File+":"+c] {
			answer.Erased++
			answer.Known = append(answer.Known, f.ID)
			continue
		}
		one, had := was[f.ID]
		if !had {
			continue
		}
		answer.Known = append(answer.Known, f.ID)
		if one.here {
			answer.Here++
		} else {
			answer.Deleted++
		}
		if one.size != f.Size {
			answer.Changed = append(answer.Changed, f.ID)
		}
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// matchFiles notes where the files of each category go, and adds new ones.
func (s *Service) matchFiles(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	type body struct {
		Site       string `json:"site"`
		Categories map[string]struct {
			To      string `json:"to"`
			Name    string `json:"name"`
			Medical *bool  `json:"medical"`
		} `json:"categories"`
	}
	in, err := readFiles(w, r, v, func(b *body) *string { return &b.Site })
	if err != nil {
		return err
	}
	wrong := func(text string) error { return httpapi.Invalid(map[string]string{"categories": text}) }
	ctx := r.Context()
	var became map[string]string
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var free bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext('serenehr.import'))").Scan(&free); err != nil {
			return err
		}
		if !free {
			return httpapi.Fail(http.StatusConflict, "Another import is running.")
		}
		known, err := loadIDs(ctx, tx, in.Site)
		if err != nil {
			return err
		}
		if became, err = fileCategories(ctx, tx, known); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT id::text, name, is_medical, archived FROM employee_file_categories FOR SHARE")
		if err != nil {
			return err
		}
		type category struct {
			ID, Name          string
			Medical, Archived bool
		}
		ours, err := pgx.CollectRows(rows, pgx.RowToStructByPos[category])
		if err != nil {
			return err
		}
		sources := []string{}
		for source := range in.Categories {
			sources = append(sources, source)
		}
		slices.Sort(sources)
		for _, source := range sources {
			c := in.Categories[source]
			if !digits(source) {
				return wrong("One has no id of BambooHR's.")
			}
			if c.Medical == nil {
				return wrong("For each it must be said whether it has medical files.")
			}
			to := c.To
			// It isn't asked about again. Another answer meanwhile must not get lost: files could go
			// where more people see them than this one thinks.
			if had := became[source]; had != "" {
				_, medical := strings.CutSuffix(known.find("fileCategory", source), medicalOnes)
				if medical != *c.Medical || to != makeNew && to != had {
					return &httpapi.Error{Status: http.StatusConflict, Message: "Somebody else has said where the files of a category go, and not the same.", Fields: map[string]string{"reason": "answered"}}
				}
				continue
			}
			if to == makeNew {
				name := unused(labelled(c.Name, "BambooHR "+source), func(name string) bool {
					return slices.ContainsFunc(ours, func(o category) bool { return strings.EqualFold(o.Name, name) })
				})
				id, err := s.Files.AddCategory(ctx, tx, name, *c.Medical)
				if err != nil {
					return err
				}
				to = itoa(id)
				ours = append(ours, category{to, name, *c.Medical, false})
			}
			at := slices.IndexFunc(ours, func(o category) bool { return o.ID == to && !o.Archived })
			if at < 0 {
				return wrong("Each needs a category of SereneHR that isn't archived.")
			}
			if *c.Medical && !ours[at].Medical {
				return wrong("Medical files can only go to a medical category.")
			}
			became[source] = to
			if *c.Medical {
				to += medicalOnes
			}
			known.note("fileCategory", source, to, 0)
		}
		return known.save(ctx, tx)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"categories": became})
	return nil
}

func unable(reason, message string) error {
	return &httpapi.Error{Status: http.StatusUnprocessableEntity, Message: message, Fields: map[string]string{"reason": reason}}
}

// goes finds out where a file goes. In a transaction that category then stays as it is.
func goes(ctx context.Context, db querier, site, person, category string) (employee, ours int64, err error) {
	err = db.QueryRow(ctx, "SELECT employee_id FROM imported_ids WHERE site = $1 AND kind = 'person' AND source = $2", site, person).Scan(&employee)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, unable("person", "This person isn't here.")
	}
	if err != nil {
		return 0, 0, err
	}
	err = db.QueryRow(ctx, `SELECT c.id FROM imported_ids i JOIN employee_file_categories c ON c.id::text = split_part(i.ours, '/', 1)
		WHERE i.site = $1 AND i.kind = 'fileCategory' AND i.source = $2 AND NOT c.archived AND (c.is_medical OR i.ours NOT LIKE '%`+medicalOnes+`')
		FOR SHARE OF c`, site, category).Scan(&ours)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, unable("category", "Nobody has said where the files of this category go.")
	}
	if err != nil {
		return 0, 0, err
	}
	// Whoever deletes something about this person waits now, or is done.
	if _, err := db.Exec(ctx, "SELECT FROM employees WHERE id = $1 FOR SHARE", employee); err != nil {
		return 0, 0, err
	}
	var gone bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT "+stillErased+" AND s.source = $2 AND (x.whole OR $3 = ANY (x.kinds)))", site, person, guard.FileKind(ours)).Scan(&gone); err != nil {
		return 0, 0, err
	}
	if gone {
		return 0, 0, unable("erased", "Files of this category were deleted here about this person.")
	}
	return employee, ours, nil
}

// copyFile brings one file, if it didn't come before.
func (s *Service) copyFile(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	type body struct {
		Site   string `json:"site"`
		Key    string `json:"key"`
		Person string `json:"person"`
		File   struct {
			bamboohr.File
			Category string `json:"category"`
		} `json:"file"`
	}
	in, err := readFiles(w, r, v, func(b *body) *string { return &b.Site })
	if err != nil {
		return err
	}
	f := &in.File
	wrong := map[string]string{}
	if in.Key = strings.TrimSpace(in.Key); !bamboohr.IsKey(in.Key) {
		wrong["key"] = "It isn't an API key."
	}
	if !digits(in.Person) {
		wrong["person"] = "It must be BambooHR's id."
	}
	if _, err := time.Parse(time.RFC3339, f.Created); !digits(f.ID) || !digits(f.Category) || f.Size < 0 || f.Created != "" && err != nil {
		wrong["file"] = "It must be one from the list."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	ctx := r.Context()
	if _, _, err := goes(ctx, s.DB, in.Site, in.Person, f.Category); err != nil {
		return err
	}
	switch {
	case f.Size == 0:
		return unable("empty", "The file is empty.")
	case f.Size > files.MaxFileSize:
		return unable("tooLarge", "The file is too large.")
	}
	answer := func(copied bool) error {
		httpapi.JSON(w, http.StatusOK, map[string]bool{"copied": copied})
		return nil
	}
	var had bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM imported_files f LEFT JOIN erased x ON x.id = f.erased_id WHERE f.site = $1 AND f.source = $2 AND x.allowed_at IS NULL)", in.Site, f.ID).Scan(&had); err != nil {
		return err
	}
	if had {
		return answer(false)
	}
	release, err := s.Files.Transfer(w, r, v)
	if full := (*httpapi.Error)(nil); errors.As(err, &full) && full.Status == http.StatusServiceUnavailable {
		return errBusy
	}
	if err != nil {
		return err
	}
	defer release()
	data, err := s.BambooHR.File(ctx, in.Site, in.Key, in.Person, f.ID, files.MaxFileSize)
	if err != nil {
		return err
	}
	if int64(len(data)) != f.Size {
		return unable("otherSize", "The file has another size than the list says.")
	}
	copied := false
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// The account can't get another name meanwhile.
		var free bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock_shared(hashtext('serenehr.import'))").Scan(&free); err != nil {
			return err
		}
		if !free {
			return errBusy
		}
		employee, category, err := goes(ctx, tx, in.Site, in.Person, f.Category)
		if err != nil {
			return err
		}
		// What was deleted here with all of its kind, and may come again.
		if _, err := tx.Exec(ctx, "DELETE FROM imported_files f USING erased x WHERE x.id = f.erased_id AND x.allowed_at IS NOT NULL AND f.site = $1 AND f.source = $2", in.Site, f.ID); err != nil {
			return err
		}
		// Whoever comes second waits here for the first, and then there is nothing to do.
		noted, err := tx.Exec(ctx, "INSERT INTO imported_files (site, source, size) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", in.Site, f.ID, f.Size)
		if err != nil || noted.RowsAffected() == 0 {
			return err
		}
		id, err := s.Files.Bring(ctx, tx, v, files.Brought{Employee: employee, Category: category, Name: files.CleanFileName(f.Name), OriginalName: files.CleanFileName(f.OriginalName), Created: f.Created, Share: f.Shared, Data: data})
		if err != nil {
			return err
		}
		copied = true
		_, err = tx.Exec(ctx, "UPDATE imported_files SET file_id = $3 WHERE site = $1 AND source = $2", in.Site, f.ID, id)
		return err
	}); err != nil {
		return err
	}
	return answer(copied)
}

// errBusy is about our own server, and the page waits as for BambooHR.
var errBusy = &httpapi.Error{Status: http.StatusServiceUnavailable, Message: "Something else is being stored right now. Try again shortly.", Fields: map[string]string{"reason": "busy", "wait": strconv.Itoa(5)}}

// doneFiles adds a run to the list of imports.
func (s *Service) doneFiles(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	type body struct {
		Site    string `json:"site"`
		Copied  int    `json:"copied"`
		LeftOut int    `json:"leftOut"`
	}
	in, err := readFiles(w, r, v, func(b *body) *string { return &b.Site })
	if err != nil {
		return err
	}
	const most = 10_000_000
	if in.Copied < 0 || in.Copied > most || in.LeftOut < 0 || in.LeftOut > most {
		return httpapi.Invalid(map[string]string{"copied": "It must be a number of files."})
	}
	if _, err := s.DB.Exec(r.Context(), "INSERT INTO imports (user_id, added, changed, same, left_out, columns, source) VALUES ($1, $2, 0, 0, $3, '{}', 'files')", v.User.ID, in.Copied, in.LeftOut); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
