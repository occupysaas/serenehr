package retention

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

// unknown lists the tables and columns that may say something about a person and that the
// registry doesn't know.
func unknown(ctx context.Context, db *pgxpool.Pool) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT c.relname, a.attname, t.typname,
			coalesce((SELECT k.confrelid::regclass::text FROM pg_constraint k WHERE k.contype = 'f' AND k.conrelid = c.oid AND a.attnum = ANY (k.conkey) AND k.confrelid IN ('employees'::regclass, 'users'::regclass) LIMIT 1), '')
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped JOIN pg_type t ON t.oid = a.atttypid
		WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace ORDER BY c.relname, a.attnum`)
	if err != nil {
		return nil, err
	}
	known := tables()
	var all []string
	var table, column, kind, refers string
	seen := map[string]bool{}
	_, err = pgx.ForEachRow(rows, []any{&table, &column, &kind, &refers}, func() error {
		if !known[table] && Exceptions[table] == "" && !seen[table] {
			seen[table] = true
			all = append(all, table)
		}
		mayRefer := refers != "" || kind == "jsonb" || kind == "_int8" || kind == "uuid" || column == "link" ||
			(strings.HasSuffix(column, "_id") || strings.HasSuffix(column, "_by")) && column != "id"
		if known[table] && mayRefer && Columns[table+"."+column] == "" {
			all = append(all, table+"."+column)
		}
		return nil
	})
	return all, err
}

func TestEveryTable(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	all, err := unknown(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range all {
		t.Errorf("%s isn't in the registry. If it can say something about a person, add it to a kind, so that it is deleted, copied and kept with the others. If not, add it to Exceptions or Columns with the reason.", name)
	}
	if _, err := db.Exec(t.Context(), "CREATE TABLE forgotten (employee_id bigint); ALTER TABLE goals ADD COLUMN coach_id bigint"); err != nil {
		t.Fatal(err)
	}
	all, err = unknown(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(all, " "); got != "forgotten goals.coach_id" {
		t.Errorf("the check finds %q", got)
	}
}

func TestEveryTableIsKept(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	for table := range tables() {
		var kept bool
		if err := db.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_trigger WHERE tgrelid = $1::text::regclass AND tgname = 'keep_version')", table).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		if kept != (Unkept[table] == "") {
			t.Errorf("%s: has the trigger keep_version is %v, and the reason against it is %q", table, kept, Unkept[table])
		}
	}
}

// Every column that loses an account or an employee says what people read there afterwards.
func TestEveryTrace(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	rows, err := db.Query(t.Context(), `SELECT k.conrelid::regclass::text || '.' || a.attname FROM pg_constraint k JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = ANY (k.conkey)
		WHERE k.contype = 'f' AND k.confdeltype = 'n' AND k.confrelid IN ('employees'::regclass, 'users'::regclass)`)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// These have no reference, or something else stays in them.
	for _, name := range []string{"log.user_id", "log.account", "log.employees"} {
		if !slices.Contains(empty, name) {
			empty = append(empty, name)
		}
	}
	for _, name := range empty {
		if (saysRedacted[name] == "") == (saysNothing[name] == "") && name != "employees.user_id" && name != "job_rows.manager_id" {
			t.Errorf("%s becomes empty when somebody is deleted. Add it to saysRedacted or to saysNothing, and only to one.", name)
		}
	}
	for _, list := range []map[string]string{saysRedacted, saysNothing} {
		for name := range list {
			if !slices.Contains(empty, name) {
				t.Errorf("%s doesn't become empty", name)
			}
		}
	}
}

// Nobody can add something about a person whose name was scrubbed.
func TestEveryTableRefuses(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	free := []string{"kept_versions", "review_ended", "review_ended_people", "time_off_cuts"} // are only written by the server itself
	for table := range tables() {
		var about, refuses bool
		if err := db.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_attribute WHERE attrelid = $1::text::regclass AND attname = 'employee_id'),
			EXISTS (SELECT FROM pg_trigger WHERE tgrelid = $1::text::regclass AND tgname = 'redacted_stays')`, table).Scan(&about, &refuses); err != nil {
			t.Fatal(err)
		}
		if about && refuses == slices.Contains(free, table) {
			t.Errorf("%s: has the trigger redacted_stays is %v", table, refuses)
		}
	}
}
