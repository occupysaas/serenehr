package customfields

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Option is a choice of a new list.
type Option struct {
	Name     string
	Archived bool
}

// NewColumn is a column of a new table.
type NewColumn struct {
	Label, Type string
	Options     []Option
}

// Made is a new field or column. Only a column has an Alias.
type Made struct {
	ID          int
	Name, Alias string
}

// MadeTable is a new table.
type MadeTable struct {
	ID      int
	Name    string
	Columns []Made
}

func names(options []Option) (all []string) {
	for _, o := range options {
		all = append(all, o.Name)
	}
	return all
}

// archive puts away the choices that were archived where they come from. If a name is there
// twice, the first one counts.
func archive(ctx context.Context, tx pgx.Tx, list string, options []Option) error {
	seen, away := []string{}, []string{}
	for _, o := range options {
		name := strings.ToLower(strings.TrimSpace(o.Name))
		if o.Archived && !slices.Contains(seen, name) {
			away = append(away, name)
		}
		seen = append(seen, name)
	}
	if len(away) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE list_options SET archived = true, archived_at = now() WHERE list = $1 AND lower(name) = ANY($2)", list, away)
	return err
}

// CreateField makes a custom field in the caller's transaction. It is sensitive, and nobody gets
// access to it besides who has access to everything. The caller has asked who may do this.
func (s *Service) CreateField(ctx context.Context, tx pgx.Tx, label, fieldType string, options []Option) (Made, error) {
	label, problem := cleanLabel(label)
	kind, ok := normalizeType(fieldType, false)
	if problem != "" || !ok {
		return Made{}, httpapi.Fail(http.StatusBadRequest, "This field can't be made.")
	}
	f, _, err := insertField(ctx, tx, label, kind, "custom", 1, 1, false, true, names(options))
	if err != nil {
		return Made{}, err
	}
	return Made{ID: f.ID, Name: f.Name}, archive(ctx, tx, f.Name, options)
}

// CreateTable makes a custom table, as CreateField does. kind is history or grid.
func (s *Service) CreateTable(ctx context.Context, tx pgx.Tx, label, kind string, columns []NewColumn) (MadeTable, error) {
	label, problem := cleanLabel(label)
	if problem != "" || kind != fields.HistoryTable && kind != fields.GridTable {
		return MadeTable{}, httpapi.Fail(http.StatusBadRequest, "This table can't be made.")
	}
	var specs []tableColumnSpec
	for _, c := range columns {
		specs = append(specs, tableColumnSpec{Name: c.Label, Type: c.Type, Values: names(c.Options)})
	}
	t, made, err := s.insertTable(ctx, tx, label, kind, 1, "asc", true, specs, true)
	if err != nil {
		return MadeTable{}, err
	}
	all := MadeTable{ID: t.ID, Name: t.Name}
	for i, c := range made {
		all.Columns = append(all.Columns, Made{c.ID, c.Name, c.Alias})
		if err := archive(ctx, tx, c.Name, columns[i].Options); err != nil {
			return all, err
		}
	}
	return all, nil
}

// CreateColumn adds a column to a custom table, as CreateField does.
func (s *Service) CreateColumn(ctx context.Context, tx pgx.Tx, table int, c NewColumn) (Made, error) {
	if err := lockNames(ctx, tx); err != nil {
		return Made{}, err
	}
	var position int
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(position), 0) + 1 FROM custom_table_fields WHERE table_id = $1", table).Scan(&position); err != nil {
		return Made{}, err
	}
	made, _, err := s.insertTableColumn(ctx, tx, table, tableColumnSpec{Name: c.Label, Type: c.Type, Values: names(c.Options)}, position, true)
	if err != nil {
		return Made{}, err
	}
	return Made{made.ID, made.Name, made.Alias}, archive(ctx, tx, made.Name, c.Options)
}
