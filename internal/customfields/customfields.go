// Package customfields manages administrator-defined employee fields, choices and tables
// (both grid and history). It answers BambooHR's 19 E3 operations and SereneHR's own
// management endpoints.
package customfields

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers custom field and custom table management operations.
type Service struct{ DB *pgxpool.Pool }

// Routes registers BambooHR's 19 E3 operations and SereneHR's admin management endpoints.
func (s *Service) Routes(mux *http.ServeMux, as func(access.Handler) http.HandlerFunc) {
	// BambooHR-compatible custom field operations (all 12).
	mux.HandleFunc("GET /api/v1/hris/custom-fields/types", as(s.compatTypes))
	mux.HandleFunc("GET /api/v1/hris/custom-fields", as(admin(s.compatListFields)))
	mux.HandleFunc("POST /api/v1/hris/custom-fields", as(admin(s.compatCreateField)))
	mux.HandleFunc("GET /api/v1/hris/custom-fields/archived", as(admin(s.compatListArchived)))
	mux.HandleFunc("POST /api/v1/hris/custom-fields/unarchive", as(admin(s.compatUnarchive)))
	mux.HandleFunc("GET /api/v1/hris/custom-fields/{customFieldId}", as(admin(s.compatGetField)))
	mux.HandleFunc("PUT /api/v1/hris/custom-fields/{customFieldId}", as(admin(s.compatEditField)))
	mux.HandleFunc("DELETE /api/v1/hris/custom-fields/{customFieldId}", as(admin(s.compatArchiveField)))
	mux.HandleFunc("GET /api/v1/hris/custom-fields/{customFieldId}/list-values", as(admin(s.compatListValues)))
	mux.HandleFunc("POST /api/v1/hris/custom-fields/{customFieldId}/list-values", as(admin(s.compatAddListValue)))
	mux.HandleFunc("PATCH /api/v1/hris/custom-fields/{customFieldId}/list-values/{listValueId}", as(admin(s.compatEditListValue)))
	mux.HandleFunc("DELETE /api/v1/hris/custom-fields/{customFieldId}/list-values/{listValueId}", as(admin(s.compatDeleteListValue)))

	// BambooHR-compatible custom table operations (all 7).
	mux.HandleFunc("GET /api/v1/hris/custom-tables", as(admin(s.compatListTables)))
	mux.HandleFunc("POST /api/v1/hris/custom-tables", as(admin(s.compatCreateTable)))
	mux.HandleFunc("GET /api/v1/hris/custom-tables/{customTableId}", as(admin(s.compatGetTable)))
	mux.HandleFunc("PUT /api/v1/hris/custom-tables/{customTableId}", as(admin(s.compatUpdateTable)))
	mux.HandleFunc("POST /api/v1/hris/custom-tables/{customTableId}/fields", as(admin(s.compatCreateTableField)))
	mux.HandleFunc("PATCH /api/v1/hris/custom-tables/{customTableId}/fields/reorder", as(admin(s.compatReorderTableFields)))
	mux.HandleFunc("DELETE /api/v1/hris/custom-tables/{customTableId}/fields/{fieldId}", as(admin(s.compatDeleteTableField)))

	// SereneHR's own admin endpoints (expose sensitivity default true, group, archive/unarchive).
	mux.HandleFunc("GET "+auth.Path+"/custom-fields", as(admin(s.ownListFields)))
	mux.HandleFunc("POST "+auth.Path+"/custom-fields", as(admin(s.ownCreateField)))
	mux.HandleFunc("PUT "+auth.Path+"/custom-fields/{id}", as(admin(s.ownUpdateField)))
	mux.HandleFunc("POST "+auth.Path+"/custom-fields/{id}/archive", as(admin(s.ownArchiveField)))
	mux.HandleFunc("POST "+auth.Path+"/custom-fields/{id}/unarchive", as(admin(s.ownUnarchiveField)))
	mux.HandleFunc("GET "+auth.Path+"/custom-tables", as(admin(s.ownListTables)))
	mux.HandleFunc("POST "+auth.Path+"/custom-tables", as(admin(s.ownCreateTable)))
	mux.HandleFunc("PUT "+auth.Path+"/custom-tables/{id}", as(admin(s.ownUpdateTable)))
	mux.HandleFunc("POST "+auth.Path+"/custom-tables/{id}/archive", as(admin(s.ownArchiveTable)))
	mux.HandleFunc("POST "+auth.Path+"/custom-tables/{id}/unarchive", as(admin(s.ownUnarchiveTable)))
	mux.HandleFunc("POST "+auth.Path+"/custom-tables/{id}/fields", as(admin(s.ownAddTableField)))
	mux.HandleFunc("PUT "+auth.Path+"/custom-tables/{id}/fields/{fieldId}", as(admin(s.ownUpdateTableField)))
	mux.HandleFunc("DELETE "+auth.Path+"/custom-tables/{id}/fields/{fieldId}", as(admin(s.ownArchiveTableField)))
	mux.HandleFunc("POST "+auth.Path+"/custom-tables/{id}/fields/{fieldId}/unarchive", as(admin(s.ownUnarchiveTableField)))
	mux.HandleFunc("PATCH "+auth.Path+"/custom-tables/{id}/fields/reorder", as(admin(s.ownReorderTableFields)))
}

