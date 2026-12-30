package fields

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Querier is a pool or transaction that can load custom definitions.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Catalog is an immutable per-request snapshot of standard and company-defined fields and tables.
// Loaded fresh per request so multiple servers sharing one database see additions, edits and
// archives immediately on the next request.
type Catalog struct {
	all         []*Field // active standard + active custom standalone fields (in display order)
	allWithArch []*Field // includes archived custom fields and custom table fields for audit labels
	tables      []*Table // active standard + active custom tables
	allTables   []*Table // includes archived custom tables for audit labels

	byName         map[string]*Field
	byNameArchived map[string]*Field
	byID           map[int]*Field
	tablesByName   map[string]*Table
	tablesByID     map[int]*Table
}

var standardCatalog = buildCatalog(nil, nil)

// Standard returns a Catalog containing only the built-in standard fields and tables.
func Standard() *Catalog { return standardCatalog }

// Load reads active and archived custom fields and tables from db and merges them with the
// standard catalog into a fresh snapshot for this request.
func Load(ctx context.Context, db Querier) (*Catalog, error) {
	if db == nil {
		return standardCatalog, nil
	}
	rows, err := db.Query(ctx, `SELECT id, name, label, type, section_group, tab_id, section_id, required, sensitive, position, archived
		FROM custom_fields ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	var customFields []*Field
	for rows.Next() {
		f := &Field{Custom: true}
		if err := rows.Scan(&f.ID, &f.Name, &f.Label, &f.Type, &f.Group, &f.TabID, &f.SectionID, &f.Required, &f.Sensitive, &f.Order, &f.Archived); err != nil {
			rows.Close()
			return nil, err
		}
		f.List = f.IsList()
		customFields = append(customFields, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tRows, err := db.Query(ctx, `SELECT id, name, label, kind, tab_id, sort_direction, allow_edits, position, archived
		FROM custom_tables ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	var customTables []*Table
	tableByID := map[int]*Table{}
	for tRows.Next() {
		t := &Table{Custom: true}
		if err := tRows.Scan(&t.ID, &t.Name, &t.Label, &t.Kind, &t.TabID, &t.SortDirection, &t.AllowEdits, &t.Order, &t.Archived); err != nil {
			tRows.Close()
			return nil, err
		}
		customTables = append(customTables, t)
		tableByID[t.ID] = t
	}
	if err := tRows.Err(); err != nil {
		return nil, err
	}

	if len(customTables) > 0 {
		cRows, err := db.Query(ctx, `SELECT id, table_id, name, alias, label, type, required, sensitive, sort_field, display, summarize, position, archived
			FROM custom_table_fields ORDER BY table_id, position, id`)
		if err != nil {
			return nil, err
		}
		for cRows.Next() {
			var tableID int
			var colAlias string
			f := &Field{Custom: true}
			if err := cRows.Scan(&f.ID, &tableID, &f.Name, &colAlias, &f.Label, &f.Type, &f.Required, &f.Sensitive, &f.SortField, &f.Display, &f.Summarize, &f.Order, &f.Archived); err != nil {
				cRows.Close()
				return nil, err
			}
			f.List = f.IsList()
			if t := tableByID[tableID]; t != nil {
				f.Table = t
				col := Column{Name: colAlias, Field: f}
				t.AllColumns = append(t.AllColumns, col)
				if !f.Archived {
					t.Columns = append(t.Columns, col)
				}
				customFields = append(customFields, f)
			}
		}
		if err := cRows.Err(); err != nil {
			return nil, err
		}
	}

	return buildCatalog(customFields, customTables), nil
}

func buildCatalog(customFields []*Field, customTables []*Table) *Catalog {
	c := &Catalog{
		byName:         map[string]*Field{},
		byNameArchived: map[string]*Field{},
		byID:           map[int]*Field{},
		tablesByName:   map[string]*Table{},
		tablesByID:     map[int]*Table{},
	}
	for _, f := range All {
		c.all = append(c.all, f)
		c.allWithArch = append(c.allWithArch, f)
		c.byID[f.ID] = f
		for _, name := range append([]string{f.Name, strconv.Itoa(f.ID)}, f.Also...) {
			c.byName[name] = f
			c.byNameArchived[name] = f
		}
	}
	for _, t := range Tables {
		c.tables = append(c.tables, t)
		c.allTables = append(c.allTables, t)
		c.tablesByName[t.Name] = t
	}
	for _, t := range customTables {
		c.allTables = append(c.allTables, t)
		c.tablesByID[t.ID] = t
		if !t.Archived {
			c.tables = append(c.tables, t)
			c.tablesByName[t.Name] = t
		}
	}
	for _, f := range customFields {
		c.allWithArch = append(c.allWithArch, f)
		c.byID[f.ID] = f
		c.byNameArchived[f.Name] = f
		c.byNameArchived[strconv.Itoa(f.ID)] = f
		if !f.Archived && (f.Table == nil || !f.Table.Archived) {
			if f.Table == nil {
				c.all = append(c.all, f)
			}
			c.byName[f.Name] = f
			c.byName[strconv.Itoa(f.ID)] = f
		}
	}
	return c
}

// All returns active standard fields plus active standalone custom fields in display order.
func (c *Catalog) All() []*Field {
	if c == nil {
		return standardCatalog.all
	}
	return c.all
}

// AllIncludingArchived returns every standard and custom field (including table columns and
// archived fields), for audit log label resolution.
func (c *Catalog) AllIncludingArchived() []*Field {
	if c == nil {
		return standardCatalog.allWithArch
	}
	return c.allWithArch
}

// Find returns the active field with this name, alias or numeric ID, or nil.
func (c *Catalog) Find(name string) *Field {
	if c == nil {
		return standardCatalog.byName[name]
	}
	return c.byName[name]
}

// FindAny returns an active or archived field by name or ID, for audit log lookups.
func (c *Catalog) FindAny(name string) *Field {
	if c == nil {
		return standardCatalog.byNameArchived[name]
	}
	return c.byNameArchived[name]
}

// FindID returns an active or archived field by its numeric ID, or nil.
func (c *Catalog) FindID(id int) *Field {
	if c == nil {
		return standardCatalog.byID[id]
	}
	return c.byID[id]
}

// Tables returns active standard tables plus active custom tables in display order.
func (c *Catalog) Tables() []*Table {
	if c == nil {
		return standardCatalog.tables
	}
	return c.tables
}

// AllTables returns all standard and custom tables including archived ones.
func (c *Catalog) AllTables() []*Table {
	if c == nil {
		return standardCatalog.allTables
	}
	return c.allTables
}

// FindTable returns the active table with this canonical name or numeric ID string, or nil.
func (c *Catalog) FindTable(name string) *Table {
	if c == nil {
		return standardCatalog.tablesByName[name]
	}
	if t := c.tablesByName[name]; t != nil {
		return t
	}
	if id, err := strconv.Atoi(name); err == nil {
		if t := c.tablesByID[id]; t != nil && !t.Archived {
			return t
		}
	}
	return nil
}

// FindTableByNameAny returns any standard or custom table (including archived) by name.
func (c *Catalog) FindTableByNameAny(name string) *Table {
	for _, t := range c.AllTables() {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// ForAccess returns every active field that access can be granted on (standard fields without
// Needs, active standalone custom fields, active custom table columns, and SeparateAccess).
func (c *Catalog) ForAccess() []*Field {
	if c == nil {
		return standardCatalog.ForAccess()
	}
	var out []*Field
	for _, f := range c.all {
		if len(f.Needs) == 0 {
			out = append(out, f)
		}
	}
	for _, t := range c.tables {
		if !t.Custom {
			continue
		}
		for _, col := range t.Columns {
			out = append(out, col.Field)
		}
	}
	return append(out, SeparateAccess...)
}

// ArchivedNames returns the canonical names of archived custom fields, columns of archived
// custom tables, and archived columns of active custom tables so role saves preserve their grants.
func (c *Catalog) ArchivedNames() []string {
	if c == nil {
		return nil
	}
	var names []string
	for _, f := range c.allWithArch {
		if f.Custom && (f.Archived || (f.Table != nil && f.Table.Archived)) {
			names = append(names, f.Name)
		}
	}
	return names
}
