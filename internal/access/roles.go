package access

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// Service answers the operations on roles and accounts.
type Service struct {
	DB *pgxpool.Pool
	// Reviews says whether someone has anything on the page about reviews. Package reviews decides.
	Reviews func(context.Context, *Viewer) (bool, error)
}

// Routes adds the operations. as asks for a person who is signed in.
func (s *Service) Routes(mux *http.ServeMux, as func(Handler) http.HandlerFunc) {
	mux.HandleFunc("GET "+auth.Path+"/access", as(s.own))
	mux.HandleFunc("GET "+auth.Path+"/roles", as(administrators(s.list)))
	mux.HandleFunc("POST "+auth.Path+"/roles", as(administrators(s.create)))
	mux.HandleFunc("PUT "+auth.Path+"/roles/{id}", as(administrators(s.update)))
	mux.HandleFunc("DELETE "+auth.Path+"/roles/{id}", as(administrators(s.remove)))
	mux.HandleFunc("GET /api/v1/meta/users", as(administrators(s.users)))
}

// administrators keeps everyone else out: whoever changes a role could give themselves
// anything.
func administrators(h Handler) Handler {
	return func(w http.ResponseWriter, r *http.Request, v *Viewer) error {
		if !v.User.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
		}
		return h(w, r, v)
	}
}

// OnHiringTeam finds the openings that the employee $2 leads or is on the team of. It says
// whether the menu has hiring; package jobs decides about each opening.
const OnHiringTeam = "SELECT FROM job_openings j WHERE j.deleted_at IS NULL AND (j.lead_id = $2::bigint OR EXISTS (SELECT FROM job_teams t WHERE t.opening_id = j.id AND t.employee_id = $2::bigint))"

