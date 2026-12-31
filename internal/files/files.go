// Package files stores employee files in categories, with medical categories isolated
// from wildcard '*' HR access and raw bytes kept in PostgreSQL alongside employee records.
package files

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	// MaxFileSize is the maximum byte length of a single uploaded employee file (25 MiB).
	MaxFileSize int64 = 25 << 20
	// multipartOverhead allows space for form fields and boundaries around the file payload.
	multipartOverhead int64 = 64 << 10
	// defaultMaxTransfers caps concurrent uploads, which are in memory as a whole until they are
	// stored. Downloads are sent in pieces and need no slot.
	defaultMaxTransfers = 4
	// defaultMaxPerUser caps concurrent uploads per account so one user can't starve others.
	defaultMaxPerUser = 2
	// defaultTransferWait is how long a request waits for a transfer slot before returning 503.
	defaultTransferWait = 2 * time.Second
	// transferRetryAfterSeconds is sent in Retry-After when all transfer slots are busy.
	transferRetryAfterSeconds = "5"
	// uploadTime is how long an upload may take to arrive, because it keeps a slot meanwhile.
	uploadTime = 5 * time.Minute
	// pieceSize is how much of a file a download has in memory at a time.
	pieceSize = 1 << 20
	// maxSlugRetries retries unique slug generation if two requests race on similar names.
	maxSlugRetries = 5
)

type transferLimiter struct {
	mu         sync.Mutex
	maxTotal   int
	maxPerUser int
	total      int
	perUser    map[string]int
	changed    chan struct{}
}

func newTransferLimiter(maxTotal, maxPerUser int) *transferLimiter {
	if maxTotal <= 0 {
		maxTotal = defaultMaxTransfers
	}
	if maxPerUser <= 0 {
		maxPerUser = defaultMaxPerUser
	}
	return &transferLimiter{
		maxTotal:   maxTotal,
		maxPerUser: maxPerUser,
		perUser:    map[string]int{},
		changed:    make(chan struct{}),
	}
}

// acquire reserves one global and per-account transfer slot, waiting up to wait for one to
// free up. The returned release function MUST be called once when the transfer's memory is
// no longer needed (after the database INSERT finishes).
func (l *transferLimiter) acquire(ctx context.Context, userID string, wait time.Duration) (func(), bool, error) {
	tryTake := func() (func(), chan struct{}) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.total < l.maxTotal && l.perUser[userID] < l.maxPerUser {
			l.total++
			l.perUser[userID]++
			var once sync.Once
			return func() {
				once.Do(func() {
					l.mu.Lock()
					l.total--
					l.perUser[userID]--
					if l.perUser[userID] <= 0 {
						delete(l.perUser, userID)
					}
					close(l.changed)
					l.changed = make(chan struct{})
					l.mu.Unlock()
				})
			}, nil
		}
		return nil, l.changed
	}

	if release, ch := tryTake(); release != nil {
		return release, true, nil
	} else if wait <= 0 {
		return nil, false, nil
	} else {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		for {
			select {
			case <-ch:
				var next chan struct{}
				if release, next = tryTake(); release != nil {
					return release, true, nil
				}
				ch = next
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-timer.C:
				return nil, false, nil
			}
		}
	}
}

// Service answers the operations on employee files and categories.
type Service struct {
	DB *pgxpool.Pool
	// MaxBytes overrides MaxFileSize in tests when positive.
	MaxBytes int64
	// MaxTransfers overrides defaultMaxTransfers in tests when positive.
	MaxTransfers int
	// MaxTransfersPerUser overrides defaultMaxPerUser in tests when positive.
	MaxTransfersPerUser int
	// TransferWait overrides defaultTransferWait in tests when non-nil (including 0 for instant 503).
	TransferWait *time.Duration

	limiterOnce sync.Once
	limiter     *transferLimiter
}

func (s *Service) maxBytes() int64 {
	if s.MaxBytes > 0 {
		return s.MaxBytes
	}
	return MaxFileSize
}

func (s *Service) transferWait() time.Duration {
	if s.TransferWait != nil {
		return *s.TransferWait
	}
	return defaultTransferWait
}

func (s *Service) transfers() *transferLimiter {
	s.limiterOnce.Do(func() {
		s.limiter = newTransferLimiter(s.MaxTransfers, s.MaxTransfersPerUser)
	})
	return s.limiter
}

func (s *Service) acquireTransfer(w http.ResponseWriter, r *http.Request, userID string) (func(), error) {
	release, ok, err := s.transfers().acquire(r.Context(), userID, s.transferWait())
	if err != nil {
		return nil, err
	}
	if !ok {
		w.Header().Set("Retry-After", transferRetryAfterSeconds)
		return nil, httpapi.Fail(http.StatusServiceUnavailable, "Too many files are being uploaded right now. Try again shortly.")
	}
	return release, nil
}

