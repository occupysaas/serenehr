package retention

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/serenehr/internal/fields"
)

// What becomes of a person's records.
const (
	Delete = "delete"
	// Redact removes the person and leaves the facts.
	Redact = "redact"
)

// Settings are for whoever runs the server.
type Settings struct {
	// Early lets an administrator delete what the law still requires, with a reason.
	Early bool
	// Action is Delete or Redact.
	Action string
}

// FromEnv reads the settings. env is os.Getenv.
func FromEnv(env func(string) string) (Settings, error) {
	s := Settings{Action: Delete}
	switch env("SERENEHR_RETENTION_EARLY") {
	case "":
	case "allow":
		s.Early = true
	default:
		return Settings{}, errors.New("SERENEHR_RETENTION_EARLY must be empty or allow")
	}
	switch action := env("SERENEHR_RETENTION_ACTION"); action {
	case "", Delete:
	case Redact:
		s.Action = Redact
	default:
		return Settings{}, errors.New("SERENEHR_RETENTION_ACTION must be delete or redact")
	}
	return s, nil
}

// Period says for how many months records are kept: at least, as the law asks, and until they
// are due.
type Period struct{ Required, Kept int }

func (p Period) longer(other Period) Period {
	return Period{max(p.Required, other.Required), max(p.Kept, other.Kept)}
}

const years = 12

// us are the periods that the US asks for, by kind, and by the slug of the categories that
// every installation has. The sources are in docs/retention.md and on the page.
var us = map[string]Period{
	Job: {3 * years, 3 * years}, Pay: {5 * years, 5 * years}, TimeOff: {3 * years, 3 * years}, Reviews: {2 * years, 2 * years}, Custom: {1 * years, 3 * years},
	Voluntary: {0, 3}, Account: {0, 3}, Log: {0, 7 * years},
}

var usFiles = map[string]Period{
	"onboarding": {3 * years, 3 * years}, "tax": {5 * years, 5 * years}, "work-authorization": {3 * years, 3 * years}, "performance": {2 * years, 2 * years},
	"policies": {1 * years, 3 * years}, "general": {1 * years, 3 * years}, "medical": {30 * years, 30 * years},
}

// usSources say which rules ask for the required part, like the periods above.
var usSources = map[string][]string{
	Job: {"29 CFR 516.5", "29 CFR 1627.3(a)"}, Pay: {"26 CFR 31.6001-1(e)"}, TimeOff: {"29 CFR 825.500(b)"}, Reviews: {"29 CFR 1602.14", "29 CFR 1620.32(c)"}, Custom: {"29 CFR 1602.14"},
}

var usFileSources = map[string][]string{
	"onboarding": {"29 CFR 516.5(b)"}, "tax": {"26 CFR 31.6001-1(e)"}, "work-authorization": {"8 CFR 274a.2(b)(2)(i)"}, "performance": {"29 CFR 1602.14", "29 CFR 1620.32(c)"},
	"policies": {"29 CFR 1602.14"}, "general": {"29 CFR 1602.14"}, "medical": {"29 CFR 1910.1020(d)(1)(i)"},
}

// sources are those for a kind in the US.
func (r *Rules) sources(kind string) []string {
	all := usSources[kind]
	for _, c := range r.files {
		if c.id != Category(kind) {
			continue
		}
		slug := c.slug
		if usFileSources[slug] == nil {
			slug = "general"
		}
		if c.medical {
			slug = "medical"
		}
		all = usFileSources[slug]
	}
	return append([]string{}, all...)
}

type category struct {
	id      int64
	slug    string
	name    string
	medical bool
}

func (c category) us() Period {
	p, known := usFiles[c.slug]
	if !known {
		p = usFiles["general"]
	}
	if c.medical {
		p = p.longer(usFiles["medical"])
	}
	return p
}

// Rules are the company's periods.
type Rules struct {
	Confirmed bool
	Preset    string
	Version   int
	Periods   map[string]Period
	at        *time.Time
	by        *string
	files     []category
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// kinds are all that have a period of their own, in the order that the page shows them.
func (r *Rules) kinds() []string {
	all := []string{Job, Pay, TimeOff, Reviews}
	for _, c := range r.files {
		all = append(all, FileKind(c.id))
	}
	return append(all, Custom, Voluntary, Account, Log)
}

// usPeriods are the US defaults for the categories of this company.
func (r *Rules) usPeriods() map[string]Period {
	all := map[string]Period{}
	for kind, p := range us {
		all[kind] = p
	}
	for _, c := range r.files {
		all[FileKind(c.id)] = c.us()
	}
	return all
}

// LoadRules reads them. Without confirmed ones there are no periods.
func LoadRules(ctx context.Context, db querier) (*Rules, error) {
	r := &Rules{Periods: map[string]Period{}}
	if err := db.QueryRow(ctx, `SELECT s.confirmed_at IS NOT NULL, coalesce(s.preset, ''), s.version, s.confirmed_at, CASE WHEN s.confirmed_at IS NOT NULL THEN coalesce(u.name, $1) END
		FROM retention_settings s LEFT JOIN users u ON u.id = s.confirmed_by`, fields.Redacted).Scan(&r.Confirmed, &r.Preset, &r.Version, &r.at, &r.by); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT id, slug, name, is_medical FROM employee_file_categories ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	if r.files, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (c category, err error) {
		return c, row.Scan(&c.id, &c.slug, &c.name, &c.medical)
	}); err != nil || !r.Confirmed {
		return r, err
	}
	if rows, err = db.Query(ctx, "SELECT kind, coalesce(category_id, 0), required, kept FROM retention_periods"); err != nil {
		return nil, err
	}
	var kind string
	var id int64
	var p Period
	_, err = pgx.ForEachRow(rows, []any{&kind, &id, &p.Required, &p.Kept}, func() error {
		if kind == File {
			kind = FileKind(id)
		}
		r.Periods[kind] = p
		return nil
	})
	return r, err
}

// save writes the periods and says that somebody confirmed them.
func (r *Rules) save(ctx context.Context, tx pgx.Tx, by string) error {
	batch := &pgx.Batch{}
	batch.Queue("DELETE FROM retention_periods")
	for _, kind := range r.kinds() {
		p, name := r.Periods[kind], kind
		var id *int64
		if c := Category(kind); c != 0 {
			name, id = File, &c
		}
		batch.Queue("INSERT INTO retention_periods (kind, category_id, required, kept) VALUES ($1, $2, $3, $4)", name, id, p.Required, p.Kept)
	}
	batch.Queue("UPDATE retention_settings SET confirmed_at = now(), confirmed_by = $1, preset = $2, version = version + 1", by, r.Preset)
	return tx.SendBatch(ctx, batch).Close()
}

// check says what is wrong with periods that somebody sent, by kind.
func (r *Rules) check(periods map[string]Period) map[string]string {
	wrong := map[string]string{}
	all := r.kinds()
	for _, kind := range all {
		p, ok := periods[kind]
		switch {
		case !ok:
			wrong[kind] = "It is missing."
		case p.Required < 0 || p.Kept > 100*years:
			wrong[kind] = "It must be from 0 to " + strconv.Itoa(100*years) + " months."
		case p.Kept < p.Required:
			wrong[kind] = "It can't be kept for a shorter time than required."
		}
	}
	for kind := range periods {
		if !slices.Contains(all, kind) {
			wrong[kind] = "There is no such kind."
		}
	}
	return wrong
}
