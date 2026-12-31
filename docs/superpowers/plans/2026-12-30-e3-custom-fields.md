# E3: Custom fields and tables — implementation plan

Based on [2026-12-30-e3-custom-fields-design.md](../specs/2026-12-30-e3-custom-fields-design.md). Branch: `e3-custom-fields` (`Closes #7`).

## Steps

1. **Migration (`internal/store/migrations/0019_custom_fields.sql`)**
   - Sequence `custom_field_id_seq START WITH 10000`.
   - Tables `custom_fields`, `custom_field_values`, `custom_tables` (`kind IN ('grid', 'history')`), `custom_table_fields`, `custom_table_rows`.
   - Case-insensitive unique indexes covering archived rows so IDs and `custom_*` names are never reused.
   - Dedicated audit triggers `log_custom_field_value()` and `log_custom_table_row()` logging only canonical field names (never values), plus `log_change()` on metadata tables.

2. **Dynamic Catalog & Field Types (`internal/fields/`)**
   - Add new type constants (`Textarea`, `MultiList`, `Checkbox`, `Int`, `Percentage`, `State`) and map `dollar`/`currency` -> `Money`, `employee` -> `Person`.
   - Add `Custom bool`, `Archived bool`, `Order int`, `Tab int`, `Section int` on `Field`, and `ID int`, `Custom bool`, `Kind string`, `Label string`, `Tab int`, `SortDirection string` on `Table`.
   - Implement `fields.Catalog`, `fields.Standard()`, `fields.Load(ctx, db)`, and type cleaners (`Clean` + DB-aware validation for `list`, `multilist`, `employee`).
   - Keep `fields.All`/`fields.Find` as standard-only helpers where explicitly needed while migrating all request paths to `v.Catalog`.

3. **Access, Audit & Multi-Server Wiring (`internal/access/`, `internal/audit/`, `internal/server/`)**
   - Load `v.Catalog` inside `access.Load(ctx, db, u, today)` so every request on every server reads fresh custom field/table metadata.
   - Update `access.Viewer.Field`, `access/roles.go` (`list`, `check` using `v.Catalog.ForAccess()`).
   - Update `audit.Service` to resolve custom field/table names (including archived definitions) and return display label maps for `LogPage.vue`.

4. **Custom Fields & Tables API (`internal/customfields/`)**
   - Implement all 19 BambooHR-compatible E3 operations under `/api/v1/hris/custom-fields*` and `/api/v1/hris/custom-tables*` (admin-only mutations, `sensitive = true` default, `custom_` prefixes, `>= 10000` IDs, never reusing archived IDs/names).
   - Implement SereneHR's own admin endpoints under `/api/serenehr/1/custom-fields*` and `/api/serenehr/1/custom-tables*` exposing `sensitive` (default `true`) and UI metadata.
   - Wire into `internal/server/server.go`.

5. **Employees, Tables/History, E6 Change Requests & E7 Reports (`internal/employees/`, `internal/history/`, `internal/requests/`, `internal/reports/`)**
   - `employees`: load & write `custom_field_values` (batched parameterized queries), include active custom fields in `GET /api/v1/meta/fields`, `GET/POST /api/v1/employees`, `GET /api/v1/employees/{id}`, and `profile` (with `label`).
   - `history`: support custom `history` and `grid` tables in `Rows`, `create`, `update`, `remove`, `tables`, `lists`, `setList`, `changedRows`, and `history` (undated rows for `grid`, dated rows for `history`, `history_changes` audit).
   - `requests` (E6): use `v.Catalog` so active standalone custom fields can be requested, approved, and written via `employees.SetCustom`.
   - `reports` (E7): use `v.Catalog` for `choosable`, `check`, `run`, `compare`, and `export`, supporting all custom types, formula-neutralized custom labels, and decision 76 audit logging when filtering/sorting by sensitive custom fields.

6. **API Contract & Compat Clients (`api/`, `compat/clients/`, `docs/`)**
   - Move all 19 E3 operations from `planned.E3` to `built.E3` in `api/operations.json`.
   - Add new own endpoints & fields to `api/own.json`, run `cd api && npm run generate`.
   - Add E3 client checks to `compat/clients/python/check.py` and `compat/clients/php/check.php`.
   - Document E3 compatibility decisions in `docs/compat/decisions.md` and any gaps in `docs/known-gaps.md`.

7. **Web UI & Locales (`web/src/`)**
   - Add `/custom-fields` admin page (`web/src/admin/CustomFieldsPage.vue` + field/table/option dialogs, sensitive checked by default, grid vs history toggle, column reorder).
   - Update `ProfileDialog.vue`, `FieldGroup.vue`, `FieldInput.vue`, `FieldsDialog.vue`, `HistoryTables.vue`, `RowDialog.vue`, `RolesPage.vue`, `RoleDialog.vue`, `ReportsPage.vue`, `FilterRow.vue`, `ListResult.vue`, `LogPage.vue` to render custom field/table labels and all 14 field types cleanly.
   - Update all 5 locale files (`en`, `de`, `fr`, `he`, `pt-BR`).

8. **Verification**
   - Ephemeral Postgres 18 on port `15407` (`serenehr_e3`).
   - Run `./scripts/check-dco.sh upstream/main HEAD`, `gofmt`, `go vet`, `go generate && git diff --exit-code`, `go test -race -count=1 ./...` (including multi-server reload & full 6-surface no-access isolation tests + `TestContract`).
   - Run web `typecheck`, `check:locales`, `check:licenses`, `npm test`, `npm run build`, and Playwright E2E (desktop + phone, light + dark, RTL `he`, axe-core, target-size).
   - Hand off to `@verifier [ready-for-review]` before pushing or opening the PR.
