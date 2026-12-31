package customfields

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

type tableRow struct {
	ID            int
	Name          string
	Label         string
	Kind          string
	TabID         int
	SortDirection string
	AllowEdits    bool
	Order         int
	Archived      bool
}

type tableFieldRow struct {
	ID        int
	TableID   int
	Name      string
	Alias     string
	Label     string
	Type      string
	Required  bool
	Sensitive bool
	SortField bool
	Display   bool
	Summarize string
	Order     int
	Archived  bool
}

func (s *Service) loadTableByID(ctx context.Context, db fields.DBReader, id int) (tableRow, []tableFieldRow, error) {
	var t tableRow
	err := db.QueryRow(ctx, `SELECT id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived
		FROM custom_tables WHERE id = $1 AND NOT archived`, id).Scan(
		&t.ID, &t.Name, &t.Label, &t.Kind, &t.TabID, &t.SortDirection, &t.AllowEdits, &t.Order, &t.Archived,
	)
	if err != nil {
		return t, nil, err
	}
	cols, err := s.loadTableColumns(ctx, db, id, false)
	return t, cols, err
}

func (s *Service) loadTableColumns(ctx context.Context, db fields.DBReader, tableID int, includeArchived bool) ([]tableFieldRow, error) {
	q := `SELECT id, table_id, name, alias, label, type, required, sensitive, sort_field, display, summarize, position, archived
		FROM custom_table_fields WHERE table_id = $1 AND NOT archived ORDER BY position, id`
	if includeArchived {
		q = `SELECT id, table_id, name, alias, label, type, required, sensitive, sort_field, display, summarize, position, archived
		FROM custom_table_fields WHERE table_id = $1 ORDER BY archived, position, id`
	}
	rows, err := db.Query(ctx, q, tableID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := []tableFieldRow{}
	for rows.Next() {
		var c tableFieldRow
		if err := rows.Scan(&c.ID, &c.TableID, &c.Name, &c.Alias, &c.Label, &c.Type, &c.Required, &c.Sensitive, &c.SortField, &c.Display, &c.Summarize, &c.Order, &c.Archived); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func (c tableFieldRow) viewObject(values []string) map[string]any {
	if values == nil {
		values = []string{}
	}
	return map[string]any{
		"id":           c.ID,
		"name":         c.Label,
		"alias":        c.Alias,
		"field":        c.Name,
		"type":         c.Type,
		"isEncrypted":  false,
		"isCalculated": false,
		"isRequired":   c.Required,
		"order":        c.Order,
		"summarize":    c.Summarize,
		"sortField":    c.SortField,
		"values":       values,
	}
}

func (c tableFieldRow) defObject(tableID int, values []listValueItem) map[string]any {
	tStr := strconv.Itoa(tableID)
	var vals any
	if values != nil {
		vals = values
	}
	return map[string]any{
		"id":                  strconv.Itoa(c.ID),
		"legacyId":            c.ID,
		"name":                c.Label,
		"alias":               c.Alias,
		"field":               c.Name,
		"type":                c.Type,
		"isEncrypted":         false,
		"isCalculated":        false,
		"isRequired":          c.Required,
		"order":               c.Order,
		"customTableId":       tStr,
		"customTableLegacyId": tableID,
		"sortField":           c.SortField,
		"summarize":           c.Summarize,
		"values":              vals,
		"fields":              nil,
	}
}

func (s *Service) tableDefObject(ctx context.Context, t tableRow, cols []tableFieldRow) (map[string]any, error) {
	fieldDefs := make([]map[string]any, 0, len(cols))
	for _, c := range cols {
		var vals []listValueItem
		if c.Type == fields.List || c.Type == fields.MultiList {
			var err error
			if vals, err = s.loadOptionsForField(ctx, s.DB, c.Name, false, c.ID); err != nil {
				return nil, err
			}
		}
		fieldDefs = append(fieldDefs, c.defObject(t.ID, vals))
	}
	tabStr := strconv.Itoa(t.TabID)
	return map[string]any{
		"id":                 strconv.Itoa(t.ID),
		"legacyId":           t.ID,
		"name":               t.Label,
		"alias":              t.Name,
		"type":               t.Kind,
		"isEncrypted":        false,
		"isCalculated":       false,
		"isRequired":         false,
		"order":              t.Order,
		"pageId":             tabStr,
		"pageLegacyId":       t.TabID,
		"sortOrderDirection": t.SortDirection,
		"values":             nil,
		"fields":             fieldDefs,
	}, nil
}

func (s *Service) tableViewObject(ctx context.Context, t tableRow, cols []tableFieldRow) (map[string]any, error) {
	fieldViews := make([]map[string]any, 0, len(cols))
	for _, c := range cols {
		var optNames []string
		if c.Type == fields.List || c.Type == fields.MultiList {
			items, err := s.loadOptionsForField(ctx, s.DB, c.Name, false, c.ID)
			if err != nil {
				return nil, err
			}
			for _, it := range items {
				optNames = append(optNames, it.Display)
			}
		}
		fieldViews = append(fieldViews, c.viewObject(optNames))
	}
	return map[string]any{
		"id":                 t.ID,
		"name":               t.Label,
		"alias":              t.Name,
		"type":               t.Kind,
		"isEncrypted":        false,
		"isCalculated":       false,
		"isRequired":         false,
		"order":              t.Order,
		"sortOrderDirection": t.SortDirection,
		"fields":             fieldViews,
	}, nil
}

func parseTabValue(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 1
	}
	var n int
	if json.Unmarshal(raw, &n) == nil && n >= 1 {
		return n
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		if n, err := strconv.Atoi(str); err == nil && n >= 1 {
			return n
		}
	}
	return 1
}

type tableColumnSpec struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	SortField bool     `json:"sortField"`
	Display   *bool    `json:"display"`
	Summarize string   `json:"summarize"`
	Values    []string `json:"values"`
	Required  bool     `json:"required"`
	Sensitive *bool    `json:"sensitive"`
}

func (s *Service) insertTableColumn(ctx context.Context, tx pgx.Tx, tableID int, spec tableColumnSpec, position int, defaultSensitive bool) (tableFieldRow, []string, error) {
	var created tableFieldRow
	label, prob := cleanLabel(spec.Name)
	if prob != "" {
		return created, nil, httpapi.Invalid(map[string]string{"name": prob})
	}
	ft, ok := normalizeType(spec.Type, true)
	if !ok {
		return created, nil, httpapi.Invalid(map[string]string{"type": "This column type isn't supported."})
	}
	summarize := spec.Summarize
	if summarize == "" {
		summarize = "none"
	}
	if !slices.Contains([]string{"none", "total", "average"}, summarize) {
		return created, nil, httpapi.Invalid(map[string]string{"summarize": "It must be none, total or average."})
	}
	display := true
	if spec.Display != nil {
		display = *spec.Display
	}
	sensitive := defaultSensitive
	if spec.Sensitive != nil {
		sensitive = *spec.Sensitive
	}
	var colID int
	if err := tx.QueryRow(ctx, `SELECT nextval('custom_field_id_seq')`).Scan(&colID); err != nil {
		return created, nil, err
	}
	name, err := uniqueName(ctx, tx, "custom_t"+strconv.Itoa(tableID)+"_", label, colID)
	if err != nil {
		return created, nil, err
	}
	alias, err := uniqueColumnAlias(ctx, tx, tableID, label, colID)
	if err != nil {
		return created, nil, err
	}
	if spec.SortField {
		if _, err := tx.Exec(ctx, `UPDATE custom_table_fields SET sort_field = false WHERE table_id = $1`, tableID); err != nil {
			return created, nil, err
		}
	}
	err = tx.QueryRow(ctx, `INSERT INTO custom_table_fields (id, table_id, name, alias, label, type, required, sensitive, sort_field, display, summarize, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id, table_id, name, alias, label, type, required, sensitive, sort_field, display, summarize, position, archived`,
		colID, tableID, name, alias, label, ft, spec.Required, sensitive, spec.SortField, display, summarize, position).Scan(
		&created.ID, &created.TableID, &created.Name, &created.Alias, &created.Label, &created.Type,
		&created.Required, &created.Sensitive, &created.SortField, &created.Display, &created.Summarize, &created.Order, &created.Archived,
	)
	if err != nil {
		return created, nil, err
	}
	var savedOpts []string
	if ft == fields.List || ft == fields.MultiList {
		seen := map[string]bool{}
		for _, raw := range spec.Values {
			opt, prob := cleanOption(raw)
			if prob != "" {
				return created, nil, httpapi.Invalid(map[string]string{"values": prob})
			}
			lower := strings.ToLower(opt)
			if seen[lower] {
				continue
			}
			seen[lower] = true
			if _, err := tx.Exec(ctx, `INSERT INTO list_options (list, name) VALUES ($1, $2)`, created.Name, opt); err != nil {
				return created, nil, err
			}
			savedOpts = append(savedOpts, opt)
		}
	}
	return created, savedOpts, nil
}

func (s *Service) compatListTables(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	page, pageSize, err := readPageParams(r)
	if err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), `SELECT id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived
		FROM custom_tables WHERE NOT archived ORDER BY position, id`)
	if err != nil {
		return err
	}
	all := []tableRow{}
	for rows.Next() {
		var t tableRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Label, &t.Kind, &t.TabID, &t.SortDirection, &t.AllowEdits, &t.Order, &t.Archived); err != nil {
			rows.Close()
			return err
		}
		all = append(all, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	start := min((page-1)*pageSize, len(all))
	end := min(start+pageSize, len(all))
	data := make([]map[string]any, 0, end-start)
	for _, t := range all[start:end] {
		_, cols, err := s.loadTableByID(r.Context(), s.DB, t.ID)
		if err != nil {
			return err
		}
		def, err := s.tableDefObject(r.Context(), t, cols)
		if err != nil {
			return err
		}
		data = append(data, def)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"data":   data,
		"meta":   pagedMeta(page, pageSize, len(all)),
		"_links": map[string]any{},
	})
	return nil
}

