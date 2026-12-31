package customfields

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

func TestCreateInTransaction(t *testing.T) {
	t.Parallel()
	ctx, db := t.Context(), storetest.New(t)
	s := &Service{DB: db}
	var field Made
	var table MadeTable
	create := func(tx pgx.Tx) (err error) {
		if field, err = s.CreateField(ctx, tx, "Favorite Tea", "list", []Option{{"Green", false}, {"Oolong", true}, {"green", true}}); err != nil {
			return err
		}
		table, err = s.CreateTable(ctx, tx, "Reviews", "history", []NewColumn{{"Date", "date", nil}, {"Grade", "multilist", []Option{{"A", true}}}})
		return err
	}
	back := errors.New("back")
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := create(tx); err != nil {
			return err
		}
		catalog, err := fields.Load(ctx, tx)
		if err != nil {
			return err
		}
		if catalog.Find(field.Name) == nil || catalog.FindTable(table.Name) == nil {
			t.Error("the transaction doesn't see them")
		}
		return back
	}); !errors.Is(err, back) {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := db.QueryRow(context.WithoutCancel(ctx), "SELECT (SELECT count(*) FROM custom_fields) + (SELECT count(*) FROM custom_tables) + (SELECT count(*) FROM custom_table_fields) + (SELECT count(*) FROM list_options WHERE list LIKE 'custom%')").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 0 {
		t.Errorf("%d things are left", n)
	}
	for _, want := range []string{"custom_favorite_tea custom_table_reviews", "custom_favorite_tea_2 custom_table_reviews_2"} {
		if err := pgx.BeginFunc(ctx, db, create); err != nil {
			t.Fatal(err)
		}
		if got := field.Name + " " + table.Name; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	catalog, err := fields.Load(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	f := catalog.Find("custom_favorite_tea")
	if f == nil || !f.Sensitive || f.Group != "custom" || f.Label != "Favorite Tea" {
		t.Errorf("the field is %+v", f)
	}
	made := catalog.FindTable("custom_table_reviews")
	if made == nil || made.IsGrid() || len(made.Columns) != 2 || made.Find("col_date") == nil || !made.Find("grade").Field.Sensitive {
		t.Fatalf("the table is %+v", made)
	}
	var options string
	if err := db.QueryRow(ctx, "SELECT string_agg(list || ' ' || name || ' ' || archived || ' ' || (archived_at IS NOT NULL), '; ' ORDER BY id) FROM list_options WHERE list = $1 OR list = $2",
		"custom_favorite_tea", made.Find("grade").Field.Name).Scan(&options); err != nil {
		t.Fatal(err)
	}
	if want := "custom_favorite_tea Green false false; custom_favorite_tea Oolong true true; " + made.Find("grade").Field.Name + " A true true"; options != want {
		t.Errorf("choices = %s, want %s", options, want)
	}
	if len(table.Columns) != 2 || table.Columns[1].Alias != "grade" {
		t.Errorf("columns = %+v", table.Columns)
	}
}