// own is for the interface, which shows what the person can use.
func (s *Service) own(w http.ResponseWriter, r *http.Request, v *Viewer) error {
	answer := struct {
		Employee    *string  `json:"employeeId"`
		Permissions []string `json:"permissions"`
		Reports     bool     `json:"reports"`
		Jobs        bool     `json:"jobs"`
		Reviews     bool     `json:"reviews"`
	}{Permissions: []string{}, Reports: v.SeesOthers()}
	if v.Employee != 0 {
		id := strconv.FormatInt(v.Employee, 10)
		answer.Employee = &id
	}
	if v.May(ManageJobs) && !v.Away() {
		answer.Jobs = true
	} else if v.Employee != 0 && !v.NotHere() {
		if err := s.DB.QueryRow(r.Context(), "SELECT $1::boolean OR EXISTS ("+OnHiringTeam+")", false, v.Employee).Scan(&answer.Jobs); err != nil {
			return err
		}
	}
	var err error
	if answer.Reviews, err = s.Reviews(r.Context(), v); err != nil {
		return err
	}
	for _, p := range Permissions {
		if v.May(p) {
			answer.Permissions = append(answer.Permissions, p)
		}
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

type grant struct {
	Scope string `json:"scope"`
	Field string `json:"field"`
	Level string `json:"level"`
}
type member struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}
type role struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Members     []member `json:"members"`
	Access      []grant  `json:"access"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, v *Viewer) error {
	rows, err := s.DB.Query(r.Context(), `SELECT r.id::text, r.kind, r.name, r.permissions,
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', u.number::text, 'name', u.name, 'email', u.email) ORDER BY u.name, u.number)
				FROM role_members m JOIN users u ON u.id = m.user_id WHERE m.role_id = r.id), '[]'),
			coalesce((SELECT jsonb_agg(jsonb_build_object('scope', a.scope, 'field', a.field, 'level', a.level) ORDER BY a.scope, a.field)
				FROM role_access a WHERE a.role_id = r.id), '[]')
		FROM roles r ORDER BY r.kind = 'custom', lower(r.name)`)
	if err != nil {
		return err
	}
	all, err := pgx.AppendRows([]role{}, rows, pgx.RowToStructByPos[role])
	if err != nil {
		return err
	}
	type field struct {
		Name       string `json:"name"`
		Label      string `json:"label,omitempty"`
		Group      string `json:"group"`
		GroupLabel string `json:"groupLabel,omitempty"`
		Editable   bool   `json:"editable"`
		Askable    bool   `json:"askable"`
	}
	catalog := []field{}
	for _, f := range v.Catalog.ForAccess() {
		group := f.Group
		groupLabel := ""
		if f.Table != nil {
			group = f.Table.Name
			if f.Table.Custom {
				groupLabel = f.Table.Label
			}
		}
		label := ""
		if f.Custom {
			label = f.Label
		}
		catalog = append(catalog, field{f.Name, label, group, groupLabel, f.Writable() || f.Separate, f.Askable()})
	}
	type fileCategory struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		IsMedical bool   `json:"isMedical"`
		Archived  bool   `json:"archived"`
	}
	catRows, err := s.DB.Query(r.Context(), "SELECT id::text, name, is_medical, archived FROM employee_file_categories ORDER BY position, id")
	if err != nil {
		return err
	}
	fileCategories, err := pgx.AppendRows([]fileCategory{}, catRows, pgx.RowToStructByPos[fileCategory])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"roles": all, "fields": catalog, "permissions": Permissions, "fileCategories": fileCategories})
	return nil
}

type roleChange struct {
	Name        string
	Permissions []string
	Members     []string
	Access      []grant
}

func (c *roleChange) check(ctx context.Context, db *pgxpool.Pool, cat *fields.Catalog) error {
	c.Name = strings.TrimSpace(c.Name)
	wrong := map[string]string{}
	if c.Name == "" || len([]rune(c.Name)) > 100 {
		wrong["name"] = "It must be a name of at most 100 characters."
	}
	for _, p := range c.Permissions {
		if !slices.Contains(Permissions, p) {
			wrong["permissions"] = "There is no permission called " + p + "."
		}
	}
	catRows, err := db.Query(ctx, "SELECT id FROM employee_file_categories")
	if err != nil {
		return err
	}
	validCategories := map[string]bool{}
	var catID int64
	if _, err := pgx.ForEachRow(catRows, []any{&catID}, func() error {
		validCategories[FileCategoryField(catID)] = true
		return nil
	}); err != nil {
		return err
	}
	accessFields := cat.ForAccess()
	seen := map[[2]string]bool{}
	for _, g := range c.Access {
		at := slices.IndexFunc(accessFields, func(f *fields.Field) bool { return f.Name == g.Field })
		isFileCat := validCategories[g.Field]
		known := g.Field == "*" || at >= 0 || isFileCat
		key := [2]string{g.Scope, g.Field}
		if !slices.Contains(Scopes, g.Scope) || levels[g.Level] == None || seen[key] || !known {
			wrong["access"] = "Something is wrong about " + g.Scope + " " + g.Field + " " + g.Level + "."
		} else if levels[g.Level] == Ask && (g.Scope != "self" || at < 0 || !accessFields[at].Askable()) {
			wrong["access"] = "People can only ask to change their own record, and not " + g.Field + "."
		}
		seen[key] = true
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	return nil
}

// write replaces everything about a role except its kind. Access grants on archived custom
// fields and columns are preserved so unarchiving restores the previous permissions.
func (c *roleChange) write(r *http.Request, tx pgx.Tx, cat *fields.Catalog, id int64, kind string) error {
	ctx := r.Context()
	if c.Permissions == nil {
		c.Permissions = []string{}
	}
	if _, err := tx.Exec(ctx, "UPDATE roles SET name = $2, permissions = $3 WHERE id = $1", id, c.Name, c.Permissions); err != nil {
		return err
	}
	// Only what differs is written, because each change is in the log.
	scopes, names, given := []string{}, []string{}, []string{}
	for _, g := range c.Access {
		scopes, names, given = append(scopes, g.Scope), append(names, g.Field), append(given, g.Level)
	}
	archived := cat.ArchivedNames()
	if archived == nil {
		archived = []string{}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM role_access WHERE role_id = $1 AND NOT (field = ANY($4::text[])) AND (scope, field) NOT IN (SELECT * FROM unnest($2::text[], $3::text[]))", id, scopes, names, archived); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO role_access (role_id, scope, field, level) SELECT $1, * FROM unnest($2::text[], $3::text[], $4::text[])
		ON CONFLICT (role_id, scope, field) DO UPDATE SET level = excluded.level WHERE role_access.level <> excluded.level`, id, scopes, names, given); err != nil {
		return err
	}
	if kind != "custom" {
		if len(c.Members) > 0 {
			return httpapi.Invalid(map[string]string{"members": "Nobody can be chosen for this role: it follows from the job."})
		}
		return nil
	}
	slices.Sort(c.Members)
	c.Members = append([]string{}, slices.Compact(c.Members)...)
	var known int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM users WHERE number::text = ANY($1)", c.Members).Scan(&known); err != nil {
		return err
	}
	if known != len(c.Members) {
		return httpapi.Invalid(map[string]string{"members": "One of the accounts doesn't exist."})
	}
	if _, err := tx.Exec(ctx, "DELETE FROM role_members WHERE role_id = $1 AND user_id NOT IN (SELECT id FROM users WHERE number::text = ANY($2))", id, c.Members); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO role_members (role_id, user_id) SELECT $1, id FROM users WHERE number::text = ANY($2) ON CONFLICT DO NOTHING", id, c.Members)
	return err
}