// Routes adds the BambooHR-compatible and SereneHR-native operations.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	// BambooHR-compatible operations (from BambooHR/bhr-api-python fc42f13).
	mux.HandleFunc("POST /api/v1/employees/files/categories", as(s.compatCreateCategories))
	mux.HandleFunc("GET /api/v1/employees/{id}/files/view", as(s.compatList))
	mux.HandleFunc("POST /api/v1/employees/{id}/files", as(s.compatUpload))
	mux.HandleFunc("GET /api/v1/employees/{id}/files/{fileId}", as(s.download))
	mux.HandleFunc("POST /api/v1/employees/{id}/files/{fileId}", as(s.compatUpdate))
	mux.HandleFunc("DELETE /api/v1/employees/{id}/files/{fileId}", as(s.compatDelete))

	// SereneHR's own operations for the web interface and category administration.
	mux.HandleFunc("GET "+auth.Path+"/file-categories", as(s.listCategories))
	mux.HandleFunc("POST "+auth.Path+"/file-categories", as(s.createCategory))
	mux.HandleFunc("PUT "+auth.Path+"/file-categories/{id}", as(s.updateCategory))
	mux.HandleFunc("GET "+auth.Path+"/employees/{id}/files", as(s.listOwn))
	mux.HandleFunc("POST "+auth.Path+"/employees/{id}/files", as(s.uploadOwn))
	mux.HandleFunc("PATCH "+auth.Path+"/employees/{id}/files/{fileId}", as(s.updateOwn))
	mux.HandleFunc("DELETE "+auth.Path+"/employees/{id}/files/{fileId}", as(s.deleteOwn))
}

type category struct {
	ID        int64
	Slug      string
	Name      string
	IsMedical bool
	Archived  bool
	Position  int
	FileCount int
}

type fileRow struct {
	ID                int64
	EmployeeID        int64
	CategoryID        int64
	CategoryName      string
	CategoryIsMedical bool
	Name              string
	OriginalName      string
	SizeBytes         int64
	ShareWithEmployee bool
	CreatedByName     string
	CreatedAt         time.Time
}

// canSeeShared reports whether v is the active employee viewing their own record.
// Active includes pre-start hires (for offer letters), while ended employment (!v.Active())
// blocks access to files shared with the employee.
func canSeeShared(v *access.Viewer, employeeID int64) bool {
	return v.Employee != 0 && employeeID == v.Employee && v.Active()
}

// canSeeFile reports whether v can see one file on employeeID's record.
func canSeeFile(v *access.Viewer, employeeID, catID int64, isMedical, shared bool) bool {
	return v.FileCategory(employeeID, catID, isMedical) >= access.View || (shared && canSeeShared(v, employeeID))
}

func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "category"
	}
	runes := []rune(s)
	if len(runes) > 64 {
		s = strings.TrimRight(string(runes[:64]), "-")
		if s == "" {
			return "category"
		}
	}
	return s
}

func isSlugConflict(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "employee_file_categories_slug_key"
}

func uniqueSlug(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, base string) (string, error) {
	cand := base
	for i := 2; i < 1000; i++ {
		var exists bool
		if err := q.QueryRow(ctx, "SELECT EXISTS (SELECT FROM employee_file_categories WHERE lower(slug) = lower($1))", cand).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return cand, nil
		}
		cand = base + "-" + strconv.Itoa(i)
	}
	return base + "-" + strconv.FormatInt(time.Now().UnixNano(), 10), nil
}

func categoryNameError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "employee_file_categories_name_key" {
		return httpapi.Invalid(map[string]string{"name": "Another category has this name."})
	}
	return err
}

// ── Category administration ──────────────────────────────────────────────────

func (s *Service) listCategories(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	rows, err := s.DB.Query(r.Context(), `
		SELECT c.id, c.slug, c.name, c.is_medical, c.archived, c.position,
			(SELECT count(*) FROM employee_files f WHERE f.category_id = c.id)
		FROM employee_file_categories c
		ORDER BY c.position, c.id`)
	if err != nil {
		return err
	}
	type outCat struct {
		ID        string `json:"id"`
		Slug      string `json:"slug"`
		Name      string `json:"name"`
		IsMedical bool   `json:"isMedical"`
		Archived  bool   `json:"archived"`
		FileCount int    `json:"fileCount"`
	}
	list := []outCat{}
	var c category
	if _, err := pgx.ForEachRow(rows, []any{&c.ID, &c.Slug, &c.Name, &c.IsMedical, &c.Archived, &c.Position, &c.FileCount}, func() error {
		// Medical categories stay invisible unless the viewer is an administrator or has
		// an explicit grant naming this medical category.
		if c.IsMedical && !v.HasExplicitFileCategory(c.ID) {
			return nil
		}
		count := 0
		if v.User.Administrator {
			count = c.FileCount
		}
		list = append(list, outCat{
			ID:        strconv.FormatInt(c.ID, 10),
			Slug:      c.Slug,
			Name:      c.Name,
			IsMedical: c.IsMedical,
			Archived:  c.Archived,
			FileCount: count,
		})
		return nil
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"categories": list,
		"canManage":  v.User.Administrator || v.May(access.ManageFiles),
		"canMedical": v.User.Administrator,
	})
	return nil
}