func admin(h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
		if !v.User.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
		}
		return h(w, r, v)
	}
}

type typeInfo struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

var fieldTypes = []typeInfo{
	{Name: "text", Type: "text", Label: "Text"},
	{Name: "textarea", Type: "textarea", Label: "Text Area"},
	{Name: "list", Type: "list", Label: "List"},
	{Name: "multilist", Type: "multilist", Label: "Multi-Select List"},
	{Name: "checkbox", Type: "checkbox", Label: "Checkbox"},
	{Name: "dollar", Type: "dollar", Label: "Currency"},
	{Name: "date", Type: "date", Label: "Date"},
	{Name: "int", Type: "int", Label: "Whole Number"},
	{Name: "percentage", Type: "percentage", Label: "Percentage"},
	{Name: "phone", Type: "phone", Label: "Phone"},
	{Name: "state", Type: "state", Label: "State"},
	{Name: "employee", Type: "employee", Label: "Employee"},
	{Name: "email", Type: "email", Label: "Email"},
	{Name: "url", Type: "url", Label: "URL"},
}

// NormalizeType is the type that we have for a name of a type, for a field or for a column.
func NormalizeType(raw string, forTable bool) (string, bool) { return normalizeType(raw, forTable) }

func normalizeType(raw string, forTable bool) (string, bool) {
	t := strings.ToLower(strings.TrimSpace(raw))
	switch t {
	case "currency", "money":
		t = fields.Dollar
	case "number", "integer":
		t = fields.Int
	case "person":
		t = fields.Employee
	}
	allowed := fields.CustomFieldTypes
	if forTable {
		allowed = fields.CustomTableFieldTypes
	}
	return t, slices.Contains(allowed, t)
}

func cleanLabel(raw string) (string, string) {
	label := strings.TrimSpace(raw)
	if label == "" || utf8.RuneCountInString(label) > 100 {
		return "", "It must be a name of at most 100 characters."
	}
	if strings.ContainsFunc(label, unicode.IsControl) {
		return "", "It has characters that can't be used."
	}
	return label, ""
}

func cleanOption(raw string) (string, string) {
	opt := strings.TrimSpace(raw)
	if opt == "" || utf8.RuneCountInString(opt) > 100 {
		return "", "It must be a name of at most 100 characters."
	}
	if strings.ContainsFunc(opt, unicode.IsControl) {
		return "", "It has characters that can't be used."
	}
	return opt, ""
}

func lockNames(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('serenehr.custom_names'))")
	return err
}

