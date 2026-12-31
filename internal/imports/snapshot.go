package imports

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/occupysaas/serenehr/internal/bamboohr"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	mostSnapshot     = 32 << 20
	mostInAnAccount  = 2000
	wrongSnapshotFor = "snapshot"
)

// Snapshot is what the page read from a BambooHR account. It comes with each step, and is
// checked as if a stranger had sent it.
type Snapshot struct {
	Site string `json:"site"`
	// Total is how many people BambooHR says there are.
	Total int `json:"total"`
	// Fields and Tables are those that were asked for, and those that are never.
	Fields []bamboohr.Field  `json:"fields"`
	Tables []bamboohr.Table  `json:"tables"`
	People []bamboohr.Person `json:"people"`
	// Rows are those of each table by its name.
	Rows map[string][]bamboohr.Row `json:"rows"`
	// More are columns that came for a table and weren't in the list of its columns.
	More map[string][]string `json:"more"`
	// strangers is how many rows were about somebody who didn't come. They are taken out.
	strangers int
}

func wrongSnapshot(message string) error {
	return &httpapi.Error{Status: http.StatusBadRequest, Message: message, Fields: map[string]string{"reason": wrongSnapshotFor}}
}

// digits says whether text is an id of a person or a row.
func digits(text string) bool {
	return text != "" && len(text) <= 18 && strings.Trim(text, "0123456789") == ""
}

// clean makes lists of texts out of values from JSON, and refuses what no value can be.
func clean(values map[string]any) error {
	fine := func(text string) bool { return !strings.Contains(text, "\x00") }
	for name, value := range values {
		if bamboohr.NeverField(name) {
			return wrongSnapshot("SereneHR doesn't take " + name + ".")
		}
		switch value := value.(type) {
		case nil:
		case string:
			if !fine(value) {
				return wrongSnapshot("A value has characters that can't be stored.")
			}
		case []any:
			all := []string{}
			for _, one := range value {
				text, ok := one.(string)
				if !ok || !fine(text) {
					return wrongSnapshot("A value isn't text.")
				}
				all = append(all, text)
			}
			values[name] = all
		default:
			return wrongSnapshot("A value isn't text.")
		}
	}
	return nil
}

func readSnapshot(data []byte) (*Snapshot, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var s Snapshot
	if decoder.Decode(&s) != nil {
		return nil, wrongSnapshot("What was read isn't valid JSON for this operation.")
	}
	if site, ok := bamboohr.Site(s.Site); !ok || site != s.Site {
		return nil, wrongSnapshot("There is no account with this name.")
	}
	if len(s.People) > mostInAnAccount {
		return nil, &httpapi.Error{Status: http.StatusBadRequest, Message: "An account can have at most 2,000 people.", Fields: map[string]string{"reason": "people"}}
	}
	keys := map[string]bool{}
	once := func(key string) bool {
		fresh := key != "" && !keys[key]
		keys[key] = true
		return fresh
	}
	for _, f := range s.Fields {
		if !once("field " + f.Key) {
			return nil, wrongSnapshot("A field is there twice.")
		}
	}
	for _, t := range s.Tables {
		if !once("table " + t.Name) {
			return nil, wrongSnapshot("A table is there twice.")
		}
		for _, c := range t.Columns {
			if !once("column " + t.Name + " " + c.Key) {
				return nil, wrongSnapshot("A column is there twice.")
			}
		}
	}
	for _, p := range s.People {
		if !digits(p.ID) || !once("person "+p.ID) {
			return nil, wrongSnapshot("A person has no id, or is there twice.")
		}
		if err := clean(p.Values); err != nil {
			return nil, err
		}
	}
	for table, rows := range s.Rows {
		if bamboohr.NeverTable(table) || !slices.ContainsFunc(s.Tables, func(t bamboohr.Table) bool { return t.Name == table }) {
			return nil, wrongSnapshot("SereneHR doesn't take " + table + ".")
		}
		known := []bamboohr.Row{}
		for _, row := range rows {
			if !digits(row.ID) || !once("row "+table+" "+row.ID) {
				return nil, wrongSnapshot("A row has no id, or is there twice.")
			}
			if !keys["person "+row.Person] {
				s.strangers++
				continue
			}
			if err := clean(row.Values); err != nil {
				return nil, err
			}
			known = append(known, row)
		}
		s.Rows[table] = known
	}
	return &s, nil
}