func (s *Service) createCategory(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator && !v.May(access.ManageFiles) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to manage file categories.")
	}
	body, err := httpapi.ReadKnown[struct {
		Name      string `json:"name"`
		IsMedical bool   `json:"isMedical"`
	}](w, r)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 100 {
		return httpapi.Invalid(map[string]string{"name": "It must be a name of at most 100 characters."})
	}
	if body.IsMedical && !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can create medical categories.")
	}
	var (
		id   int64
		slug string
	)
	base := slugify(name)
	for attempt := 0; attempt < maxSlugRetries; attempt++ {
		slug, err = uniqueSlug(r.Context(), s.DB, base)
		if err != nil {
			return err
		}
		err = s.DB.QueryRow(r.Context(), `
			INSERT INTO employee_file_categories (slug, name, is_medical, position)
			VALUES ($1, $2, $3, coalesce((SELECT max(position) + 10 FROM employee_file_categories), 10))
			RETURNING id`, slug, name, body.IsMedical).Scan(&id)
		if err == nil || !isSlugConflict(err) {
			break
		}
	}
	if err != nil {
		return categoryNameError(err)
	}
	httpapi.JSON(w, http.StatusCreated, map[string]any{
		"id":        strconv.FormatInt(id, 10),
		"slug":      slug,
		"name":      name,
		"isMedical": body.IsMedical,
		"archived":  false,
	})
	return nil
}