func uniqueName(ctx context.Context, tx pgx.Tx, prefix, label string, fallbackID int) (string, error) {
	slug := fields.Slug(label)
	var base string
	if slug == "" {
		base = prefix + strconv.Itoa(fallbackID)
	} else {
		base = prefix + slug
	}
	name := base
	for i := 2; i < 10000; i++ {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM custom_fields WHERE lower(name) = lower($1)
			UNION ALL
			SELECT 1 FROM custom_tables WHERE lower(name) = lower($1)
			UNION ALL
			SELECT 1 FROM custom_table_fields WHERE lower(name) = lower($1)
		)`, name).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return name, nil
		}
		name = base + "_" + strconv.Itoa(i)
	}
	return "", errors.New("could not allocate unique custom name")
}

var reservedColumnAliases = map[string]bool{
	"id":         true,
	"employeeid": true,
	"date":       true,
}

func uniqueColumnAlias(ctx context.Context, tx pgx.Tx, tableID int, label string, fallbackID int) (string, error) {
	slug := fields.Slug(label)
	var base string
	switch {
	case slug == "":
		base = "col_" + strconv.Itoa(fallbackID)
	case slug[0] >= '0' && slug[0] <= '9', reservedColumnAliases[strings.ToLower(slug)]:
		base = "col_" + slug
	default:
		base = slug
	}
	alias := base
	for i := 2; i < 10000; i++ {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM custom_table_fields WHERE table_id = $1 AND lower(alias) = lower($2))", tableID, alias).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return alias, nil
		}
		alias = base + "_" + strconv.Itoa(i)
	}
	return "", errors.New("could not allocate unique column alias")
}

func parsePositiveInt(raw string) (int, bool) {
	if raw == "" || raw[0] == '0' {
		return 0, false
	}
	id, err := strconv.Atoi(raw)
	return id, err == nil && id > 0
}

type listValueItem struct {
	ID       string `json:"id"`
	LegacyID int64  `json:"legacyId"`
	Display  string `json:"display"`
	Count    *int   `json:"count,omitempty"`
}

type fieldRow struct {
	ID         int
	Name       string
	Label      string
	Type       string
	Group      string
	TabID      int
	SectionID  int
	Required   bool
	Sensitive  bool
	Order      int
	Archived   bool
	TableID    int    // non-zero when resolved from custom_table_fields
	TableAlias string // column alias in custom_table_rows.values
}

func (s *Service) loadOptionsForField(ctx context.Context, db fields.DBReader, fieldName string, includeCount bool, fieldID int) ([]listValueItem, error) {
	return s.loadOptionsWithSource(ctx, db, fieldName, includeCount, fieldID, 0, "")
}

func (s *Service) loadOptionsWithSource(ctx context.Context, db fields.DBReader, fieldName string, includeCount bool, fieldID, tableID int, tableAlias string) ([]listValueItem, error) {
	rows, err := db.Query(ctx, `SELECT id, name FROM list_options WHERE list = $1 AND NOT archived ORDER BY lower(name), id`, fieldName)
	if err != nil {
		return nil, err
	}
	items := []listValueItem{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		item := listValueItem{ID: strconv.FormatInt(id, 10), LegacyID: id, Display: name}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if includeCount && len(items) > 0 {
		counts := map[string]int{}
		var cRows pgx.Rows
		if tableID > 0 {
			cRows, err = db.Query(ctx, `SELECT values ->> $2, count(*) FROM custom_table_rows
				WHERE table_id = $1 AND values ? $2 AND coalesce(values ->> $2, '') <> '' GROUP BY 1`, tableID, tableAlias)
		} else {
			cRows, err = db.Query(ctx, `SELECT value, count(*) FROM custom_field_values WHERE field_id = $1 GROUP BY value`, fieldID)
		}
		if err != nil {
			return nil, err
		}
		for cRows.Next() {
			var val string
			var n int
			if err := cRows.Scan(&val, &n); err != nil {
				cRows.Close()
				return nil, err
			}
			if strings.HasPrefix(val, "[") {
				var arr []string
				if json.Unmarshal([]byte(val), &arr) == nil {
					for _, id := range arr {
						counts[id] += n
					}
					continue
				}
			}
			counts[val] += n
		}
		if err := cRows.Err(); err != nil {
			return nil, err
		}
		for i := range items {
			c := counts[items[i].ID]
			items[i].Count = &c
		}
	}
	return items, nil
}

func (f fieldRow) defObject(values []listValueItem) map[string]any {
	idStr := strconv.Itoa(f.ID)
	tabStr := strconv.Itoa(f.TabID)
	secStr := strconv.Itoa(f.SectionID)
	var vals any
	if values != nil {
		vals = values
	}
	return map[string]any{
		"id":              idStr,
		"legacyId":        f.ID,
		"name":            f.Label,
		"alias":           f.Name,
		"type":            f.Type,
		"isEncrypted":     false,
		"isCalculated":    false,
		"isRequired":      f.Required,
		"order":           f.Order,
		"pageId":          tabStr,
		"pageLegacyId":    f.TabID,
		"sectionId":       secStr,
		"sectionLegacyId": f.SectionID,
		"customTableId":   nil,
		"summarize":       "none",
		"values":          vals,
		"fields":          nil,
	}
}

func (f fieldRow) viewObject(values []string) map[string]any {
	if values == nil {
		values = []string{}
	}
	return map[string]any{
		"id":           f.ID,
		"name":         f.Label,
		"alias":        f.Name,
		"type":         f.Type,
		"isEncrypted":  false,
		"isCalculated": false,
		"isRequired":   f.Required,
		"order":        f.Order,
		"summarize":    "none",
		"values":       values,
	}
}

func pagedMeta(page, pageSize, total int) map[string]any {
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}
	return map[string]any{
		"page":       page,
		"pageSize":   pageSize,
		"totalPages": totalPages,
		"totalItems": total,
	}
}

func readPageParams(r *http.Request) (int, int, error) {
	q := httpapi.ReadQuery(r)
	page := q.Int("page", 1, 1, 1_000_000)
	pageSize := q.Int("pageSize", 100, 1, 1000)
	return page, pageSize, q.Err()
}

func (s *Service) compatTypes(w http.ResponseWriter, _ *http.Request, _ *access.Viewer) error {
	httpapi.JSON(w, http.StatusOK, map[string]any{"types": fieldTypes})
	return nil
}

func (s *Service) listFieldRows(ctx context.Context, archived bool) ([]fieldRow, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived
		FROM custom_fields WHERE archived = $1 ORDER BY position, id`, archived)
	if err != nil {
		return nil, err
	}
	all := []fieldRow{}
	for rows.Next() {
		var f fieldRow
		if err := rows.Scan(&f.ID, &f.Name, &f.Label, &f.Type, &f.Group, &f.TabID, &f.SectionID, &f.Required, &f.Sensitive, &f.Order, &f.Archived); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, f)
	}
	return all, rows.Err()
}

