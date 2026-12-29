package fields

// Table is a table with dated rows about employees: each row counts from its day until the
// next one.
type Table struct {
	// Name is the one in BambooHR's API.
	Name string
	// SQL is the table, and Alias what From calls its row of today.
	SQL, Alias string
	// Columns are the names of a row, which are shorter than the names of the fields.
	Columns []Column
}

// Column is one value of a row. Access to it is access to its field.
type Column struct {
	Name  string
	Field *Field
}

var (
	job    = &Table{Name: "jobInfo", SQL: "job_rows", Alias: "job"}
	pay    = &Table{Name: "compensation", SQL: "pay_rows", Alias: "pay"}
	status = &Table{Name: "employmentStatus", SQL: "status_rows", Alias: "status"}
	week   = &Table{Name: "workWeek", SQL: "week_rows", Alias: "week"}
)

// Tables lists the tables with dated rows, in the order that the interface shows them.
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

// FindTable returns the table with this name, or nil.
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
		if t.Columns[i].Name == name {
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

// From reads employees as e, with the rows that count on the day $1. Select needs it.
var From = func() string {
	from := "employees e"
	for _, t := range Tables {
		from += " LEFT JOIN LATERAL (SELECT * FROM " + t.SQL + " r WHERE r.employee_id = e.id AND r.starts <= $1::date" +
			" ORDER BY r.starts DESC, r.id DESC LIMIT 1) " + t.Alias + " ON true"
	}
	return from
}()
