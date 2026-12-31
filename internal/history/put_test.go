package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

func TestPut(t *testing.T) {
	t.Parallel()
	ctx, db := t.Context(), storetest.New(t)
	user, err := auth.AddUser(ctx, db, auth.User{Email: "ada@example.com", Name: "Ada Bello", Administrator: true}, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	var noor, ivo, design, print int64
	if err := db.QueryRow(ctx, `WITH a AS (INSERT INTO employees (first_name, last_name) VALUES ('Noor', 'Haddad') RETURNING id),
		b AS (INSERT INTO employees (first_name, last_name) VALUES ('Ivo', 'Marin') RETURNING id),
		c AS (INSERT INTO list_options (list, name) VALUES ('department', 'Design') RETURNING id),
		d AS (INSERT INTO list_options (list, name, archived) VALUES ('department', 'Print', true) RETURNING id)
		SELECT a.id, b.id, c.id, d.id FROM a, b, c, d`).Scan(&noor, &ivo, &design, &print); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `WITH t AS (INSERT INTO custom_tables (name, label, kind) VALUES ('custom_table_certs', 'Certs', 'grid'), ('custom_table_talks', 'Talks', 'history') RETURNING id, name)
		INSERT INTO custom_table_fields (table_id, name, alias, label, type) SELECT id, 'custom_t' || id || '_what', 'what', 'What', 'text' FROM t
		UNION ALL SELECT id, 'custom_t' || id || '_fee', 'fee', 'Fee', 'dollar' FROM t`); err != nil {
		t.Fatal(err)
	}
	v, err := access.Load(ctx, db, auth.User{ID: user, Administrator: true}, "2026-06-15")
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: db, Company: &company.Company{}}
	text := func(s string) *string { return &s }
	id := func(n int64) *string { return text(strconv.FormatInt(n, 10)) }
	put := func(employee int64, table string, row int64, date string, values map[string]*string) (int64, string) {
		t.Helper()
		var out int64
		var said string
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			got, changed, wrong, err := s.Put(ctx, tx, v, employee, v.Catalog.FindTable(table), row, date, values)
			if out, said = got, fmt.Sprint(changed); len(wrong) > 0 {
				said = fmt.Sprint(wrong)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out, said
	}
	rows := func(employee int64, table string) string {
		t.Helper()
		var all []string
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			found, err := s.Stored(ctx, tx, employee, v.Catalog.FindTable(table))
			for _, r := range found {
				line, _ := json.Marshal(r.Values)
				all = append(all, r.Date+" "+string(line))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return strings.Join(all, "; ")
	}
	want := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %s\nwant %s", name, got, want)
		}
	}
	said := func(_ int64, said string) string { return said }

	job := map[string]*string{"department": id(design), "reportsTo": id(ivo)}
	first, _ := put(noor, "jobInfo", 0, "2020-01-01", job)
	second, does := put(noor, "jobInfo", 0, "2021-01-01", job)
	want("the same again is a row", does, "true")
	third, does := put(noor, "jobInfo", 0, "2022-01-01", map[string]*string{"department": id(print)})
	want("an archived choice", does, "true")
	if first >= second || second >= third {
		t.Errorf("ids %d %d %d", first, second, third)
	}
	want("jobs", rows(noor, "jobInfo"), fmt.Sprintf(`2020-01-01 {"department":"%d","reportsTo":"%d"}; 2021-01-01 {"department":"%[1]d","reportsTo":"%d"}; 2022-01-01 {"department":"%d"}`, design, ivo, print))

	pay := map[string]*string{"payRate": text("50000 EUR"), "payType": text("salary"), "paidPer": text("Year"), "compensationComment": text("Start")}
	row, _ := put(noor, "compensation", 0, "2020-01-01", pay)
	for name, test := range map[string]struct {
		date   string
		values map[string]*string
		want   string
	}{
		"an amount":   {"2021-01-01", map[string]*string{"payRate": text("a lot"), "payType": text("Salary"), "paidPer": text("Year")}, "map[rate:It must be an amount such as 52000.00 USD.]"},
		"missing":     {"2021-01-01", map[string]*string{"payRate": nil, "payType": text("Salary"), "paidPer": text("Year")}, "map[rate:It is missing.]"},
		"a choice":    {"2021-01-01", map[string]*string{"payRate": text("1"), "payType": text("Magic"), "paidPer": text("Year")}, "map[type:It must be one of: Salary, Hourly, Commission.]"},
		"no day":      {"", pay, "map[date:It is missing.]"},
		"a wrong day": {"2021-02-30", pay, "map[date:It must be a date such as 2026-12-31.]"},
		"a column":    {"2021-01-01", map[string]*string{"what": text("a")}, "map[paidPer:It is missing. rate:It is missing. type:It is missing. what:This table doesn't have it.]"},
	} {
		want("wrong: "+name, said(put(noor, "compensation", 0, test.date, test.values)), test.want)
	}
	var changedAt string
	at := func() string {
		if err := db.QueryRow(ctx, "SELECT changed_at::text FROM employees WHERE id = $1", noor).Scan(&changedAt); err != nil {
			t.Fatal(err)
		}
		return changedAt
	}
	before := at()
	want("no difference", said(put(noor, "compensation", row, "2020-01-01", pay)), "false")
	want("when it changed", at(), before)
	want("a correction", said(put(noor, "compensation", row, "2020-02-01", map[string]*string{"payRate": text("51000.5 EUR"), "compensationComment": nil})), "true")
	want("pay", rows(noor, "compensation"), `2020-02-01 {"paidPer":"Year","rate":"51000.50 EUR","type":"Salary"}`)
	var kept, who string
	if err := db.QueryRow(ctx, "SELECT before->>'comment' || ' ' || (before->>'date') || ' ' || (before->>'rate'), user_id::text FROM history_changes WHERE row_id = $1 AND NOT removed", row).Scan(&kept, &who); err != nil {
		t.Fatal(err)
	}
	want("what was there", kept, "Start 2020-01-01 50000.00 EUR")
	want("who", strings.ReplaceAll(who, "-", ""), strings.ReplaceAll(user, "-", ""))

	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		_, _, _, err := s.Put(ctx, tx, v, ivo, v.Catalog.FindTable("compensation"), row, "2020-01-01", pay)
		return err
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a row of somebody else: %v", err)
	}

	cert, _ := put(noor, "custom_table_certs", 0, "", map[string]*string{"what": text("First aid"), "fee": text("20")})
	want("certs", rows(noor, "custom_table_certs"), ` {"fee":"20.00 USD","what":"First aid"}`)
	want("the same cert", said(put(noor, "custom_table_certs", cert, "", map[string]*string{"what": text("First aid")})), "false")
	want("another fee", said(put(noor, "custom_table_certs", cert, "", map[string]*string{"fee": nil})), "true")
	want("certs", rows(noor, "custom_table_certs"), ` {"what":"First aid"}`)
	want("a talk without a day", said(put(noor, "custom_table_talks", 0, "", map[string]*string{"what": text("Tea")})), "map[date:It is missing.]")
	put(noor, "custom_table_talks", 0, "2024-01-01", map[string]*string{"what": text("Tea")})
	want("talks", rows(noor, "custom_table_talks"), `2024-01-01 {"what":"Tea"}`)

	for table, row := range map[string]int64{"jobInfo": second, "custom_table_certs": cert} {
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return s.Take(ctx, tx, v, noor, v.Catalog.FindTable(table), row) }); err != nil {
			t.Fatal(err)
		}
	}
	want("certs", rows(noor, "custom_table_certs"), "")
	if n := len(strings.Split(rows(noor, "jobInfo"), ";")); n != 2 {
		t.Errorf("%d jobs", n)
	}
	var removed []string
	found, err := db.Query(ctx, "SELECT table_name || ' ' || row_id || ' ' || coalesce(before->>'what', before->>'department') FROM history_changes WHERE removed ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	if removed, err = pgx.CollectRows(found, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	if want := []string{fmt.Sprint("custom_table_certs ", cert, " First aid"), fmt.Sprint("jobInfo ", second, " Design")}; !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
}