func (s *Service) compatListFields(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	return s.compatListFieldsFiltered(w, r, false)
}

func (s *Service) compatListArchived(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	return s.compatListFieldsFiltered(w, r, true)
}

func (s *Service) compatListFieldsFiltered(w http.ResponseWriter, r *http.Request, archived bool) error {
	page, pageSize, err := readPageParams(r)
	if err != nil {
		return err
	}
	all, err := s.listFieldRows(r.Context(), archived)
	if err != nil {
		return err
	}
	start := min((page-1)*pageSize, len(all))
	end := min(start+pageSize, len(all))
	data := make([]map[string]any, 0, end-start)
	for _, f := range all[start:end] {
		var vals []listValueItem
		if f.Type == fields.List || f.Type == fields.MultiList {
			if vals, err = s.loadOptionsForField(r.Context(), s.DB, f.Name, false, f.ID); err != nil {
				return err
			}
		}
		data = append(data, f.defObject(vals))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"data":   data,
		"meta":   pagedMeta(page, pageSize, len(all)),
		"_links": map[string]any{},
	})
	return nil
}

func (s *Service) loadFieldByID(ctx context.Context, db fields.DBReader, id int) (fieldRow, error) {
	var f fieldRow
	err := db.QueryRow(ctx, `SELECT id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived
		FROM custom_fields WHERE id = $1`, id).Scan(&f.ID, &f.Name, &f.Label, &f.Type, &f.Group, &f.TabID, &f.SectionID, &f.Required, &f.Sensitive, &f.Order, &f.Archived)
	return f, err
}

