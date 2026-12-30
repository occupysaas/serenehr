package reports

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	"github.com/occupysaas/serenehr/internal/mail"
)

// mostExported is how many people a file can have.
const mostExported = 10_000

// harmless keeps a spreadsheet from running a value as a formula. Anyone can choose their own
// preferred name, and HR opens the file.
func harmless(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", []rune(text)[0]) {
		return "'" + text
	}
	return text
}

var notInKeys = regexp.MustCompile(`\W`)

// words is a value as the interface shows it. Those from our own lists are translated.
func words(language string, f *fields.Field, value string) string {
	if f.Type == fields.List {
		if text := mail.Translate(language, "choice."+notInKeys.ReplaceAllString(value, "")); text != "" {
			return text
		}
	}
	return value
}

func (s *Service) export(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadKnown[struct {
		Choices  Choices `json:"choices"`
		Language string  `json:"language"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := body.Choices.check(v.Today)
	if !mail.Known(body.Language) {
		wrong["language"] = "It must be a language of the interface, such as en."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	found, err := s.run(r.Context(), v, &body.Choices)
	if err != nil {
		return err
	}
	if len(found.people) > mostExported {
		return httpapi.Fail(http.StatusRequestEntityTooLarge, fmt.Sprintf("A file can have at most %d people.", mostExported))
	}

	// The mark tells Excel that it is UTF-8.
	file := bytes.NewBufferString("\ufeff")
	lines := csv.NewWriter(file)
	lines.UseCRLF = true
	var line []string
	for _, f := range found.fields {
		name := mail.Translate(body.Language, "field."+f.Name)
		line = append(line, harmless(name))
		if f.Type == fields.Money {
			line = append(line, harmless(strings.ReplaceAll(mail.Translate(body.Language, "reports.currency"), "{name}", name)))
		}
	}
	_ = lines.Write(line)
	hidden := mail.Translate(body.Language, "reports.hidden")
	for i := range found.people {
		p := &found.people[i]
		line = line[:0]
		for _, f := range found.fields {
			text := value(p.Values[f.Name])
			amount, currency, _ := strings.Cut(text, " ")
			if p.Can(f) < access.View {
				text, amount, currency = hidden, hidden, hidden
			}
			if f.Type == fields.Money {
				line = append(line, amount, currency)
			} else {
				line = append(line, harmless(words(body.Language, f, text)))
			}
		}
		_ = lines.Write(line)
	}
	lines.Flush()
	if err := lines.Error(); err != nil {
		return err
	}

	// Without the entries there must be no file.
	if err := s.note(r.Context(), v, found.people, found.opened); err != nil {
		return err
	}
	ids, names := []int64{}, []string{}
	for _, p := range found.people {
		ids = append(ids, p.ID)
	}
	for _, f := range found.opened {
		names = append(names, f.Name)
	}
	slices.Sort(ids)
	slices.Sort(names)
	if _, err := s.DB.Exec(r.Context(), "INSERT INTO log (user_id, action, subject, employees, fields) VALUES ($1, 'export', '', $2, $3)", v.User.ID, ids, names); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="list.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(file.Bytes())
	return nil
}
