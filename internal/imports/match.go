package imports

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/web/src/locales"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// What a column can be matched with, besides the names of fields.
const (
	jobDate    = "jobDate"
	payDate    = "payDate"
	statusDate = "statusDate"
	manager    = "manager"
)

// ours are the targets for fields that can't be written under their own name.
var ours = map[string]string{
	"supervisor":                    manager,
	"supervisorEid":                 manager,
	"jobInformationEffectiveDate":   jobDate,
	"compensationEffectiveDate":     payDate,
	"employmentStatusEffectiveDate": statusDate,
}

// target is what a column with this field in it is matched with, or "".
func target(f *fields.Field) string {
	switch {
	case ours[f.Name] != "":
		return ours[f.Name]
	case f.Name == "status", f.Name == "terminationDate", f.Writable() && (!f.Custom || f.Table == nil):
		return f.Name
	}
	return ""
}

// plain is a name without case, accents and punctuation. "#" stays, as the word that it is.
func plain(name string) string {
	name = norm.NFKD.String(cases.Fold().String(strings.ReplaceAll(name, "#", " number ")))
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, name)
}

// namesOf are the plain names that a standard field has in the API and in each language.
var namesOf = sync.OnceValue(func() map[*fields.Field][]string {
	all := map[*fields.Field][]string{}
	for _, f := range fields.All {
		names := append([]string{f.Name, f.Label}, f.Also...)
		for _, l := range locales.Languages() {
			names = append(names, mail.Translate(l.Code, "field."+f.Name))
		}
		for _, name := range names {
			all[f] = append(all[f], plain(name))
		}
	}
	return all
})

// suggest gives each column a target, or "". earlier has what columns were matched with in an
// earlier import. No target is given twice.
func suggest(cat *fields.Catalog, header []string, earlier map[string]string) []string {
	return suggestAmong(cat.All(), header, earlier)
}

func suggestAmong(all []*fields.Field, header []string, earlier map[string]string) []string {
	targets := map[string]bool{}
	byName := map[string][]string{}
	for _, f := range all {
		to := target(f)
		if to == "" {
			continue
		}
		targets[to] = true
		if f.Name == "supervisorEid" {
			continue
		}
		names := namesOf()[f]
		if f.Custom {
			names = []string{plain(f.Name), plain(f.Label)}
		}
		for _, name := range names {
			if !slices.Contains(byName[name], to) {
				byName[name] = append(byName[name], to)
			}
		}
	}
	// A name that is there twice, such as "Comment", doesn't say which one was which before.
	times := map[string]int{}
	for _, name := range header {
		times[plain(name)]++
	}
	before := map[string]string{}
	for name, to := range earlier {
		if targets[to] && times[plain(name)] == 1 {
			before[plain(name)] = to
		}
	}

	found := make([]string, len(header))
	used := map[string]bool{}
	give := func(options func(name string) []string) {
		for i, name := range header {
			name = plain(name)
			if found[i] != "" || name == "" {
				continue
			}
			for _, to := range options(name) {
				if to != "" && !used[to] {
					found[i], used[to] = to, true
					break
				}
			}
		}
	}
	give(func(name string) []string { return []string{before[name]} })
	give(func(name string) []string { return byName[name] })
	// The number of a manager comes last: in our own reports it isn't the employee number.
	id := namesOf()[fields.Find("supervisorEid")]
	give(func(name string) []string {
		if slices.Contains(id, name) {
			return []string{manager}
		}
		return nil
	})
	return found
}

// choiceNames are what our own reports call a choice that we have words for, in lower case.
func choiceNames(name string) []string {
	key := "choice." + notInKeys.ReplaceAllString(name, "")
	all := []string{strings.ToLower(name)}
	for _, l := range locales.Languages() {
		if text := strings.ToLower(mail.Translate(l.Code, key)); text != "" && !slices.Contains(all, text) {
			all = append(all, text)
		}
	}
	return all
}

var notInKeys = regexp.MustCompile(`\W`)