func (s *Service) compatGetField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	f, err := s.loadFieldByID(r.Context(), s.DB, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	var vals []listValueItem
	if f.Type == fields.List || f.Type == fields.MultiList {
		if vals, err = s.loadOptionsForField(r.Context(), s.DB, f.Name, false, f.ID); err != nil {
			return err
		}
	}
	httpapi.JSON(w, http.StatusOK, f.defObject(vals))
	return nil
}

func (s *Service) insertCustomField(ctx context.Context, label, fieldType, group string, tabID, sectionID int, required, sensitive bool, options []string) (created fieldRow, savedOptions []string, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		created, savedOptions, err = insertField(ctx, tx, label, fieldType, group, tabID, sectionID, required, sensitive, options)
		return err
	})
	return created, savedOptions, err
}

func insertField(ctx context.Context, tx pgx.Tx, label, fieldType, group string, tabID, sectionID int, required, sensitive bool, options []string) (created fieldRow, savedOptions []string, err error) {
	if err := lockNames(ctx, tx); err != nil {
		return created, nil, err
	}
	var id int
	if err := tx.QueryRow(ctx, `SELECT nextval('custom_field_id_seq')`).Scan(&id); err != nil {
		return created, nil, err
	}
	name, err := uniqueName(ctx, tx, "custom_", label, id)
	if err != nil {
		return created, nil, err
	}
	var nextPos int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) + 1 FROM custom_fields`).Scan(&nextPos); err != nil {
		return created, nil, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO custom_fields (id, name, label, type, section_group, tab_id, section_id, required, sensitive, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived`,
		id, name, label, fieldType, group, tabID, sectionID, required, sensitive, nextPos).Scan(
		&created.ID, &created.Name, &created.Label, &created.Type, &created.Group,
		&created.TabID, &created.SectionID, &created.Required, &created.Sensitive, &created.Order, &created.Archived,
	)
	if err != nil {
		return created, nil, err
	}
	if fieldType == fields.List || fieldType == fields.MultiList {
		seen := map[string]bool{}
		for _, raw := range options {
			opt, problem := cleanOption(raw)
			if problem != "" {
				return created, nil, httpapi.Invalid(map[string]string{"options": problem})
			}
			lower := strings.ToLower(opt)
			if seen[lower] {
				continue
			}
			seen[lower] = true
			if _, err := tx.Exec(ctx, `INSERT INTO list_options (list, name) VALUES ($1, $2)`, created.Name, opt); err != nil {
				return created, nil, err
			}
			savedOptions = append(savedOptions, opt)
		}
	}
	return created, savedOptions, nil
}

func (s *Service) compatCreateField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.Read[struct {
		Name     string   `json:"name"`
		Type     string   `json:"type"`
		Tab      int      `json:"tab"`
		Section  int      `json:"section"`
		Required bool     `json:"required"`
		Options  []string `json:"options"`
		Values   []string `json:"values"`
	}](w, r)
	if err != nil {
		return err
	}
	body.Options = append(body.Options, body.Values...)
	wrong := map[string]string{}
	label, prob := cleanLabel(body.Name)
	if prob != "" {
		wrong["name"] = prob
	}
	ft, ok := normalizeType(body.Type, false)
	if !ok {
		wrong["type"] = "This field type isn't supported."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	tabID := body.Tab
	if tabID < 1 {
		tabID = 1
	}
	secID := body.Section
	if secID < 1 {
		secID = 1
	}
	// BambooHR's API cannot declare sensitivity, so every API-created field starts sensitive.
	created, opts, err := s.insertCustomField(r.Context(), label, ft, "custom", tabID, secID, body.Required, true, body.Options)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, created.viewObject(opts))
	return nil
}