func (s *Service) compatGetTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customTableId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	t, cols, err := s.loadTableByID(r.Context(), s.DB, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	if err != nil {
		return err
	}
	def, err := s.tableDefObject(r.Context(), t, cols)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, def)
	return nil
}

func (s *Service) createTableTx(ctx context.Context, label, kind string, tabID int, sortDir string, allowEdits bool, columns []tableColumnSpec, apiCreated bool) (created tableRow, cols []tableFieldRow, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		created, cols, err = s.insertTable(ctx, tx, label, kind, tabID, sortDir, allowEdits, columns, apiCreated)
		return err
	})
	return created, cols, err
}

func (s *Service) insertTable(ctx context.Context, tx pgx.Tx, label, kind string, tabID int, sortDir string, allowEdits bool, columns []tableColumnSpec, apiCreated bool) (created tableRow, cols []tableFieldRow, err error) {
	if err := lockNames(ctx, tx); err != nil {
		return created, nil, err
	}
	var tableID int
	if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('custom_tables', 'id'))`).Scan(&tableID); err != nil {
		return created, nil, err
	}
	name, err := uniqueName(ctx, tx, "custom_table_", label, tableID)
	if err != nil {
		return created, nil, err
	}
	var nextPos int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) + 1 FROM custom_tables`).Scan(&nextPos); err != nil {
		return created, nil, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO custom_tables (id, name, label, kind, tab_id, sort_direction, allow_edits, position)
		OVERRIDING SYSTEM VALUE
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived`,
		tableID, name, label, kind, tabID, sortDir, allowEdits, nextPos).Scan(
		&created.ID, &created.Name, &created.Label, &created.Kind, &created.TabID,
		&created.SortDirection, &created.AllowEdits, &created.Order, &created.Archived,
	)
	if err != nil {
		return created, nil, err
	}
	for i, spec := range columns {
		if apiCreated {
			spec.Sensitive = nil // BambooHR API always starts columns sensitive=true
		}
		col, _, err := s.insertTableColumn(ctx, tx, created.ID, spec, i+1, true)
		if err != nil {
			return created, nil, err
		}
		cols = append(cols, col)
	}
	return created, cols, nil
}

func (s *Service) compatCreateTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.Read[struct {
		Name               string            `json:"name"`
		Type               string            `json:"type"`
		Tab                json.RawMessage   `json:"tab"`
		SortOrderDirection string            `json:"sortOrderDirection"`
		AllowEdits         *bool             `json:"allowEdits"`
		Columns            []tableColumnSpec `json:"columns"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	label, prob := cleanLabel(body.Name)
	if prob != "" {
		wrong["name"] = prob
	}
	kind := strings.ToLower(strings.TrimSpace(body.Type))
	if kind != fields.GridTable && kind != fields.HistoryTable {
		wrong["type"] = "It must be grid or history."
	}
	if len(body.Columns) == 0 {
		wrong["columns"] = "Add at least one column."
	}
	sortDir := strings.ToLower(strings.TrimSpace(body.SortOrderDirection))
	if sortDir == "" {
		sortDir = "asc"
	}
	if sortDir != "asc" && sortDir != "desc" {
		wrong["sortOrderDirection"] = "It must be asc or desc."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	allowEdits := true
	if body.AllowEdits != nil {
		allowEdits = *body.AllowEdits
	}
	created, cols, err := s.createTableTx(r.Context(), label, kind, parseTabValue(body.Tab), sortDir, allowEdits, body.Columns, true)
	if err != nil {
		return err
	}
	view, err := s.tableViewObject(r.Context(), created, cols)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, view)
	return nil
}

