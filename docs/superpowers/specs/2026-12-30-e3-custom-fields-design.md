# E3: Custom fields and tables

Status: design approved in principle on [#7](https://github.com/occupysaas/serenehr/issues/7) (2026-12-30), revised to incorporate all seven maintainer review points before implementation.

## Goal

Administrators add fields, choices and tables about employees without changing code. Custom fields and tables work everywhere built-in ones do: profiles, the BambooHR-compatible API, roles and access checks, the audit log, change requests (E6), and reports and exports (E7).

Formulas and calculated fields remain out of scope per the brief.

## Main architectural decision

**Gidora-style typed custom fields extended with custom tables**, rather than SalesCompel's full custom-object graph. Every record in SereneHR belongs to an employee, and formulas or cross-object lookup graphs are out of scope. Typed metadata rows (`custom_fields`, `custom_tables`, `custom_table_fields`) backed by per-employee values (`custom_field_values`) and rows (`custom_table_rows`) fit `internal/fields`, `internal/access`, `internal/history`, `internal/requests`, and `internal/reports` without schema proliferation or dynamic DDL.

## Decisions addressing the seven review points

### 1. Field types

All twelve column types from BambooHR's `CustomTableFieldRequest` schema are supported, plus `email` and `url` for standalone custom fields:

| Type | Kind | Validation & canonical storage |
|---|---|---|
| `text` | Standalone & table | Single-line text, at most 500 characters, no control characters. |
| `textarea` | Standalone & table | Multiline text, at most 5,000 characters; newlines (`\n`) and tabs (`\t`) allowed, other control characters rejected. |
| `list` | Standalone & table | Single choice from `list_options` under the field's canonical name; stored by option ID, read as option name. |
| `multilist` | Standalone & table | Multiple choices from `list_options` under the field's canonical name; stored as a JSON array of option IDs, rendered as comma-separated option names in flat API/CSV and multi-select in the interface. |
| `checkbox` | Standalone & table | Boolean normalized to `"true"` or `"false"` (accepts `"true"`, `"false"`, `"yes"`, `"no"`, `"1"`, `"0"`, JSON booleans). |
| `dollar` | Standalone & table | Monetary amount with 3-letter currency code (same format as `fields.Money`, e.g. `"52000.00 USD"`; accepts `currency` as an input alias on custom field creation). |
| `date` | Standalone & table | Calendar day `YYYY-MM-DD` between 1900 and 2200. |
| `int` | Standalone & table | Signed 64-bit whole integer stored in base-10 canonical form. |
| `percentage` | Standalone & table | Finite decimal number (up to 4 fractional digits, optional trailing `%` stripped on input), stored canonically as decimal text. |
| `phone` | Standalone & table | Phone text, at most 50 characters. |
| `state` | Standalone & table | Region or state text, at most 100 characters. |
| `employee` | Standalone & table | Reference to another employee (`employees.id`), resolved by ID or unambiguous name on write, rendered as the referenced employee's display name on read. |
| `email` | Standalone | Valid RFC 5322 email address, at most 254 characters. |
| `url` | Standalone | `http://` or `https://` URL with non-empty host, at most 300 characters. |

No types from the API description are omitted.

### 2. Two kinds of custom table: `history` and `grid`

Built-in `fields.Table` models dated rows (`starts date NOT NULL`) where each row takes effect on its date until the next row. Custom tables add a `kind` column (`'history'` or `'grid'`):

- **`history` custom tables** behave like built-in dated tables: every row has a required `date` (`starts date NOT NULL`), rows are ordered by `(starts, id)`, the UI marks `current` / `past` / `future`, and future-dated rows (`starts > today`) are hidden from anyone who lacks edit access on the table.
- **`grid` custom tables** hold undated item rows (such as certifications, equipment, or emergency contacts): `starts` is `NULL`, `date` is neither required nor shown in the interface, there is no `current`/`past`/`future` state and no future-row hiding, and rows are ordered by `(id)` (or by `sortField` and `sortOrderDirection` when configured).

Both kinds store rows in `custom_table_rows (id, table_id, employee_id, starts, values jsonb)` and record corrections and deletions in `history_changes` using the table's canonical name. Both kinds are served by `/api/v1/employees/{id}/tables/{table}`, `/api/v1/meta/tables`, `/api/v1/employees/changed/tables/{table}`, and `/api/serenehr/1/employees/{id}/history`.

### 3. Sensitive by default, `*`-only initial access

- `custom_fields.sensitive` and `custom_table_fields.sensitive` default to `true`.
- BambooHR's compatible custom-field and custom-table APIs have no sensitivity flag; every field and column created through them starts with `sensitive = true`.
- SereneHR's own admin API and interface offer a sensitivity toggle defaulting to `true`.
- Creating a custom field or custom table grants **nothing** to the built-in Employees or Managers roles. Only administrators and roles carrying the `*` grant (such as HR) see or edit it initially; employees and managers gain access only when an administrator explicitly grants the field in Roles.

### 4. Non-colliding names and IDs, never reused after archiving

- **ID range:** Standard fields occupy IDs `1..999`. A shared PostgreSQL sequence `custom_field_id_seq START WITH 10000` allocates IDs for both `custom_fields` and `custom_table_fields`, guaranteeing global uniqueness across all fields with zero overlap against standard fields now or in the future. `custom_tables.id` uses its own identity sequence starting at `10000`.
- **Prefixed canonical names:**
  - Standalone custom fields receive canonical `name` (alias) prefixed with `custom_` derived from the field label (e.g. `custom_t_shirt_size`, suffixed with `_<id>` if needed).
  - Custom tables receive canonical `name` (alias) prefixed with `custom_table_` (e.g. `custom_table_certifications`).
  - Custom table columns receive canonical field `name` prefixed with `custom_` (e.g. `custom_t10000_issuer` or `custom_<slug>`), and a column alias unique within the table.
  - Because standard fields and tables never begin with `custom_`, future standard fields added to SereneHR can never clash with a company's custom fields.
- **No reuse after archiving:** Archiving sets `archived = true, archived_at = now()` and never deletes rows. Case-insensitive unique indexes cover archived rows too, so archived IDs and canonical names are never reused. Unarchiving restores the original row, ID, name, existing employee values, and `role_access` grants.

### 5. Audit logging (`log` table, `audit.names`, and `LogPage.vue`)

Generic `log_change()` on `custom_field_values` or `custom_table_rows` would record column names (`value`, `values`) that tell nothing. Instead:

- Dedicated trigger `log_custom_field_value()` on `custom_field_values` resolves `custom_fields.name` by `field_id` and writes `subject = 'employees'`, `employees = ARRAY[employee_id]`, `fields = ARRAY[cf.name]` — **never writing any field value**.
- Dedicated trigger `log_custom_table_row()` on `custom_table_rows` resolves `custom_tables.name`, compares `OLD.values` and `NEW.values` JSONB keys (plus `starts` on history tables), resolves each changed column key to `custom_table_fields.name`, and writes `subject = ct.name`, `employees = ARRAY[employee_id]`, `fields = changed_field_names` — **never writing any value**.
- Metadata changes on `custom_fields`, `custom_tables`, and `custom_table_fields` use `log_change()` with `label = name`.
- `internal/audit` loads the catalog (including archived custom definitions) so `names()` preserves `custom_*` field names and resolves custom table subjects, and returns `fieldLabels` / `subjectLabels` maps so `LogPage.vue` displays human-readable custom field and table labels alongside translated standard names.

### 6. No fixed list in memory: multi-server live reload via `fields.Catalog`

Static `fields.All`, `fields.Find`, `fields.Tables`, `fields.FindTable`, and `fields.ForAccess` are replaced at runtime by an immutable per-request `*fields.Catalog`:

1. `fields.Load(ctx, db)` queries `custom_fields`, `custom_tables`, and `custom_table_fields` and merges them with `fields.Standard()` into a fresh `*fields.Catalog`.
2. `access.Load(ctx, db, u, today)` — which already runs fresh on every HTTP request in `internal/server/server.go` so role changes take effect immediately — calls `fields.Load(ctx, db)` and stores the snapshot on `v.Catalog`.
3. Every service (`employees`, `history`, `requests`, `reports`, `access`, `audit`, `directory`, `customfields`) reads field and table definitions from `v.Catalog` instead of package globals.
4. When multiple server instances share one PostgreSQL database, a custom field or table created, edited, archived, or unarchived on Server A is immediately visible on Server B on the very next HTTP request with zero cache invalidation lag and zero cross-process coordination.
5. Employee custom field values are loaded in `employees.LoadAll` using a single parameterized query (`WHERE employee_id = ANY($1) AND field_id = ANY($2)`), avoiding dynamic SQL identifiers and keeping query count O(1).

### 7. E6 (change requests) and E7 (reports, filter, sort, export, decision 76)

- **E6 (`internal/requests`):** Active standalone custom fields (`f.Table == nil`) are `Askable()`. `requests` resolves fields via `v.Catalog`, writes standard columns via `employees.Set` and custom values via `employees.SetCustom` in the same transaction, and enforces `access.Ask` / `access.Edit` identically to standard fields.
- **E7 (`internal/reports`):**
  - `GET /api/serenehr/1/reports/fields` includes active standalone custom fields the reader may see for anyone, with their display `label` and options (from `list_options` for `list` and `multilist`, or `true`/`false` for `checkbox`).
  - `POST /api/serenehr/1/reports/run` and `POST /api/serenehr/1/reports/export` filter, sort, and export custom fields of all supported types (`list`/`multilist` via option IDs, `date` via `from`/`to`, `checkbox` via `any`, text/phone/email/url/state/employee via `contains`, numeric sorting for `int`/`percentage`/`dollar`, and `given` for any field).
  - **Decision 76:** Filtering or sorting by a sensitive custom field records every employee whose value was inspected in `log` (action `'view'`), even when zero employees match.
  - **CSV export:** Uses the custom field's `Label` as the column header (passed through `harmless()` formula neutralization alongside cell values), splits `dollar` fields into amount and currency columns like `Money`, and writes `reports.hidden` for inaccessible cells.

## BambooHR API operations

All 19 E3 operations in `api/operations.json` move from `planned.E3` to `built.E3`, sourced from `BambooHR/bhr-api-python` commit `fc42f13a26808132c8adea7d199c853cfb6eee48` (MIT licence), plus SereneHR's own `/api/serenehr/1/custom-fields` and `/api/serenehr/1/custom-tables` endpoints in `api/own.json` for sensitivity and admin UI management. All definition mutations require administrator privileges (403 for non-administrators).

## Verification plan

- **Go + Postgres 18 tests (`go test -race -count=1 ./...`):**
  - Multi-server live reload test: two servers sharing one database — create, edit, archive, unarchive on server 1, immediately reflected on server 2.
  - All 14 field types validation, storage, and read-back; `grid` vs `history` custom tables; `sensitive = true` default; `custom_` prefix & `>= 10000` ID range; non-reuse after archive.
  - Audit log entries name custom fields and custom tables and never contain values; decision 76 logging on sensitive custom-field report filter/sort.
  - **Complete no-access isolation test:** a user without access to a custom field / custom table gets nothing in (1) employee profile, (2) employee list & filters, (3) tables & history & changed tables, (4) reports (fields, run, filter, sort), (5) CSV export, and (6) E6 change requests.
  - `TestContract` (`api/openapi.json` ↔ route parity) and `compat/clients` Python & PHP scripts covering all 19 BambooHR E3 operations.
- **Web + Playwright E2E:** Admin custom fields & tables CRUD, list options, profile display & editing, grid & history custom tables, roles access, reports & export, desktop + phone, light + dark, RTL (`he`), axe-core, target-size.