func (s *Service) compatEditField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	body, err := httpapi.Read[struct {
		Name     *string `json:"name"`
		Tab      *int    `json:"tab"`
		Section  *int    `json:"section"`
		Required *bool   `json:"required"`
	}](w, r)
	if err != nil {
		return err
	}
	existing, err := s.loadFieldByID(r.Context(), s.DB, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	label := existing.Label
	if body.Name != nil {
		var prob string
		if label, prob = cleanLabel(*body.Name); prob != "" {
			return httpapi.Invalid(map[string]string{"name": prob})
		}
	}
	tabID := existing.TabID
	if body.Tab != nil && *body.Tab >= 1 {
		tabID = *body.Tab
	}
	secID := existing.SectionID
	if body.Section != nil && *body.Section >= 1 {
		secID = *body.Section
	}
	req := existing.Required
	if body.Required != nil {
		req = *body.Required
	}
	var updated fieldRow
	err = s.DB.QueryRow(r.Context(), `UPDATE custom_fields SET label = $2, tab_id = $3, section_id = $4, required = $5
		WHERE id = $1
		RETURNING id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived`,
		id, label, tabID, secID, req).Scan(
		&updated.ID, &updated.Name, &updated.Label, &updated.Type, &updated.Group,
		&updated.TabID, &updated.SectionID, &updated.Required, &updated.Sensitive, &updated.Order, &updated.Archived,
	)
	if err != nil {
		return err
	}
	var optNames []string
	if updated.Type == fields.List || updated.Type == fields.MultiList {
		items, err := s.loadOptionsForField(r.Context(), s.DB, updated.Name, false, updated.ID)
		if err != nil {
			return err
		}
		for _, item := range items {
			optNames = append(optNames, item.Display)
		}
	}
	httpapi.JSON(w, http.StatusOK, updated.viewObject(optNames))
	return nil
}

func (s *Service) compatArchiveField(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customFieldId"))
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
	httpapi.JSON(w, http.StatusOK, map[string]bool{"success": true})
	return nil
}

func (s *Service) compatUnarchive(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	body, err := httpapi.Read[struct {
		CustomFields []int `json:"customFields"`
		Tab          int   `json:"tab"`
		Section      *int  `json:"section"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body.CustomFields) == 0 {
		return httpapi.Invalid(map[string]string{"customFields": "Choose at least one field."})
	}
	ids := slices.Clone(body.CustomFields)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	tabID := body.Tab
	if tabID < 1 {
		tabID = 1
	}
	secID := 1
	if body.Section != nil && *body.Section >= 1 {
		secID = *body.Section
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var found int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM custom_fields WHERE id = ANY($1)`, ids).Scan(&found); err != nil {
			return err
		}
		if found != len(ids) {
			return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
		}
		_, err := tx.Exec(r.Context(), `UPDATE custom_fields SET archived = false, tab_id = $2, section_id = $3 WHERE id = ANY($1)`, ids, tabID, secID)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]bool{"success": true})
	return nil
}

func (s *Service) resolveListFieldByID(ctx context.Context, id int) (fieldRow, error) {
	f, err := s.loadFieldByID(ctx, s.DB, id)
	if err == nil {
		return f, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return f, err
	}
	// Also allow managing list values on custom table columns of type list/multilist.
	err = s.DB.QueryRow(ctx, `SELECT id, table_id, alias, name, label, type, 'custom', 1, 1, required, sensitive, position, archived
		FROM custom_table_fields WHERE id = $1`, id).Scan(
		&f.ID, &f.TableID, &f.TableAlias, &f.Name, &f.Label, &f.Type, &f.Group, &f.TabID, &f.SectionID, &f.Required, &f.Sensitive, &f.Order, &f.Archived,
	)
	return f, err
}

