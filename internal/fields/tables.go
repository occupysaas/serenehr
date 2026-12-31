package fields

import "strconv"

// Table kinds.
const (
	// History tables have dated rows where each row counts from its day until the next one.
	HistoryTable = "history"
	// Grid tables have undated item rows (e.g. certifications, equipment, languages).
	GridTable = "grid"
)

// Table is a table of rows about employees: either dated history rows or undated grid rows.
type Table struct {
	// ID is 0 for standard tables and >= 10000 for custom tables.
	ID int
	// Name is the canonical alias (e.g. "jobInfo" or "custom_table_certifications").
	Name string
	// Label is the display title for custom tables.
	Label string
	// Kind is HistoryTable ("history") or GridTable ("grid"). Standard tables are HistoryTable.
	Kind string
	// SQL is the table, and Alias what From calls its row of today (standard tables only).
	SQL, Alias string
	// Custom is true for company-defined tables stored in custom_table_rows.
	Custom        bool
	Archived      bool
	TabID         int
	SortDirection string
	AllowEdits    bool
	Order         int
	// Columns are the active columns of a row, with names shorter than the canonical field names.
	Columns []Column
	// AllColumns holds both active and archived columns (for custom tables), used to check
	// access on historical `before` snapshots without leaking archived sensitive columns.
	AllColumns []Column
}

// IsGrid says whether rows of this table are undated items rather than dated history.
func (t *Table) IsGrid() bool { return t.Kind == GridTable }

// Column is one value of a row. Access to it is access to its field.
type Column struct {
	Name  string
	Field *Field
}

var (
	job    = &Table{Name: "jobInfo", Kind: HistoryTable, SQL: "job_rows", Alias: "job"}
	pay    = &Table{Name: "compensation", Kind: HistoryTable, SQL: "pay_rows", Alias: "pay"}
	status = &Table{Name: "employmentStatus", Kind: HistoryTable, SQL: "status_rows", Alias: "status"}
	week   = &Table{Name: "workWeek", Kind: HistoryTable, SQL: "week_rows", Alias: "week"}
)

// Tables lists the standard tables with dated rows, in the order that the interface shows them.
var Tables = []*Table{job, pay, status, week}

func init() {
	columns := func(t *Table, names ...string) {
		for i := 0; i < len(names); i += 2 {
			t.Columns = append(t.Columns, Column{Name: names[i], Field: Find(names[i+1])})
		}
	}
	columns(job, "jobTitle", "jobTitle", "department", "department", "division", "division", "location", "location", "reportsTo", "supervisor")
	columns(pay, "rate", "payRate", "type", "payType", "paidPer", "paidPer", "exempt", "exempt", "reason", "compensationChangeReason", "comment", "compensationComment")
	columns(status, "employmentStatus", "employmentHistoryStatus", "terminationType", "terminationType", "terminationReason", "terminationReason", "comment", "employmentStatusComment")
	columns(week, "hours", "workWeek")
}

// FindTable returns the standard table with this name, or nil.
// Request handlers should use v.Catalog.FindTable(name) to include custom tables.
func FindTable(name string) *Table {
	for _, t := range Tables {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// Find returns the column with this name, or whose field has it. Or nil.
func (t *Table) Find(name string) *Column {
	for i := range t.Columns {
		if t.Columns[i].Name == name || t.Columns[i].Field.Name == name || strconv.Itoa(t.Columns[i].Field.ID) == name {
			return &t.Columns[i]
		}
	}
	for i := range t.Columns {
		if f := Find(name); f != nil && t.Columns[i].Field == f {
			return &t.Columns[i]
		}
	}
	return nil
}

// From reads employees as e, with the standard history rows that count on the day $1. Select needs it.
var From = func() string {
	from := "employees e"
	for _, t := range Tables {
		from += " LEFT JOIN LATERAL (SELECT * FROM " + t.SQL + " r WHERE r.employee_id = e.id AND r.starts <= $1::date" +
			" ORDER BY r.starts DESC, r.id DESC LIMIT 1) " + t.Alias + " ON true"
	}
	return from
}()
