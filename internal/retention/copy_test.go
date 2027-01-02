package retention

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

// Whoever adds a column decides whether a person gets it in the copy of their records.
func TestEveryColumn(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	rows, err := db.Query(t.Context(), "SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ANY($1)", Tables())
	if err != nil {
		t.Fatal(err)
	}
	there, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	copied := Copied()
	for _, column := range there {
		table, _, _ := strings.Cut(column, ".")
		_, one := NotCopied[column]
		_, whole := NotCopied[table+".*"]
		switch in := slices.Contains(copied, column); {
		case in && (one || whole):
			t.Errorf("%s is in the copy and is also said not to be", column)
		case !in && !one && !whole:
			t.Errorf("%s is neither in the copy nor said to be left out", column)
		}
	}
	for _, column := range copied {
		if !slices.Contains(there, column) {
			t.Errorf("there is no column %s", column)
		}
	}
	for column := range NotCopied {
		if table, all := strings.CutSuffix(column, ".*"); all && !slices.Contains(Tables(), table) || !all && !slices.Contains(there, column) {
			t.Errorf("there is no %s", column)
		}
	}
	for _, never := range []string{"users.password_hash", "sessions.*", "api_tokens.*", "oidc_links.*", "known_browsers.*", "away_feeds.*", "log.*"} {
		if NotCopied[never] == "" {
			t.Errorf("%s has to be left out", never)
		}
	}
}

func TestInZip(t *testing.T) {
	used := map[string]bool{}
	for _, one := range [][3]string{
		{"Tax", "a.pdf", "files/Tax/a.pdf"},
		{"Tax", "a.pdf", "files/Tax/a (2).pdf"},
		{"Tax", "A.pdf", "files/Tax/A (3).pdf"},
		{"Tax", "a (2).pdf", "files/Tax/a (2) (2).pdf"},
		{"../..", "../../x", "files/file/x"},
		{`a\b/c`, `..\..\y.txt`, "files/c/y.txt"},
		{"Tax:1", "what?.txt", "files/Tax_1/what_.txt"},
		{"Tax", "noend. ", "files/Tax/noend"},
		{"מסים", "חוזה.pdf", "files/מסים/חוזה.pdf"},
		{"Tax", strings.Repeat("ש", 250) + ".pdf", "files/Tax/" + strings.Repeat("ש", 88) + ".pdf"},
	} {
		if got := inZip(used, one[0], one[1]); got != one[2] {
			t.Errorf("%s in %s is %s, want %s", one[1], one[0], got, one[2])
		}
	}
}