func nameTaken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "roles_name_key" {
		return httpapi.Invalid(map[string]string{"name": "Another role has this name."})
	}
	return err
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, v *Viewer) error {
	c, err := httpapi.ReadKnown[roleChange](w, r)
	if err != nil {
		return err
	}
	if err := c.check(r.Context(), s.DB, v.Catalog); err != nil {
		return err
	}
	var id int64
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), "INSERT INTO roles (name) VALUES ($1) RETURNING id", c.Name).Scan(&id); err != nil {
			return err
		}
		return c.write(r, tx, v.Catalog, id, "custom")
	})
	if err != nil {
		return nameTaken(err)
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"id": strconv.FormatInt(id, 10)})
	return nil
}

var errRole = httpapi.Fail(http.StatusNotFound, "There is no role with this id.")

func (s *Service) update(w http.ResponseWriter, r *http.Request, v *Viewer) error {
	c, err := httpapi.ReadKnown[roleChange](w, r)
	if err != nil {
		return err
	}
	if err := c.check(r.Context(), s.DB, v.Catalog); err != nil {
		return err
	}
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errRole
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(r.Context(), "SELECT kind FROM roles WHERE id = $1 FOR UPDATE", id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return errRole
		}
		if err != nil {
			return err
		}
		return c.write(r, tx, v.Catalog, id, kind)
	})
	if err != nil {
		return nameTaken(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, _ *Viewer) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return errRole
	}
	var approves bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM approval_rules WHERE jsonb_path_exists(steps, '$[*].approvers[*] ? (@.kind == "role" && @.id == $id)', jsonb_build_object('id', $1::bigint::text)))`,
		id).Scan(&approves); err != nil {
		return err
	}
	if approves {
		return httpapi.Fail(http.StatusConflict, "This role approves requests. Change the approval rules first.")
	}
	tag, err := s.DB.Exec(r.Context(), "DELETE FROM roles WHERE id = $1 AND kind = 'custom'", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errRole
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// users are the accounts, in the form of BambooHR's API.
func (s *Service) users(w http.ResponseWriter, r *http.Request, _ *Viewer) error {
	q := httpapi.ReadQuery(r)
	status := q.Text("status")
	if err := q.Err(); err != nil {
		return err
	}
	type user struct {
		ID        int64  `json:"id"`
		Employee  int64  `json:"employeeId"`
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Status    string `json:"status"`
	}
	all := map[string]user{}
	wanted := strings.Split(status, ",")
	enabled, disabled := slices.Contains(wanted, "enabled"), slices.Contains(wanted, "disabled")
	if !enabled && !disabled {
		enabled, disabled = true, true
	}
	rows, err := s.DB.Query(r.Context(), `SELECT u.number, coalesce(e.id, 0),
			coalesce(e.first_name, split_part(u.name, ' ', 1)), coalesce(e.last_name, ltrim(substr(u.name, length(split_part(u.name, ' ', 1)) + 1))),
			coalesce(e.work_email, e.home_email, u.email), CASE WHEN u.active THEN 'enabled' ELSE 'disabled' END
		FROM users u LEFT JOIN employees e ON e.user_id = u.id WHERE CASE WHEN u.active THEN $1::boolean ELSE $2 END`, enabled, disabled)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[user])
	if err != nil {
		return err
	}
	for _, u := range found {
		all[strconv.FormatInt(u.ID, 10)] = u
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}
