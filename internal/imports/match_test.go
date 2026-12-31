package imports

import (
	"slices"
	"testing"

	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/web/src/locales"
)

// targetOf is what a column with one of f's names is matched with.
func targetOf(f *fields.Field) string {
	switch f.Name {
	case "supervisor":
		return "manager"
	case "supervisorEid":
		return "" // The id in our own exports isn't an employee number.
	case "jobInformationEffectiveDate":
		return "jobDate"
	case "compensationEffectiveDate":
		return "payDate"
	case "employmentStatusEffectiveDate":
		return "statusDate"
	}
	return f.Name
}

func TestSuggest(t *testing.T) {
	t.Parallel()
	cat := fields.Standard()
	for _, f := range fields.All {
		if !f.Writable() && targetOf(f) == f.Name && f.Name != "status" && f.Name != "terminationDate" {
			if got := suggest(cat, []string{f.Label}, nil); got[0] != "" {
				t.Errorf("%s can't be written, but %q was suggested", f.Name, got[0])
			}
			continue
		}
		names := append([]string{f.Name, f.Label}, f.Also...)
		for _, l := range locales.Languages() {
			names = append(names, mail.Translate(l.Code, "field."+f.Name))
		}
		for _, name := range names {
			got := suggest(cat, []string{name}, nil)[0]
			// Two fields are a "Comment". The first one is suggested.
			if got != targetOf(f) && !(f.Name == "employmentStatusComment" && got == "compensationComment") {
				t.Errorf("%q became %q, want %q", name, got, targetOf(f))
			}
		}
	}

	custom := &fields.Field{ID: 10001, Name: "custom_shirt_size", Label: "Größe des T-Shirts", Type: fields.Text, Custom: true}
	all := cat.All()
	withCustom := append(slices.Clone(all), custom)
	for _, c := range []struct {
		name    string
		all     []*fields.Field
		header  []string
		earlier map[string]string
		want    []string
	}{
		{"BambooHR's names", all, []string{"Employee #", "Reports To", "nickName", "Work Ext."}, nil, []string{"employeeNumber", "manager", "preferredName", "workPhoneExtension"}},
		{"case, accents, punctuation", all, []string{"EMPLOYEE_NUMBER", " prenom ", "work e-mail", "Fuhrungskraft"}, nil, []string{"employeeNumber", "firstName", "workEmail", "manager"}},
		{"a name isn't a number", all, []string{"Employee", "", "#"}, nil, []string{"", "", ""}},
		{"a custom field", withCustom, []string{"GROSSE DES T SHIRTS", "custom_shirt_size"}, nil, []string{"custom_shirt_size", ""}},
		{"the first column wins", all, []string{"First name", "Vorname", "City"}, nil, []string{"firstName", "", "city"}},
		{"both comments", all, []string{"Comment", "Comment", "Comment"}, nil, []string{"compensationComment", "employmentStatusComment", ""}},
		{"a manager's name before the id", all, []string{"supervisorEid", "Supervisor EID", "Manager"}, nil, []string{"", "", "manager"}},
		{"only the id", all, []string{"supervisorEid"}, nil, []string{""}},
		{"an earlier choice", all, []string{"Code", "Employee #", "city"}, map[string]string{"code": "employeeNumber", "City": "state"}, []string{"employeeNumber", "", "state"}},
		{"an earlier choice that is gone", all, []string{"City", "Size"}, map[string]string{"City": "custom_gone", "Size": "photoUrl"}, []string{"city", ""}},
	} {
		if got := suggestAmong(c.all, c.header, c.earlier); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
