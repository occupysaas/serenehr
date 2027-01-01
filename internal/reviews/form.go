package reviews

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	longName        = 200
	longQuestion    = 1000
	longExplanation = 2000
	mostQuestions   = 30
	fewestLevels    = 3
	mostLevels      = 5
)

// question is for the person ("self"), the "manager" or "both", and is answered with "text" or
// the "scale".
type question struct {
	// ID is only in a form that somebody writes in.
	ID          string `json:"id,omitempty"`
	Text        string `json:"text"`
	Explanation string `json:"explanation"`
	Required    bool   `json:"required"`
	Asks        string `json:"asks"`
	Kind        string `json:"kind"`
}

type level struct {
	Name        string `json:"name"`
	Explanation string `json:"explanation"`
}

// form is what is asked in a round. Levels go from lowest to highest.
type form struct {
	Questions []question `json:"questions"`
	Levels    []level    `json:"levels"`
	// Overall is one rating by the manager for everything.
	Overall bool `json:"overall"`
}

// asks says whether there is anything to write for "self" or "manager".
func (f *form) asks(who string) bool {
	return who == "manager" && f.Overall || slices.ContainsFunc(f.Questions, func(q question) bool { return q.Asks == who || q.Asks == "both" })
}

// words takes the spaces around a text away and says what is wrong with it.
func words(wrong map[string]string, name string, text *string, longest int, needed bool) {
	*text = strings.TrimSpace(*text)
	if *text == "" && needed {
		wrong[name] = "It is missing."
	} else if utf8.RuneCountInString(*text) > longest {
		wrong[name] = fmt.Sprintf("It can have at most %d characters.", longest)
	}
}

// check cleans the texts and says what is wrong, by field. A draft may have no question yet.
func (f *form) check() map[string]string {
	wrong := map[string]string{}
	if len(f.Questions) > mostQuestions {
		wrong["questions"] = fmt.Sprintf("There can be at most %d.", mostQuestions)
		return wrong
	}
	for i := range f.Questions {
		q, at := &f.Questions[i], fmt.Sprintf("questions.%d.", i)
		words(wrong, at+"text", &q.Text, longQuestion, true)
		words(wrong, at+"explanation", &q.Explanation, longExplanation, false)
		if !slices.Contains([]string{"self", "manager", "both"}, q.Asks) {
			wrong[at+"asks"] = "It must be one of: self, manager, both."
		}
		if q.Kind != "text" && q.Kind != "scale" {
			wrong[at+"kind"] = "It must be one of: text, scale."
		}
	}
	if len(f.Levels) < fewestLevels || len(f.Levels) > mostLevels {
		wrong["levels"] = fmt.Sprintf("There must be %d to %d.", fewestLevels, mostLevels)
		return wrong
	}
	for i := range f.Levels {
		l, at := &f.Levels[i], fmt.Sprintf("levels.%d.", i)
		words(wrong, at+"name", &l.Name, longName, true)
		words(wrong, at+"explanation", &l.Explanation, longExplanation, false)
	}
	return wrong
}

// writeQuestions puts the questions of a round in place of those it has.
func writeQuestions(ctx context.Context, tx pgx.Tx, id int64, all []question) error {
	if _, err := tx.Exec(ctx, "DELETE FROM review_questions WHERE round_id = $1", id); err != nil {
		return err
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"review_questions"}, []string{"round_id", "position", "text", "explanation", "required", "asks", "kind"},
		pgx.CopyFromSlice(len(all), func(i int) ([]any, error) {
			q := all[i]
			return []any{id, i + 1, q.Text, q.Explanation, q.Required, q.Asks, q.Kind}, nil
		}))
	return err
}
