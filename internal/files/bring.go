package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Brought is a file to store.
type Brought struct {
	Employee, Category int64
	// Name and OriginalName come from CleanFileName.
	Name, OriginalName string
	// Created is a time as in RFC 3339, or empty for now.
	Created string
	Share   bool
	Data    []byte
}

// Transfer reserves one of the places for files that are in memory as a whole. Call release when
// the bytes are stored.
func (s *Service) Transfer(w http.ResponseWriter, r *http.Request, v *access.Viewer) (release func(), err error) {
	return s.acquireTransfer(w, r, v.User.ID)
}

// Bring stores a file, if v may add it to its category.
func (s *Service) Bring(ctx context.Context, tx pgx.Tx, v *access.Viewer, f Brought) (id int64, err error) {
	var isMedical, archived bool
	err = tx.QueryRow(ctx, "SELECT is_medical, archived FROM employee_file_categories WHERE id = $1 FOR SHARE", f.Category).Scan(&isMedical, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, httpapi.Invalid(map[string]string{"category": "There is no file category with this id."})
	}
	if err != nil {
		return 0, err
	}
	level := v.FileCategory(f.Employee, f.Category, isMedical)
	if level < access.Edit {
		if isMedical && level == access.None {
			return 0, httpapi.Invalid(map[string]string{"category": "There is no file category with this id."})
		}
		return 0, httpapi.Fail(http.StatusForbidden, "You don't have permission to add files to this category.")
	}
	if archived {
		return 0, httpapi.Invalid(map[string]string{"category": "Files can't be added to an archived category."})
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO employee_files (employee_id, category_id, name, original_name, size_bytes, share_with_employee, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, least(coalesce(nullif($8, '')::timestamptz, now()), now()))
		RETURNING id`,
		f.Employee, f.Category, f.Name, f.OriginalName, len(f.Data), f.Share, v.User.ID, f.Created).Scan(&id); err != nil {
		return 0, err
	}
	sum := sha256.Sum256(f.Data)
	_, err = tx.Exec(ctx, "INSERT INTO employee_file_blobs (file_id, data, sha256) VALUES ($1, $2, $3)", id, f.Data, hex.EncodeToString(sum[:]))
	return id, err
}

// AddCategory adds one. The name has to be free.
func (s *Service) AddCategory(ctx context.Context, tx pgx.Tx, name string, medical bool) (id int64, err error) {
	slug, err := uniqueSlug(ctx, tx, slugify(name))
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO employee_file_categories (slug, name, is_medical, position)
		VALUES ($1, $2, $3, coalesce((SELECT max(position) + 10 FROM employee_file_categories), 10)) RETURNING id`, slug, name, medical).Scan(&id)
	return id, categoryNameError(err)
}