func (s *Service) compatUpdateTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customTableId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.Read[struct {
		Name               string          `json:"name"`
		Type               string          `json:"type"`
		Tab                json.RawMessage `json:"tab"`
		SortOrderDirection string          `json:"sortOrderDirection"`
		AllowEdits         *bool           `json:"allowEdits"`
	}](w, r)
	if err != nil {
		return err
	}
	label, prob := cleanLabel(body.Name)
	if prob != "" {
		return httpapi.Invalid(map[string]string{"name": prob})
	}
	var updated tableRow
	var cols []tableFieldRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var existing tableRow
		err := tx.QueryRow(r.Context(), `SELECT id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived
			FROM custom_tables WHERE id = $1 AND NOT archived FOR UPDATE`, id).Scan(
			&existing.ID, &existing.Name, &existing.Label, &existing.Kind, &existing.TabID,
			&existing.SortDirection, &existing.AllowEdits, &existing.Order, &existing.Archived,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
		}
		if err != nil {
			return err
		}
		kind := strings.ToLower(strings.TrimSpace(body.Type))
		if kind == "" {
			kind = existing.Kind
		}
		if kind != fields.GridTable && kind != fields.HistoryTable {
			return httpapi.Invalid(map[string]string{"type": "It must be grid or history."})
		}
		if kind != existing.Kind {
			var hasRows bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM custom_table_rows WHERE table_id = $1)`, id).Scan(&hasRows); err != nil {
				return err
			}
			if hasRows {
				return httpapi.Fail(http.StatusConflict, "The table already has rows, so its type can't be changed.")
			}
		}
		sortDir := strings.ToLower(strings.TrimSpace(body.SortOrderDirection))
		if sortDir == "" {
			sortDir = existing.SortDirection
		}
		if sortDir != "asc" && sortDir != "desc" {
			return httpapi.Invalid(map[string]string{"sortOrderDirection": "It must be asc or desc."})
		}
		allowEdits := existing.AllowEdits
		if body.AllowEdits != nil {
			allowEdits = *body.AllowEdits
		}
		tabID := existing.TabID
		if len(body.Tab) > 0 {
			tabID = parseTabValue(body.Tab)
		}
		if err := tx.QueryRow(r.Context(), `UPDATE custom_tables SET label = $2, kind = $3, tab_id = $4, sort_direction = $5, allow_edits = $6
			WHERE id = $1
			RETURNING id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived`,
			id, label, kind, tabID, sortDir, allowEdits).Scan(
			&updated.ID, &updated.Name, &updated.Label, &updated.Kind, &updated.TabID,
			&updated.SortDirection, &updated.AllowEdits, &updated.Order, &updated.Archived,
		); err != nil {
			return err
		}
		_, cols, err = s.loadTableByID(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	view, err := s.tableViewObject(r.Context(), updated, cols)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) compatCreateTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customTableId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.Read[tableColumnSpec](w, r)
	if err != nil {
		return err
	}
	// BambooHR API always creates columns as sensitive=true.
	body.Sensitive = nil
	var created tableFieldRow
	var opts []string
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockNames(r.Context(), tx); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM custom_tables WHERE id = $1 AND NOT archived)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), `SELECT coalesce(max(position), 0) + 1 FROM custom_table_fields WHERE table_id = $1`, id).Scan(&nextPos); err != nil {
			return err
		}
		created, opts, err = s.insertTableColumn(r.Context(), tx, id, body, nextPos, true)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, created.viewObject(opts))
	return nil
}

func (s *Service) compatReorderTableFields(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customTableId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.Read[struct {
		Columns []int `json:"columns"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body.Columns) == 0 {
		return httpapi.Invalid(map[string]string{"columns": "List the columns in their new order."})
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		_, cols, err := s.loadTableByID(r.Context(), tx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
		}
		if err != nil {
			return err
		}
		known := map[int]bool{}
		for _, c := range cols {
			known[c.ID] = true
		}
		seen := map[int]bool{}
		for i, colID := range body.Columns {
			if !known[colID] || seen[colID] {
				return httpapi.Invalid(map[string]string{"columns": "Each column id must belong to this table once."})
			}
			seen[colID] = true
			if _, err := tx.Exec(r.Context(), `UPDATE custom_table_fields SET position = $3 WHERE id = $1 AND table_id = $2`, colID, id, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	t, cols, err := s.loadTableByID(r.Context(), s.DB, id)
	if err != nil {
		return err
	}
	view, err := s.tableViewObject(r.Context(), t, cols)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) compatDeleteTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	tableID, ok := parsePositiveInt(r.PathValue("customTableId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	fieldID, ok := parsePositiveInt(r.PathValue("fieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	// Archive rather than delete so IDs and canonical names are never reused.
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_table_fields SET archived = true, archived_at = coalesce(archived_at, now())
		WHERE id = $1 AND table_id = $2 AND NOT archived`, fieldID, tableID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- SereneHR's own admin endpoints ---

type ownOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

type ownField struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Label     string      `json:"label"`
	Type      string      `json:"type"`
	Group     string      `json:"group"`
	Required  bool        `json:"required"`
	Sensitive bool        `json:"sensitive"`
	Archived  bool        `json:"archived"`
	Options   []ownOption `json:"options"`
}

func (s *Service) loadAllOptions(ctx context.Context, listName string) ([]ownOption, error) {
	rows, err := s.DB.Query(ctx, `SELECT id::text, name, archived FROM list_options WHERE list = $1 ORDER BY lower(name), id`, listName)
	if err != nil {
		return nil, err
	}
	all := []ownOption{}
	for rows.Next() {
		var o ownOption
		if err := rows.Scan(&o.ID, &o.Name, &o.Archived); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, o)
	}
	return all, rows.Err()
}

func (s *Service) ownListFields(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	rows, err := s.DB.Query(r.Context(), `SELECT id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived
		FROM custom_fields ORDER BY archived, position, id`)
	if err != nil {
		return err
	}
	rawFields := []fieldRow{}
	for rows.Next() {
		var f fieldRow
		if err := rows.Scan(&f.ID, &f.Name, &f.Label, &f.Type, &f.Group, &f.TabID, &f.SectionID, &f.Required, &f.Sensitive, &f.Order, &f.Archived); err != nil {
			rows.Close()
			return err
		}
		rawFields = append(rawFields, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	all := make([]ownField, 0, len(rawFields))
	for _, f := range rawFields {
		opts := []ownOption{}
		if f.Type == fields.List || f.Type == fields.MultiList {
			if opts, err = s.loadAllOptions(r.Context(), f.Name); err != nil {
				return err
			}
		}
		all = append(all, ownField{
			ID: strconv.Itoa(f.ID), Name: f.Name, Label: f.Label, Type: f.Type, Group: f.Group,
			Required: f.Required, Sensitive: f.Sensitive, Archived: f.Archived, Options: opts,
		})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"fields": all, "types": fields.CustomFieldTypes, "groups": fields.CustomFieldGroups})
	return nil
}

func (s *Service) ownCreateField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Label     string   `json:"label"`
		Type      string   `json:"type"`
		Group     string   `json:"group"`
		Required  bool     `json:"required"`
		Sensitive *bool    `json:"sensitive"`
		Options   []string `json:"options"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	label, prob := cleanLabel(body.Label)
	if prob != "" {
		wrong["label"] = prob
	}
	ft, ok := normalizeType(body.Type, false)
	if !ok {
		wrong["type"] = "This field type isn't supported."
	}
	group := body.Group
	if group == "" {
		group = "custom"
	}
	if !slices.Contains(fields.CustomFieldGroups, group) {
		wrong["group"] = "Choose a valid section."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	// Sensitive by default unless explicitly cleared.
	sensitive := true
	if body.Sensitive != nil {
		sensitive = *body.Sensitive
	}
	created, _, err := s.insertCustomField(r.Context(), label, ft, group, 1, 1, body.Required, sensitive, body.Options)
	if err != nil {
		return err
	}
	opts := []ownOption{}
	if created.Type == fields.List || created.Type == fields.MultiList {
		if opts, err = s.loadAllOptions(r.Context(), created.Name); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusCreated, ownField{
		ID: strconv.Itoa(created.ID), Name: created.Name, Label: created.Label, Type: created.Type,
		Group: created.Group, Required: created.Required, Sensitive: created.Sensitive, Archived: created.Archived, Options: opts,
	})
	return nil
}

func (s *Service) ownUpdateField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	body, err := httpapi.ReadKnown[struct {
		Label     string `json:"label"`
		Group     string `json:"group"`
		Required  bool   `json:"required"`
		Sensitive bool   `json:"sensitive"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	label, prob := cleanLabel(body.Label)
	if prob != "" {
		wrong["label"] = prob
	}
	group := body.Group
	if group == "" {
		group = "custom"
	}
	if !slices.Contains(fields.CustomFieldGroups, group) {
		wrong["group"] = "Choose a valid section."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_fields SET label = $2, section_group = $3, required = $4, sensitive = $5 WHERE id = $1`,
		id, label, group, body.Required, body.Sensitive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownArchiveField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_fields SET archived = true, archived_at = coalesce(archived_at, now()) WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownUnarchiveField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_fields SET archived = false WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type ownTableColumn struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Alias     string      `json:"alias"`
	Label     string      `json:"label"`
	Type      string      `json:"type"`
	Required  bool        `json:"required"`
	Sensitive bool        `json:"sensitive"`
	SortField bool        `json:"sortField"`
	Archived  bool        `json:"archived"`
	Options   []ownOption `json:"options"`
}

type ownTable struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Label         string           `json:"label"`
	Kind          string           `json:"kind"`
	SortDirection string           `json:"sortDirection"`
	AllowEdits    bool             `json:"allowEdits"`
	Archived      bool             `json:"archived"`
	Columns       []ownTableColumn `json:"columns"`
}

func (s *Service) ownListTables(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	rows, err := s.DB.Query(r.Context(), `SELECT id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived
		FROM custom_tables ORDER BY archived, position, id`)
	if err != nil {
		return err
	}
	rawTables := []tableRow{}
	for rows.Next() {
		var t tableRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Label, &t.Kind, &t.TabID, &t.SortDirection, &t.AllowEdits, &t.Order, &t.Archived); err != nil {
			rows.Close()
			return err
		}
		rawTables = append(rawTables, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	all := make([]ownTable, 0, len(rawTables))
	for _, t := range rawTables {
		cols, err := s.loadTableColumns(r.Context(), s.DB, t.ID, true)
		if err != nil {
			return err
		}
		outCols := make([]ownTableColumn, 0, len(cols))
		for _, c := range cols {
			opts := []ownOption{}
			if c.Type == fields.List || c.Type == fields.MultiList {
				if opts, err = s.loadAllOptions(r.Context(), c.Name); err != nil {
					return err
				}
			}
			outCols = append(outCols, ownTableColumn{
				ID: strconv.Itoa(c.ID), Name: c.Name, Alias: c.Alias, Label: c.Label,
				Type: c.Type, Required: c.Required, Sensitive: c.Sensitive, SortField: c.SortField, Archived: c.Archived, Options: opts,
			})
		}
		all = append(all, ownTable{
			ID: strconv.Itoa(t.ID), Name: t.Name, Label: t.Label, Kind: t.Kind,
			SortDirection: t.SortDirection, AllowEdits: t.AllowEdits, Archived: t.Archived, Columns: outCols,
		})
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"tables": all, "types": fields.CustomTableFieldTypes})
	return nil
}

func (s *Service) ownCreateTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Label         string            `json:"label"`
		Kind          string            `json:"kind"`
		SortDirection string            `json:"sortDirection"`
		AllowEdits    *bool             `json:"allowEdits"`
		Columns       []tableColumnSpec `json:"columns"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	label, prob := cleanLabel(body.Label)
	if prob != "" {
		wrong["label"] = prob
	}
	if body.Kind != fields.GridTable && body.Kind != fields.HistoryTable {
		wrong["kind"] = "It must be grid or history."
	}
	if len(body.Columns) == 0 {
		wrong["columns"] = "Add at least one column."
	}
	sortDir := body.SortDirection
	if sortDir == "" {
		sortDir = "asc"
	}
	if sortDir != "asc" && sortDir != "desc" {
		wrong["sortDirection"] = "It must be asc or desc."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	allowEdits := true
	if body.AllowEdits != nil {
		allowEdits = *body.AllowEdits
	}
	created, cols, err := s.createTableTx(r.Context(), label, body.Kind, 1, sortDir, allowEdits, body.Columns, false)
	if err != nil {
		return err
	}
	outCols := make([]ownTableColumn, 0, len(cols))
	for _, c := range cols {
		opts := []ownOption{}
		if c.Type == fields.List || c.Type == fields.MultiList {
			if opts, err = s.loadAllOptions(r.Context(), c.Name); err != nil {
				return err
			}
		}
		outCols = append(outCols, ownTableColumn{
			ID: strconv.Itoa(c.ID), Name: c.Name, Alias: c.Alias, Label: c.Label,
			Type: c.Type, Required: c.Required, Sensitive: c.Sensitive, SortField: c.SortField, Archived: c.Archived, Options: opts,
		})
	}
	httpapi.JSON(w, http.StatusCreated, ownTable{
		ID: strconv.Itoa(created.ID), Name: created.Name, Label: created.Label,
		Kind: created.Kind, SortDirection: created.SortDirection, AllowEdits: created.AllowEdits, Archived: created.Archived, Columns: outCols,
	})
	return nil
}

func (s *Service) ownUpdateTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.ReadKnown[struct {
		Label         string `json:"label"`
		SortDirection string `json:"sortDirection"`
		AllowEdits    *bool  `json:"allowEdits"`
	}](w, r)
	if err != nil {
		return err
	}
	label, prob := cleanLabel(body.Label)
	if prob != "" {
		return httpapi.Invalid(map[string]string{"label": prob})
	}
	sortDir := body.SortDirection
	if sortDir == "" {
		sortDir = "asc"
	}
	if sortDir != "asc" && sortDir != "desc" {
		return httpapi.Invalid(map[string]string{"sortDirection": "It must be asc or desc."})
	}
	var tagRows int64
	if body.AllowEdits != nil {
		tag, err := s.DB.Exec(r.Context(), `UPDATE custom_tables SET label = $2, sort_direction = $3, allow_edits = $4 WHERE id = $1`, id, label, sortDir, *body.AllowEdits)
		if err != nil {
			return err
		}
		tagRows = tag.RowsAffected()
	} else {
		tag, err := s.DB.Exec(r.Context(), `UPDATE custom_tables SET label = $2, sort_direction = $3 WHERE id = $1`, id, label, sortDir)
		if err != nil {
			return err
		}
		tagRows = tag.RowsAffected()
	}
	if tagRows == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownArchiveTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_tables SET archived = true, archived_at = coalesce(archived_at, now()) WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownUnarchiveTable(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_tables SET archived = false WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownAddTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.ReadKnown[tableColumnSpec](w, r)
	if err != nil {
		return err
	}
	var created tableFieldRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockNames(r.Context(), tx); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM custom_tables WHERE id = $1 AND NOT archived)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), `SELECT coalesce(max(position), 0) + 1 FROM custom_table_fields WHERE table_id = $1`, id).Scan(&nextPos); err != nil {
			return err
		}
		created, _, err = s.insertTableColumn(r.Context(), tx, id, body, nextPos, true)
		return err
	})
	if err != nil {
		return err
	}
	opts := []ownOption{}
	if created.Type == fields.List || created.Type == fields.MultiList {
		if opts, err = s.loadAllOptions(r.Context(), created.Name); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusCreated, ownTableColumn{
		ID: strconv.Itoa(created.ID), Name: created.Name, Alias: created.Alias, Label: created.Label,
		Type: created.Type, Required: created.Required, Sensitive: created.Sensitive, SortField: created.SortField, Archived: created.Archived, Options: opts,
	})
	return nil
}

func (s *Service) ownUpdateTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	tableID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	fieldID, ok := parsePositiveInt(r.PathValue("fieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	body, err := httpapi.ReadKnown[struct {
		Label     string `json:"label"`
		Required  bool   `json:"required"`
		Sensitive bool   `json:"sensitive"`
		SortField *bool  `json:"sortField"`
	}](w, r)
	if err != nil {
		return err
	}
	label, prob := cleanLabel(body.Label)
	if prob != "" {
		return httpapi.Invalid(map[string]string{"label": prob})
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if body.SortField != nil && *body.SortField {
			if _, err := tx.Exec(r.Context(), `UPDATE custom_table_fields SET sort_field = false WHERE table_id = $1 AND id <> $2`, tableID, fieldID); err != nil {
				return err
			}
		}
		var rowsAffected int64
		if body.SortField != nil {
			tag, err := tx.Exec(r.Context(), `UPDATE custom_table_fields SET label = $3, required = $4, sensitive = $5, sort_field = $6
				WHERE id = $1 AND table_id = $2 AND NOT archived`, fieldID, tableID, label, body.Required, body.Sensitive, *body.SortField)
			if err != nil {
				return err
			}
			rowsAffected = tag.RowsAffected()
		} else {
			tag, err := tx.Exec(r.Context(), `UPDATE custom_table_fields SET label = $3, required = $4, sensitive = $5
				WHERE id = $1 AND table_id = $2 AND NOT archived`, fieldID, tableID, label, body.Required, body.Sensitive)
			if err != nil {
				return err
			}
			rowsAffected = tag.RowsAffected()
		}
		if rowsAffected == 0 {
			return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownArchiveTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	tableID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	fieldID, ok := parsePositiveInt(r.PathValue("fieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_table_fields SET archived = true, archived_at = coalesce(archived_at, now())
		WHERE id = $1 AND table_id = $2 AND NOT archived`, fieldID, tableID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownUnarchiveTableField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	tableID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	fieldID, ok := parsePositiveInt(r.PathValue("fieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE custom_table_fields SET archived = false
		WHERE id = $1 AND table_id = $2`, fieldID, tableID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no column with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) ownReorderTableFields(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
	}
	body, err := httpapi.ReadKnown[struct {
		Columns []int `json:"columns"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body.Columns) == 0 {
		return httpapi.Invalid(map[string]string{"columns": "List the columns in their new order."})
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		_, cols, err := s.loadTableByID(r.Context(), tx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no custom table with this id.")
		}
		if err != nil {
			return err
		}
		known := map[int]bool{}
		for _, c := range cols {
			known[c.ID] = true
		}
		seen := map[int]bool{}
		for i, colID := range body.Columns {
			if !known[colID] || seen[colID] {
				return httpapi.Invalid(map[string]string{"columns": "Each column id must belong to this table once."})
			}
			seen[colID] = true
			if _, err := tx.Exec(r.Context(), `UPDATE custom_table_fields SET position = $3 WHERE id = $1 AND table_id = $2`, colID, id, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