func (s *Service) compatListValues(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	f, err := s.resolveListFieldByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	if f.Type != fields.List && f.Type != fields.MultiList {
		return httpapi.Fail(http.StatusBadRequest, "This custom field is not a list.")
	}
	vals, err := s.loadOptionsWithSource(r.Context(), s.DB, f.Name, true, f.ID, f.TableID, f.TableAlias)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"id":           strconv.Itoa(f.ID),
		"legacyId":     f.ID,
		"name":         f.Label,
		"type":         f.Type,
		"isEncrypted":  false,
		"isCalculated": false,
		"isRequired":   f.Required,
		"summarize":    "none",
		"values":       vals,
	})
	return nil
}

func (s *Service) compatAddListValue(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	id, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	f, err := s.resolveListFieldByID(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	if f.Type != fields.List && f.Type != fields.MultiList {
		return httpapi.Fail(http.StatusBadRequest, "This custom field is not a list.")
	}
	body, err := httpapi.Read[struct {
		Option *string  `json:"option"`
		Values []string `json:"values"`
	}](w, r)
	if err != nil {
		return err
	}
	single := body.Option != nil && len(body.Values) == 0
	toAdd := body.Values
	if body.Option != nil {
		toAdd = append([]string{*body.Option}, toAdd...)
	}
	if len(toAdd) == 0 {
		return httpapi.Invalid(map[string]string{"option": "It is missing."})
	}
	created := []listValueItem{}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		for _, raw := range toAdd {
			opt, prob := cleanOption(raw)
			if prob != "" {
				return httpapi.Invalid(map[string]string{"option": prob})
			}
			var optID int64
			if err := tx.QueryRow(r.Context(), `INSERT INTO list_options (list, name) VALUES ($1, $2) RETURNING id`, f.Name, opt).Scan(&optID); err != nil {
				return err
			}
			created = append(created, listValueItem{ID: strconv.FormatInt(optID, 10), LegacyID: optID, Display: opt})
		}
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "list_options_name_key" {
		return httpapi.Fail(http.StatusConflict, "The list already has this option.")
	}
	if err != nil {
		return err
	}
	if single && len(created) == 1 {
		httpapi.JSON(w, http.StatusCreated, created[0])
		return nil
	}
	httpapi.JSON(w, http.StatusCreated, created)
	return nil
}

func (s *Service) compatEditListValue(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	fieldID, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	valID, ok := httpapi.ParseID(r.PathValue("listValueId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no list value with this id.")
	}
	f, err := s.resolveListFieldByID(r.Context(), fieldID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	body, err := httpapi.Read[struct {
		Option string `json:"option"`
	}](w, r)
	if err != nil {
		return err
	}
	opt, prob := cleanOption(body.Option)
	if prob != "" {
		return httpapi.Invalid(map[string]string{"option": prob})
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE list_options SET name = $3 WHERE id = $1 AND list = $2`, valID, f.Name, opt)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "list_options_name_key" {
		return httpapi.Fail(http.StatusConflict, "The list already has this option.")
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no list value with this id.")
	}
	httpapi.JSON(w, http.StatusOK, listValueItem{ID: strconv.FormatInt(valID, 10), LegacyID: valID, Display: opt})
	return nil
}

func (s *Service) compatDeleteListValue(w http.ResponseWriter, r *http.Request, _ *access.Viewer) error {
	fieldID, ok := parsePositiveInt(r.PathValue("customFieldId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	valID, ok := httpapi.ParseID(r.PathValue("listValueId"))
	if !ok {
		return httpapi.Fail(http.StatusNotFound, "There is no list value with this id.")
	}
	f, err := s.resolveListFieldByID(r.Context(), fieldID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no custom field with this id.")
	}
	if err != nil {
		return err
	}
	// Archive rather than delete so existing employee values keep their option label.
	tag, err := s.DB.Exec(r.Context(), `UPDATE list_options SET archived = true, archived_at = coalesce(archived_at, now()) WHERE id = $1 AND list = $2`, valID, f.Name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There is no list value with this id.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