func (s *Service) updateCategory(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator && !v.May(access.ManageFiles) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to manage file categories.")
	}
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no file category with this id.")
	}
	body, err := httpapi.ReadKnown[struct {
		Name      string `json:"name"`
		IsMedical *bool  `json:"isMedical"`
		Archived  bool   `json:"archived"`
	}](w, r)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 100 {
		return httpapi.Invalid(map[string]string{"name": "It must be a name of at most 100 characters."})
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var wasMedical bool
		err := tx.QueryRow(r.Context(), "SELECT is_medical FROM employee_file_categories WHERE id = $1 FOR UPDATE", id).Scan(&wasMedical)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no file category with this id.")
		}
		if err != nil {
			return err
		}
		newMedical := wasMedical
		if body.IsMedical != nil {
			newMedical = *body.IsMedical
		}
		if wasMedical && !v.User.Administrator {
			if !v.HasExplicitFileCategory(id) {
				return httpapi.Fail(http.StatusNotFound, "There is no file category with this id.")
			}
			return httpapi.Fail(http.StatusForbidden, "Only administrators can change medical categories.")
		}
		if newMedical && !v.User.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can change medical categories.")
		}
		// Medical protection cannot be turned off while the category still holds files.
		if wasMedical && !newMedical {
			var hasFiles bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM employee_files WHERE category_id = $1)", id).Scan(&hasFiles); err != nil {
				return err
			}
			if hasFiles {
				return httpapi.Fail(http.StatusConflict, "Can't turn off medical protection while the category has files.")
			}
		}
		_, err = tx.Exec(r.Context(), "UPDATE employee_file_categories SET name = $2, was_medical = was_medical OR is_medical, is_medical = $3, archived = $4 WHERE id = $1", id, name, newMedical, body.Archived)
		return err
	})
	if err != nil {
		return categoryNameError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// compatCreateCategories implements POST /api/v1/employees/files/categories.
// Categories created through BambooHR's API are always ordinary (is_medical = false).
func (s *Service) compatCreateCategories(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator && !v.May(access.ManageFiles) {
		return httpapi.Fail(http.StatusForbidden, "You don't have permission to manage file categories.")
	}
	names, err := httpapi.Read[[]string](w, r)
	if err != nil {
		return err
	}
	if len(names) == 0 || len(names) > 100 {
		return httpapi.Invalid(map[string]string{"categories": "Give between 1 and 100 category names."})
	}
	cleaned := make([]string, 0, len(names))
	for _, raw := range names {
		n := strings.TrimSpace(raw)
		if n == "" || len([]rune(n)) > 100 {
			return httpapi.Invalid(map[string]string{"name": "Each category name must be 1 to 100 characters."})
		}
		cleaned = append(cleaned, n)
	}
	for attempt := 0; attempt < maxSlugRetries; attempt++ {
		err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
			for _, n := range cleaned {
				slug, err := uniqueSlug(r.Context(), tx, slugify(n))
				if err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO employee_file_categories (slug, name, is_medical, position)
					VALUES ($1, $2, false, coalesce((SELECT max(position) + 10 FROM employee_file_categories), 10))`,
					slug, n); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil || !isSlugConflict(err) {
			break
		}
	}
	if err != nil {
		return categoryNameError(err)
	}
	httpapi.Nothing(w, http.StatusCreated)
	return nil
}

// ── Listing files ────────────────────────────────────────────────────────────

type visibleCategory struct {
	category
	Level access.Level
	Files []fileRow
}

func (s *Service) visibleFiles(ctx context.Context, v *access.Viewer, empID int64) ([]visibleCategory, error) {
	catRows, err := s.DB.Query(ctx, `
		SELECT id, slug, name, is_medical, archived, position
		FROM employee_file_categories
		ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	cats := []category{}
	var c category
	if _, err := pgx.ForEachRow(catRows, []any{&c.ID, &c.Slug, &c.Name, &c.IsMedical, &c.Archived, &c.Position}, func() error {
		cats = append(cats, c)
		return nil
	}); err != nil {
		return nil, err
	}

	fileRows, err := s.DB.Query(ctx, `
		SELECT f.id, f.employee_id, f.category_id, c.name, c.is_medical,
			f.name, f.original_name, f.size_bytes, f.share_with_employee,
			coalesce(u.name, ''), f.created_at
		FROM employee_files f
		JOIN employee_file_categories c ON c.id = f.category_id
		LEFT JOIN users u ON u.id = f.created_by
		WHERE f.employee_id = $1
		ORDER BY f.created_at DESC, f.id DESC`, empID)
	if err != nil {
		return nil, err
	}
	byCat := map[int64][]fileRow{}
	var fr fileRow
	if _, err := pgx.ForEachRow(fileRows, []any{
		&fr.ID, &fr.EmployeeID, &fr.CategoryID, &fr.CategoryName, &fr.CategoryIsMedical,
		&fr.Name, &fr.OriginalName, &fr.SizeBytes, &fr.ShareWithEmployee,
		&fr.CreatedByName, &fr.CreatedAt,
	}, func() error {
		byCat[fr.CategoryID] = append(byCat[fr.CategoryID], fr)
		return nil
	}); err != nil {
		return nil, err
	}

	sharedAllowed := canSeeShared(v, empID)
	out := []visibleCategory{}
	for _, cat := range cats {
		level := v.FileCategory(empID, cat.ID, cat.IsMedical)
		if level >= access.View {
			files := byCat[cat.ID]
			// Archived categories appear only when they still hold files.
			if cat.Archived && len(files) == 0 {
				continue
			}
			out = append(out, visibleCategory{category: cat, Level: level, Files: files})
			continue
		}
		// Sharing works in EVERY category (including medical and I-9), for active self only.
		// Categories without a role grant appear only if at least one file is shared.
		if sharedAllowed {
			var shared []fileRow
			for _, f := range byCat[cat.ID] {
				if f.ShareWithEmployee {
					shared = append(shared, f)
				}
			}
			if len(shared) > 0 {
				out = append(out, visibleCategory{category: cat, Level: access.None, Files: shared})
			}
		}
	}
	return out, nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (s *Service) compatList(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	vis, err := s.visibleFiles(r.Context(), v, empID)
	if err != nil {
		return err
	}
	canManage := v.User.Administrator || v.May(access.ManageFiles)
	type compatFile struct {
		ID                 int64  `json:"id"`
		Name               string `json:"name"`
		OriginalFileName   string `json:"originalFileName"`
		Size               int64  `json:"size"`
		DateCreated        string `json:"dateCreated"`
		CreatedBy          string `json:"createdBy"`
		ShareWithEmployee  string `json:"shareWithEmployee"`
		CanRenameFile      string `json:"canRenameFile"`
		CanDeleteFile      string `json:"canDeleteFile"`
		CanChangeShareFlag string `json:"canChangeShareWithEmployeeFieldValue"`
	}
	type compatCategory struct {
		ID                int64        `json:"id"`
		Name              string       `json:"name"`
		CanRenameCategory string       `json:"canRenameCategory"`
		CanDeleteCategory string       `json:"canDeleteCategory"`
		CanUploadFiles    string       `json:"canUploadFiles"`
		DisplayIfEmpty    string       `json:"displayIfEmpty"`
		Files             []compatFile `json:"files"`
	}
	cats := make([]compatCategory, 0, len(vis))
	for _, vc := range vis {
		canEdit := vc.Level >= access.Edit
		canUpload := canEdit && !vc.Archived
		canRenameCat := canManage && (!vc.IsMedical || v.User.Administrator)
		files := make([]compatFile, 0, len(vc.Files))
		for _, f := range vc.Files {
			files = append(files, compatFile{
				ID:                 f.ID,
				Name:               f.Name,
				OriginalFileName:   f.OriginalName,
				Size:               f.SizeBytes,
				DateCreated:        f.CreatedAt.UTC().Format(time.RFC3339),
				CreatedBy:          f.CreatedByName,
				ShareWithEmployee:  yesNo(f.ShareWithEmployee),
				CanRenameFile:      yesNo(canEdit),
				CanDeleteFile:      yesNo(canEdit),
				CanChangeShareFlag: yesNo(canEdit),
			})
		}
		cats = append(cats, compatCategory{
			ID:                vc.ID,
			Name:              vc.Name,
			CanRenameCategory: yesNo(canRenameCat),
			CanDeleteCategory: "no",
			CanUploadFiles:    yesNo(canUpload),
			DisplayIfEmpty:    yesNo(!vc.Archived && vc.Level >= access.View),
			Files:             files,
		})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"employee":   map[string]int64{"id": empID},
		"categories": cats,
	})
	return nil
}

func (s *Service) listOwn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	vis, err := s.visibleFiles(r.Context(), v, empID)
	if err != nil {
		return err
	}
	type ownFile struct {
		ID                string `json:"id"`
		CategoryID        string `json:"categoryId"`
		Name              string `json:"name"`
		OriginalFileName  string `json:"originalFileName"`
		Size              int64  `json:"size"`
		CreatedAt         string `json:"createdAt"`
		CreatedBy         string `json:"createdBy"`
		ShareWithEmployee bool   `json:"shareWithEmployee"`
		CanEdit           bool   `json:"canEdit"`
	}
	type ownCategory struct {
		ID        string    `json:"id"`
		Slug      string    `json:"slug"`
		Name      string    `json:"name"`
		IsMedical bool      `json:"isMedical"`
		Archived  bool      `json:"archived"`
		CanUpload bool      `json:"canUpload"`
		CanEdit   bool      `json:"canEdit"`
		Files     []ownFile `json:"files"`
	}
	cats := make([]ownCategory, 0, len(vis))
	for _, vc := range vis {
		canEdit := vc.Level >= access.Edit
		files := make([]ownFile, 0, len(vc.Files))
		for _, f := range vc.Files {
			files = append(files, ownFile{
				ID:                strconv.FormatInt(f.ID, 10),
				CategoryID:        strconv.FormatInt(f.CategoryID, 10),
				Name:              f.Name,
				OriginalFileName:  f.OriginalName,
				Size:              f.SizeBytes,
				CreatedAt:         f.CreatedAt.UTC().Format(time.RFC3339),
				CreatedBy:         f.CreatedByName,
				ShareWithEmployee: f.ShareWithEmployee,
				CanEdit:           canEdit,
			})
		}
		cats = append(cats, ownCategory{
			ID:        strconv.FormatInt(vc.ID, 10),
			Slug:      vc.Slug,
			Name:      vc.Name,
			IsMedical: vc.IsMedical,
			Archived:  vc.Archived,
			CanUpload: canEdit && !vc.Archived,
			CanEdit:   canEdit,
			Files:     files,
		})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"employeeId": strconv.FormatInt(empID, 10),
		"categories": cats,
	})
	return nil
}

// ── Upload ───────────────────────────────────────────────────────────────────

type uploadPayload struct {
	categoryID   int64
	fileName     string
	originalName string
	share        bool
	size         int64
	data         []byte
}

func (s *Service) canEditAnyCategory(ctx context.Context, v *access.Viewer, empID int64) (bool, error) {
	if v.User.Administrator {
		return true, nil
	}
	rows, err := s.DB.Query(ctx, "SELECT id, is_medical FROM employee_file_categories WHERE NOT archived")
	if err != nil {
		return false, err
	}
	var (
		cid       int64
		isMedical bool
		canEdit   bool
	)
	if _, err := pgx.ForEachRow(rows, []any{&cid, &isMedical}, func() error {
		if v.FileCategory(empID, cid, isMedical) >= access.Edit {
			canEdit = true
		}
		return nil
	}); err != nil {
		return false, err
	}
	return canEdit, nil
}

func (s *Service) readUpload(w http.ResponseWriter, r *http.Request) (*uploadPayload, error) {
	limit := s.maxBytes()
	if r.ContentLength > limit+multipartOverhead {
		return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
	}

	if body, ok := r.Body.(interface{ EndBy(time.Time) }); ok {
		body.EndBy(time.Now().Add(uploadTime))
	}

	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Header.Get("Content-Type") == "" {
		// BambooHR's PHP library sends a multipart form without a Content-Type header.
		body := bufio.NewReader(r.Body)
		r.Body = struct {
			io.Reader
			io.Closer
		}{body, r.Body}
		start, err := body.Peek(2 + 70 + 2)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, errTooSlow
		}
		line, _, found := bytes.Cut(start, []byte("\r\n"))
		if boundary, dashes := bytes.CutPrefix(line, []byte("--")); found && dashes {
			kind = "multipart/form-data"
			r.Header.Set("Content-Type", mime.FormatMediaType(kind, map[string]string{"boundary": string(boundary)}))
		}
	}
	if kind != "multipart/form-data" {
		return nil, httpapi.Fail(http.StatusBadRequest, "Uploads must be multipart/form-data.")
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, httpapi.Fail(http.StatusBadRequest, "The upload request is not valid multipart/form-data.")
	}

	var (
		catRaw       string
		nameRaw      string
		shareRaw     string
		partFileName string
		fileBytes    []byte
		hasFile      bool
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return nil, errTooSlow
			}
			if r.Context().Err() != nil {
				return nil, r.Context().Err()
			}
			return nil, httpapi.Fail(http.StatusBadRequest, "The upload request could not be read.")
		}
		fieldName := part.FormName()
		if fieldName == "file" {
			hasFile = true
			partFileName = part.FileName()
			data, rerr := io.ReadAll(io.LimitReader(part, limit+1))
			_ = part.Close()
			if rerr != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(rerr, &tooLarge) {
					return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
				}
				if errors.Is(rerr, os.ErrDeadlineExceeded) {
					return nil, errTooSlow
				}
				if r.Context().Err() != nil {
					return nil, r.Context().Err()
				}
				return nil, httpapi.Fail(http.StatusBadRequest, "The upload request ended before the file was complete.")
			}
			if int64(len(data)) > limit {
				return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
			}
			fileBytes = data
			continue
		}
		valBytes, rerr := io.ReadAll(io.LimitReader(part, 4096))
		_ = part.Close()
		if rerr != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(rerr, &tooLarge) {
				return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
			}
			if errors.Is(rerr, os.ErrDeadlineExceeded) {
				return nil, errTooSlow
			}
			if r.Context().Err() != nil {
				return nil, r.Context().Err()
			}
			return nil, httpapi.Fail(http.StatusBadRequest, "The upload request ended before the form was complete.")
		}
		val := strings.TrimSpace(string(valBytes))
		switch fieldName {
		case "category", "categoryId":
			catRaw = val
		case "fileName", "name":
			nameRaw = val
		case "share", "shareWithEmployee":
			shareRaw = val
		}
	}

	wrong := map[string]string{}
	catID, ok := httpapi.ParseID(catRaw)
	if !ok {
		wrong["category"] = "Choose a file category."
	}
	if !hasFile || len(fileBytes) == 0 {
		wrong["file"] = "Choose a non-empty file to upload."
	}
	share := false
	switch strings.ToLower(shareRaw) {
	case "", "no", "false":
		share = false
	case "yes", "true":
		share = true
	default:
		wrong["share"] = "It must be yes or no."
	}
	if len(wrong) > 0 {
		return nil, httpapi.Invalid(wrong)
	}

	orig := CleanFileName(partFileName)
	display := orig
	if strings.TrimSpace(nameRaw) != "" {
		display = CleanFileName(nameRaw)
	}
	if strings.TrimSpace(partFileName) == "" {
		orig = display
	}

	return &uploadPayload{
		categoryID:   catID,
		fileName:     display,
		originalName: orig,
		share:        share,
		size:         int64(len(fileBytes)),
		data:         fileBytes,
	}, nil
}

