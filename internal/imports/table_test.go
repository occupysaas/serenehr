package imports

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/occupysaas/serenehr/internal/httpapi"
)

func utf16File(text string, big bool) []byte {
	var data []byte
	for _, unit := range utf16.Encode([]rune("\ufeff" + text)) {
		if big {
			data = append(data, byte(unit>>8), byte(unit))
		} else {
			data = append(data, byte(unit), byte(unit>>8))
		}
	}
	return data
}

func TestReadTable(t *testing.T) {
	t.Parallel()
	for name, data := range map[string][]byte{
		"comma":          []byte("Name,City\nMüller,\"Köln, Süd\"\n"),
		"semicolon":      []byte("Name;City\r\nMüller;Köln, Süd\r\n"),
		"tab":            []byte("Name\tCity\nMüller\tKöln, Süd\n"),
		"utf-8 mark":     []byte("\ufeffName,City\nMüller,\"Köln, Süd\"\n"),
		"utf-16 little":  utf16File("Name;City\nMüller;Köln, Süd\n", false),
		"utf-16 big":     utf16File("Name;City\nMüller;Köln, Süd\n", true),
		"windows-1252":   []byte("Name;City\nM\xfcller;K\xf6ln, S\xfcd\n"),
		"spaces, no end": []byte(" Name ;City\n Müller ; Köln, Süd "),
	} {
		table, err := ReadTable(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !slices.Equal(table.Header, []string{"Name", "City"}) || len(table.Lines) != 1 ||
			table.Lines[0].Number != 2 || !slices.Equal(table.Lines[0].Cells, []string{"Müller", "Köln, Süd"}) {
			t.Errorf("%s: %+v", name, table)
		}
	}

	table, err := ReadTable([]byte("\n,\nA,B,C\n\"x\ny\",2,3\n\n , ,\n4\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(table.Header, []string{"A", "B", "C"}) || len(table.Lines) != 2 {
		t.Fatalf("%+v", table)
	}
	if first := table.Lines[0]; first.Number != 4 || !slices.Equal(first.Cells, []string{"x\ny", "2", "3"}) {
		t.Errorf("first line: %+v", first)
	}
	if second := table.Lines[1]; second.Number != 8 || !slices.Equal(second.Cells, []string{"4", "", ""}) {
		t.Errorf("second line: %+v", second)
	}

	if table, err := ReadTable([]byte("A\n" + strings.Repeat("x\n", 5000))); err != nil || len(table.Lines) != 5000 {
		t.Errorf("5000 people: %v", err)
	}
	if _, err := ReadTable([]byte(strings.Repeat("A,", 199) + "A\nx\n")); err != nil {
		t.Errorf("200 columns: %v", err)
	}

	for name, c := range map[string]struct{ data, text, reason, line string }{
		"empty":            {"", "people", "empty", ""},
		"only names":       {"A,B\n", "people", "empty", ""},
		"only blank":       {"A,B\n,\n\n", "people", "empty", ""},
		"too many people":  {"A\n" + strings.Repeat("x\n", 5001), "5,000", "people", ""},
		"too many columns": {strings.Repeat("A,", 200) + "A\nx\n", "200", "columns", ""},
		"too many cells":   {"A,B\n1,2\n\n1,2,3\n", "Line 4", "cells", "4"},
		"open quotation":   {"A,B\n1,2\n\"3,4\n5,6\n", "Line 3", "quotes", "3"},
		"stray quotation":  {"A,B\n1,2\n3\" x,4\n", "Line 3", "quotes", "3"},
		"zero byte":        {"A,B\n1,\x002\n", "zero", "notCsv", ""},
		"zero in utf-16":   {string(utf16File("A;B\n1;\x002\n", false)), "zero", "notCsv", ""},
	} {
		_, err := ReadTable([]byte(c.data))
		var known *httpapi.Error
		if !errors.As(err, &known) || known.Status != http.StatusBadRequest || !strings.Contains(known.Message, c.text) || known.Fields["reason"] != c.reason || known.Fields["line"] != c.line {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestApostrophe(t *testing.T) {
	t.Parallel()
	// The left ones are what our reports write: see TestHarmless there.
	for text, want := range map[string]string{
		"'+1 555 0100": "+1 555 0100", "'=1+1": "=1+1", "'-1": "-1", "'@x": "@x", "'＝1": "＝1", "' =1": " =1", "'\"=1": "\"=1",
		"x;'=1+1;y": "x;=1+1;y", "x, \"'=1": "x, \"=1", "'\t'=1": "\t=1",
		"'t Hart": "'t Hart", "'": "'", "O'Neil": "O'Neil", "a'-b": "a'-b", "": "", "''=1": "''=1",
	} {
		if got := withoutMark(text); got != want {
			t.Errorf("%q became %q, want %q", text, got, want)
		}
	}
	table, err := ReadTable([]byte("Name,Work phone\n't Hart,'+1 555 0100\n"))
	if err != nil || !slices.Equal(table.Lines[0].Cells, []string{"'t Hart", "+1 555 0100"}) {
		t.Errorf("%+v %v", table, err)
	}
}
