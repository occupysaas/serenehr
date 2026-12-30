// Package fields is the catalog of what SereneHR keeps about an employee. The API, the
// interface and the access rule all use the same names from here.
package fields

import (
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Types of fields.
const (
	Text  = "text"
	Email = "email"
	Phone = "phone"
	Date  = "date"
	List  = "list"
	URL   = "url"
	// Money is an amount with its currency, such as 52000.00 USD.
	Money = "money"
	// Person is another employee.
	Person = "person"
	// Week is hours for each weekday: see Hours.
	Week = "week"
)

// Field is one thing that is known about an employee.
type Field struct {
	// ID never changes and is never used again.
	ID int
	// Name is the one in "get employee", and Also are the other names that BambooHR's API
	// has for it. Access is given to Name.
	Name string
	Also []string
	// Label is the English name that programs see. The interface has its own.
	Label string
	Type  string
	Group string
	// Column is where it is kept in employees, for a field that can be written.
	Column string
	// SQL reads it as text, from employees as e, for a field that is made of others.
	SQL string
	// Table is the table with dated rows that the field is in, if it is in one. Its value is
	// the one from the row that counts today.
	Table *Table
	// List says that the options of a List are the company's own. They are in list_options
	// under Name.
	List bool
	// Needs are the fields that SQL reads. Whoever may not see one can't see this.
	Needs    []string
	Options  []string
	Required bool
	Max      int
	// Separate says that it can be changed, but with an operation of its own.
	Separate bool
	// Sensitive says that the log notes who opened it: pay, and what is private about a person.
	Sensitive bool
}

// Writable says whether it can be changed.
func (f *Field) Writable() bool { return f.Column != "" }

// Askable says whether people can ask to change it in their own record. What has a history
// isn't, such as the job and pay.
func (f *Field) Askable() bool { return f.Writable() && f.Table == nil }

// alias is what the field's table is called in From.
func (f *Field) alias() string {
	if f.Table != nil {
		return f.Table.Alias
	}
	return "e"
}

// Select is the SQL expression that reads the field as text.
func (f *Field) Select() string {
	if f.SQL != "" {
		return f.SQL
	}
	column := f.alias() + "." + f.Column
	switch {
	case f.Type == Date:
		return "to_char(" + column + ", 'YYYY-MM-DD')"
	case f.List:
		return "(SELECT o.name FROM list_options o WHERE o.id = " + column + ")"
	case f.Type == Money:
		return column + "::text || ' ' || " + f.alias() + ".currency"
	case f.Type == Person:
		return "(SELECT coalesce(m.preferred_name, m.first_name) || ' ' || m.last_name FROM employees m WHERE m.id = " + column + ")"
	default:
		return column
	}
}

// Names of employees start with the preferred one.
const displayName = "coalesce(e.preferred_name, e.first_name) || ' ' || e.last_name"

// All lists the standard fields, in the order that the interface shows them.
var All = []*Field{
	{ID: 1, Name: "firstName", Label: "First Name", Type: Text, Group: "name", Column: "first_name", Required: true, Max: 100},
	{ID: 2, Name: "middleName", Label: "Middle Name", Type: Text, Group: "name", Column: "middle_name", Max: 100},
	{ID: 3, Name: "lastName", Label: "Last Name", Type: Text, Group: "name", Column: "last_name", Required: true, Max: 100},
	{ID: 4, Name: "preferredName", Also: []string{"nickName"}, Label: "Preferred Name", Type: Text, Group: "name", Column: "preferred_name", Max: 100},
	{ID: 5, Name: "pronouns", Label: "Pronouns", Type: Text, Group: "name", Column: "pronouns", Max: 50},
	{ID: 6, Name: "displayName", Also: []string{"employeeName"}, Label: "Display Name", Type: Text, Group: "name", SQL: displayName, Needs: []string{"firstName", "lastName", "preferredName"}},

	{ID: 7, Name: "photoUrl", Label: "Photo", Type: URL, Group: "name", Separate: true,
		SQL: "(SELECT '/api/v1/employees/' || p.employee_id || '/photo/medium?v=' || p.version FROM photos p WHERE p.employee_id = e.id AND p.size = 'medium')"},

	{ID: 10, Name: "employeeNumber", Label: "Employee #", Type: Text, Group: "employment", Column: "employee_number", Max: 50},
	{ID: 11, Name: "status", Label: "Status", Type: List, Group: "employment", Options: []string{"Active", "Inactive"},
		SQL: "CASE WHEN (SELECT o.ends FROM list_options o WHERE o.id = status.status_id) THEN 'Inactive' ELSE 'Active' END"},
	{ID: 12, Name: "hireDate", Label: "Hire Date", Type: Date, Group: "employment", Column: "hire_date"},
	{ID: 13, Name: "originalHireDate", Label: "Original Hire Date", Type: Date, Group: "employment", Column: "original_hire_date"},

	{ID: 14, Name: "terminationDate", Label: "Termination Date", Type: Date, Group: "employment",
		SQL: "(SELECT to_char(status.starts, 'YYYY-MM-DD') FROM list_options o WHERE o.id = status.status_id AND o.ends)", Needs: []string{"employmentHistoryStatus"}},

	{ID: 20, Name: "workEmail", Label: "Work Email", Type: Email, Group: "contact", Column: "work_email", Max: 254},
	{ID: 21, Name: "workPhone", Label: "Work Phone", Type: Phone, Group: "contact", Column: "work_phone", Max: 50},
	{ID: 22, Name: "workPhoneExtension", Label: "Work Ext.", Type: Text, Group: "contact", Column: "work_extension", Max: 20},
	{ID: 23, Name: "mobilePhone", Label: "Mobile Phone", Type: Phone, Group: "contact", Column: "mobile_phone", Max: 50},
	{ID: 24, Name: "homePhone", Label: "Home Phone", Type: Phone, Group: "contact", Column: "home_phone", Max: 50},
	{ID: 25, Name: "homeEmail", Label: "Home Email", Type: Email, Group: "contact", Column: "home_email", Max: 254},
	{ID: 26, Name: "bestEmail", Label: "Best Email", Type: Email, Group: "contact", SQL: "coalesce(e.work_email, e.home_email)", Needs: []string{"workEmail", "homeEmail"}},
	{ID: 27, Name: "linkedinUrl", Also: []string{"linkedIn"}, Label: "LinkedIn URL", Type: URL, Group: "contact", Column: "linkedin_url", Max: 300},

	{ID: 30, Name: "birthDate", Also: []string{"dateOfBirth"}, Label: "Birth Date", Type: Date, Group: "personal", Column: "birth_date", Sensitive: true},
	{ID: 31, Name: "gender", Label: "Gender", Type: List, Group: "personal", Column: "gender", Options: []string{"Male", "Female", "Non-Binary"}, Sensitive: true},
	{ID: 32, Name: "marital", Also: []string{"maritalStatus"}, Label: "Marital Status", Type: List, Group: "personal", Column: "marital_status", Options: []string{"Single", "Married", "Domestic Partnership", "Separated", "Divorced", "Widowed"}, Sensitive: true},

	{ID: 40, Name: "address1", Also: []string{"addressLine1"}, Label: "Address Line 1", Type: Text, Group: "address", Column: "address1", Max: 200, Sensitive: true},
	{ID: 41, Name: "address2", Also: []string{"addressLine2"}, Label: "Address Line 2", Type: Text, Group: "address", Column: "address2", Max: 200, Sensitive: true},
	{ID: 42, Name: "city", Label: "City", Type: Text, Group: "address", Column: "city", Max: 100, Sensitive: true},
	{ID: 43, Name: "state", Label: "State", Type: Text, Group: "address", Column: "state", Max: 100, Sensitive: true},
	{ID: 44, Name: "zipcode", Label: "ZIP Code", Type: Text, Group: "address", Column: "zipcode", Max: 20, Sensitive: true},
	{ID: 45, Name: "country", Label: "Country", Type: Text, Group: "address", Column: "country", Max: 100, Sensitive: true},

	{ID: 50, Name: "jobTitle", Also: []string{"jobTitleName"}, Label: "Job Title", Type: List, List: true, Table: job, Column: "job_title_id"},
	{ID: 51, Name: "department", Also: []string{"departmentName"}, Label: "Department", Type: List, List: true, Table: job, Column: "department_id"},
	{ID: 52, Name: "division", Also: []string{"divisionName"}, Label: "Division", Type: List, List: true, Table: job, Column: "division_id"},
	{ID: 53, Name: "location", Also: []string{"locationName"}, Label: "Location", Type: List, List: true, Table: job, Column: "location_id"},
	{ID: 54, Name: "supervisor", Also: []string{"reportsTo", "reportsToName"}, Label: "Reporting to", Type: Person, Table: job, Column: "manager_id"},
	{ID: 55, Name: "supervisorEid", Also: []string{"supervisorId", "reportsToId"}, Label: "Supervisor EID", Type: Text, SQL: "job.manager_id::text", Needs: []string{"supervisor"}},
	{ID: 56, Name: "jobInformationEffectiveDate", Label: "Job Information: Effective Date", Type: Date, SQL: "to_char(job.starts, 'YYYY-MM-DD')", Needs: []string{"jobTitle"}},

	{ID: 60, Name: "payRate", Label: "Pay Rate", Type: Money, Table: pay, Column: "rate", Required: true, Sensitive: true},
	{ID: 61, Name: "payType", Label: "Pay Type", Type: List, Table: pay, Column: "type", Required: true, Options: []string{"Salary", "Hourly", "Commission"}, Sensitive: true},
	{ID: 62, Name: "paidPer", Also: []string{"payPer"}, Label: "Paid per", Type: List, Table: pay, Column: "paid_per", Required: true, Options: []string{"Hour", "Day", "Week", "Month", "Quarter", "Year", "PayPeriod", "Piece"}, Sensitive: true},
	{ID: 63, Name: "exempt", Label: "Overtime Status", Type: List, Table: pay, Column: "exempt", Options: []string{"Exempt", "Non-exempt"}, Sensitive: true},
	{ID: 64, Name: "compensationChangeReason", Label: "Compensation Change Reason", Type: List, List: true, Table: pay, Column: "reason_id", Sensitive: true},
	{ID: 65, Name: "compensationComment", Label: "Compensation Change Comment", Type: Text, Table: pay, Column: "comment", Max: 1000, Sensitive: true},
	{ID: 66, Name: "compensationEffectiveDate", Label: "Compensation: Effective Date", Type: Date, SQL: "to_char(pay.starts, 'YYYY-MM-DD')", Needs: []string{"payRate"}, Sensitive: true},

	{ID: 70, Name: "employmentHistoryStatus", Also: []string{"employmentStatus", "employmentStatusName"}, Label: "Employment Status", Type: List, List: true, Table: status, Column: "status_id", Required: true},
	{ID: 71, Name: "terminationType", Label: "Termination Type", Type: List, Table: status, Column: "termination_type", Options: []string{"Voluntary", "Involuntary", "Other"}},
	{ID: 72, Name: "terminationReason", Label: "Termination Reason", Type: List, List: true, Table: status, Column: "termination_reason_id"},
	{ID: 73, Name: "employmentStatusComment", Label: "Employment Status Comment", Type: Text, Table: status, Column: "comment", Max: 1000},
	{ID: 74, Name: "employmentStatusEffectiveDate", Label: "Employment Status: Effective Date", Type: Date, SQL: "to_char(status.starts, 'YYYY-MM-DD')", Needs: []string{"employmentHistoryStatus"}},

	{ID: 80, Name: "workWeek", Label: "Work Week", Type: Week, Table: week, Column: "hours", Required: true},
}

var byName = func() map[string]*Field {
	all := map[string]*Field{}
	for _, f := range All {
		for _, name := range append([]string{f.Name, strconv.Itoa(f.ID)}, f.Also...) {
			if all[name] != nil {
				panic("two fields are called " + name)
			}
			all[name] = f
		}
	}
	return all
}()

// Find returns the field with this name, other name or id, or nil.
func Find(name string) *Field { return byName[name] }

// Clean checks a value for f and returns it as it is kept. nil is no value.
func (f *Field) Clean(value *string) (*string, string) {
	text := ""
	if value != nil {
		text = strings.TrimSpace(*value)
	}
	if text == "" {
		if f.Required {
			return nil, "It can't be empty."
		}
		return nil, ""
	}
	if f.Max > 0 && utf8.RuneCountInString(text) > f.Max {
		return nil, "It can have at most " + strconv.Itoa(f.Max) + " characters."
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return nil, "It has characters that can't be used."
	}
	switch f.Type {
	case Email:
		if a, err := mail.ParseAddress(text); err != nil || a.Address != text {
			return nil, "It must be an email address."
		}
	case Date:
		if !ValidDate(text) {
			return nil, "It must be a date such as 2026-12-31."
		}
	case List:
		at := slices.IndexFunc(f.Options, func(o string) bool { return strings.EqualFold(o, text) })
		if at < 0 {
			return nil, "It must be one of: " + strings.Join(f.Options, ", ") + "."
		}
		text = f.Options[at]
	case Week:
		week, ok := ParseWeek(text)
		if !ok {
			return nil, "It must be hours from Monday to Sunday, such as 8,8,8,8,8,0,0."
		}
		text = week.String()
	case URL:
		// It becomes a link, so nothing but a web address.
		if u, err := url.Parse(text); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			return nil, "It must be a web address that starts with https://."
		}
	}
	return &text, ""
}

// ValidDate says whether text is a day like 2026-12-31, in years that HR data has.
func ValidDate(text string) bool {
	day, err := time.Parse(time.DateOnly, text)
	return err == nil && day.Year() >= 1900 && day.Year() <= 2200
}