// errTooSlow answers an upload that didn't arrive in time.
var errTooSlow = httpapi.Fail(http.StatusRequestTimeout, "The upload took too long. Try again with a faster connection or a smaller file.")

func (s *Service) saveUpload(w http.ResponseWriter, r *http.Request, v *access.Viewer) (int64, int64, *uploadPayload, error) {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return 0, 0, nil, err
	}
	// Check that the viewer may edit at least one active category BEFORE reserving a transfer slot.
	canEdit, err := s.canEditAnyCategory(r.Context(), v, empID)
	if err != nil {
		return 0, 0, nil, err
	}
	if !canEdit {
		return 0, 0, nil, httpapi.Fail(http.StatusForbidden, "You don't have permission to add files for this employee.")
	}
	if r.ContentLength > s.maxBytes()+multipartOverhead {
		return 0, 0, nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The file is too large. Files can be at most 25 MiB.")
	}

	// Hold the transfer slot across both the body read AND the database INSERT so memory
	// stays bounded until the bytes are stored and released.
	release, err := s.acquireTransfer(w, r, v.User.ID)
	if err != nil {
		return 0, 0, nil, err
	}
	defer release()

	up, err := s.readUpload(w, r)
	if err != nil {
		return 0, 0, nil, err
	}

	sum := sha256.Sum256(up.data)
	checksum := hex.EncodeToString(sum[:])

	var fileID int64
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var isMedical, archived bool
		err := tx.QueryRow(r.Context(), "SELECT is_medical, archived FROM employee_file_categories WHERE id = $1 FOR SHARE", up.categoryID).Scan(&isMedical, &archived)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Invalid(map[string]string{"category": "There is no file category with this id."})
		}
		if err != nil {
			return err
		}
		level := v.FileCategory(empID, up.categoryID, isMedical)
		if level < access.Edit {
			if isMedical && level == access.None {
				return httpapi.Invalid(map[string]string{"category": "There is no file category with this id."})
			}
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to add files to this category.")
		}
		if archived {
			return httpapi.Invalid(map[string]string{"category": "Files can't be added to an archived category."})
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO employee_files (employee_id, category_id, name, original_name, size_bytes, share_with_employee, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id`,
			empID, up.categoryID, up.fileName, up.originalName, up.size, up.share, v.User.ID).Scan(&fileID); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), "INSERT INTO employee_file_blobs (file_id, data, sha256) VALUES ($1, $2, $3)", fileID, up.data, checksum)
		return err
	})
	up.data = nil
	if err != nil {
		return 0, 0, nil, err
	}
	return empID, fileID, up, nil
}

func (s *Service) compatUpload(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	empID, fileID, _, err := s.saveUpload(w, r, v)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/api/v1/employees/"+strconv.FormatInt(empID, 10)+"/files/"+strconv.FormatInt(fileID, 10))
	httpapi.JSON(w, http.StatusCreated, map[string]any{"id": fileID})
	return nil
}

func (s *Service) uploadOwn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	_, fileID, up, err := s.saveUpload(w, r, v)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]any{
		"id":                strconv.FormatInt(fileID, 10),
		"categoryId":        strconv.FormatInt(up.categoryID, 10),
		"name":              up.fileName,
		"originalFileName":  up.originalName,
		"size":              up.size,
		"shareWithEmployee": up.share,
	})
	return nil
}

// ── Download (with view audit log & XSS hardening) ───────────────────────────

func (s *Service) download(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	fileID, ok := httpapi.ParseID(r.PathValue("fileId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}
	var (
		catID     int64
		catName   string
		isMedical bool
		name      string
		shared    bool
	)
	// Check access before reading any bytes. Any file the viewer cannot see answers 404 so
	// sequential file ids never reveal hidden files.
	err = s.DB.QueryRow(r.Context(), `
		SELECT f.category_id, c.name, c.is_medical, f.name, f.share_with_employee
		FROM employee_files f
		JOIN employee_file_categories c ON c.id = f.category_id
		WHERE f.id = $1 AND f.employee_id = $2`, fileID, empID).Scan(&catID, &catName, &isMedical, &name, &shared)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}
	if err != nil {
		return err
	}
	if !canSeeFile(v, empID, catID, isMedical, shared) {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}

	// Read the metadata again with the first piece in ONE query (single MVCC snapshot) and check
	// access again, so that a move into a medical category or an unshare after the first check
	// can't leak bytes. The bytes of a file never change, so the later pieces belong to it.
	var data []byte
	var size int64
	err = s.DB.QueryRow(r.Context(), `
		SELECT f.category_id, c.name, c.is_medical, f.name, f.share_with_employee, octet_length(b.data), substring(b.data FROM 1 FOR $3)
		FROM employee_files f
		JOIN employee_file_categories c ON c.id = f.category_id
		JOIN employee_file_blobs b ON b.file_id = f.id
		WHERE f.id = $1 AND f.employee_id = $2`, fileID, empID, pieceSize).Scan(&catID, &catName, &isMedical, &name, &shared, &size, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}
	if err != nil {
		return err
	}
	if !canSeeFile(v, empID, catID, isMedical, shared) {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}

	// Log views of another employee's file before sending bytes.
	// Record ONLY category name and file id — NEVER the file name.
	if empID != v.Employee {
		label := catName + " #" + strconv.FormatInt(fileID, 10)
		if _, err := s.DB.Exec(r.Context(),
			"INSERT INTO log (user_id, action, subject, employees, label, fields) VALUES ($1, 'view', 'employee_files', ARRAY[$2::bigint], $3, ARRAY[$4])",
			v.User.ID, empID, label, access.FileCategoryField(catID)); err != nil {
			return err
		}
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", contentDisposition(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	// No database connection is kept while a piece is on its way. If the file is deleted
	// meanwhile, the server ends the connection before the promised length, and the browser
	// reports a failed download.
	for sent := int64(0); ; {
		if _, err := w.Write(data); err != nil {
			return nil
		}
		sent += int64(len(data))
		if sent >= size {
			return nil
		}
		if err := s.DB.QueryRow(r.Context(), "SELECT substring(data FROM $2 FOR $3) FROM employee_file_blobs WHERE file_id = $1",
			fileID, sent+1, pieceSize).Scan(&data); err != nil || len(data) == 0 {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && r.Context().Err() == nil {
				slog.Error("sending a file ended early", "file", fileID, "error", err)
			}
			return nil
		}
	}
}

// ── Update (rename, move across categories, share) ───────────────────────────

type flexID struct {
	set bool
	val int64
}

func (f *flexID) UnmarshalJSON(b []byte) error {
	f.set = true
	s := strings.TrimSpace(string(b))
	if s == "null" {
		f.set = false
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		id, ok := httpapi.ParseID(str)
		if !ok {
			return errors.New("invalid category id")
		}
		f.val = id
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil || n <= 0 {
		return errors.New("invalid category id")
	}
	f.val = n
	return nil
}

func (s *Service) applyUpdate(r *http.Request, v *access.Viewer, newName *string, newCatID *int64, newShare *bool) error {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	fileID, ok := httpapi.ParseID(r.PathValue("fileId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}

	return pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var (
			srcCatID     int64
			srcIsMedical bool
			curName      string
			curShare     bool
		)
		err := tx.QueryRow(r.Context(), `
			SELECT f.category_id, c.is_medical, f.name, f.share_with_employee
			FROM employee_files f
			JOIN employee_file_categories c ON c.id = f.category_id
			WHERE f.id = $1 AND f.employee_id = $2
			FOR UPDATE OF f`, fileID, empID).Scan(&srcCatID, &srcIsMedical, &curName, &curShare)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
		}
		if err != nil {
			return err
		}
		if !canSeeFile(v, empID, srcCatID, srcIsMedical, curShare) {
			return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
		}
		if v.FileCategory(empID, srcCatID, srcIsMedical) < access.Edit {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to change this file.")
		}

		dstCatID := srcCatID
		if newCatID != nil && *newCatID != srcCatID {
			var dstIsMedical, dstArchived bool
			err := tx.QueryRow(r.Context(), "SELECT is_medical, archived FROM employee_file_categories WHERE id = $1 FOR SHARE", *newCatID).Scan(&dstIsMedical, &dstArchived)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpapi.Invalid(map[string]string{"categoryId": "There is no file category with this id."})
			}
			if err != nil {
				return err
			}
			// Moving a file requires edit access to BOTH source and destination categories.
			dstLevel := v.FileCategory(empID, *newCatID, dstIsMedical)
			if dstLevel < access.Edit {
				if dstIsMedical && dstLevel == access.None {
					return httpapi.Invalid(map[string]string{"categoryId": "There is no file category with this id."})
				}
				return httpapi.Fail(http.StatusForbidden, "You don't have permission to move files into this category.")
			}
			if dstArchived {
				return httpapi.Invalid(map[string]string{"categoryId": "Files can't be moved into an archived category."})
			}
			dstCatID = *newCatID
		}

		finalName := curName
		if newName != nil {
			if strings.TrimSpace(*newName) == "" {
				return httpapi.Invalid(map[string]string{"name": "Give the file a name."})
			}
			finalName = CleanFileName(*newName)
		}
		finalShare := curShare
		if newShare != nil {
			finalShare = *newShare
		}

		_, err = tx.Exec(r.Context(),
			"UPDATE employee_files SET name = $2, category_id = $3, share_with_employee = $4 WHERE id = $1",
			fileID, finalName, dstCatID, finalShare)
		return err
	})
}

func parseYesNoPtr(raw *string, field string) (*bool, error) {
	if raw == nil {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "yes":
		b := true
		return &b, nil
	case "no":
		b := false
		return &b, nil
	default:
		return nil, httpapi.Invalid(map[string]string{field: "It must be yes or no."})
	}
}

func (s *Service) compatUpdate(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name               *string `json:"name"`
		CategoryID         flexID  `json:"categoryId"`
		ShareWithEmployee  *string `json:"shareWithEmployee"`
		ShareWithEmployees *string `json:"shareWithEmployees"`
	}](w, r)
	if err != nil {
		return err
	}
	var catPtr *int64
	if body.CategoryID.set {
		catPtr = &body.CategoryID.val
	}
	shareRaw := body.ShareWithEmployee
	shareField := "shareWithEmployee"
	if shareRaw == nil && body.ShareWithEmployees != nil {
		shareRaw = body.ShareWithEmployees
		shareField = "shareWithEmployees"
	}
	sharePtr, err := parseYesNoPtr(shareRaw, shareField)
	if err != nil {
		return err
	}
	if err := s.applyUpdate(r, v, body.Name, catPtr, sharePtr); err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

func (s *Service) updateOwn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Name              *string `json:"name"`
		CategoryID        flexID  `json:"categoryId"`
		ShareWithEmployee *bool   `json:"shareWithEmployee"`
	}](w, r)
	if err != nil {
		return err
	}
	var catPtr *int64
	if body.CategoryID.set {
		catPtr = &body.CategoryID.val
	}
	if err := s.applyUpdate(r, v, body.Name, catPtr, body.ShareWithEmployee); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ── Delete ───────────────────────────────────────────────────────────────────

func (s *Service) removeFile(r *http.Request, v *access.Viewer) error {
	empID, err := v.Find(r.Context(), s.DB, r.PathValue("id"))
	if err != nil {
		return err
	}
	fileID, ok := httpapi.ParseID(r.PathValue("fileId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
	}
	return pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var (
			catID     int64
			isMedical bool
			shared    bool
		)
		err := tx.QueryRow(r.Context(), `
			SELECT f.category_id, c.is_medical, f.share_with_employee
			FROM employee_files f
			JOIN employee_file_categories c ON c.id = f.category_id
			WHERE f.id = $1 AND f.employee_id = $2
			FOR UPDATE OF f`, fileID, empID).Scan(&catID, &isMedical, &shared)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
		}
		if err != nil {
			return err
		}
		if !canSeeFile(v, empID, catID, isMedical, shared) {
			return httpapi.Fail(http.StatusNotFound, "There is no file with this id.")
		}
		if v.FileCategory(empID, catID, isMedical) < access.Edit {
			return httpapi.Fail(http.StatusForbidden, "You don't have permission to delete this file.")
		}
		_, err = tx.Exec(r.Context(), "DELETE FROM employee_files WHERE id = $1", fileID)
		return err
	})
}

func (s *Service) compatDelete(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := s.removeFile(r, v); err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusOK)
	return nil
}

func (s *Service) deleteOwn(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if err := s.removeFile(r, v); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
