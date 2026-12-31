# E5: Employee files

Status: built (2026-12-30). Incorporates the maintainer's 8 review points on #9.

## Goal

Keep each employee's documents in categories, with access controlled per category and a separate
medical vault that ordinary HR wildcard access (`*`) never opens. Files are stored in PostgreSQL
alongside employee records so `compose.yaml`'s `read_only: true` root filesystem stays intact and a
single `pg_dump -Fc` backup includes every file atomically.

## Categories

Seven initial categories are seeded in migration `0016_files.sql`. Administrators (and roles granted
`files.manage` for ordinary categories) can add, rename, and archive categories; categories that
contain files are archived rather than hard-deleted.

| Slug | Default name | Medical | Default access |
|---|---|---|---|
| `onboarding` | Onboarding & Offer Letters | no | HR (`*` edit); active employee sees files shared with them |
| `tax` | Tax Forms (W-4) | no | HR (`*` edit); active employee sees files shared with them |
| `work-authorization` | Work Authorization (I-9) | no | HR (`*` edit); active employee sees files shared with them |
| `performance` | Reviews & Performance | no | HR (`*` edit); managers get **nothing** at first; active employee sees files shared with them |
| `policies` | Signed Policies & Handbooks | no | HR (`*` edit); active employee sees files shared with them |
| `general` | General Personnel Files | no | HR (`*` edit); active employee sees files shared with them |
| `medical` | Medical & Accommodations | **yes** | Excluded from `*`; administrators only until a role is explicitly granted access to this category; active employee sees files shared with them |

Why two categories for tax and work authorization: an I-9 shows citizenship and immigration
documents, and whoever needs a W-4 rarely needs an I-9.

Why managers get nothing at first in Reviews & Performance: that folder can hold complaints and
investigations. Administrators can grant access to a role when desired; performance reviews get
their own access rules in R2–R5.

## Access rules

All file endpoints ask `internal/access` (`Viewer.FileCategory` and `Viewer.Active`).

- **Per-category grants:** `role_access` accepts `fileCategory:<id>` with level `view` or `edit`
  (never `ask`). Wildcard `*` grants apply to ordinary categories (`is_medical = false`) and **never**
  to medical categories (`is_medical = true`).
- **Zero disclosure of hidden files (`404` vs `403`):** When a viewer lacks access to a medical
  category (including HR with `*` edit and no explicit `fileCategory:<medical_id>` grant), that
  category is completely omitted from both `GET /api/v1/employees/{id}/files/view` and
  `GET /api/serenehr/1/employees/{id}/files`, and from the employee profile UI — not even a count or
  empty section reveals that medical files exist. Because file IDs are sequential, **any** file a
  viewer cannot see returns `404` on download, update, and delete; `403` is returned only when the
  viewer can see the file and lacks permission to change or delete it.
- **Sharing works in every category, including pre-start hires:** Every file has
  `share_with_employee` (default `false` / `no`). An **active** employee viewing their own record
  (`employeeID == v.Employee && v.Active()`) can list and download any file shared with them in
  **any** category, including medical and work authorization. This explicitly includes pre-start
  hires before their first day (`hireDate > today`, `status = 'Active'`) so offer letters and
  onboarding documents can be read before day one. Categories where the employee has no role grant
  appear in their list only when at least one file in that category is shared with them, showing
  only the shared files.
- **People who haven't started or have left (`Viewer.Away()`):** `Viewer.FileCategory` follows the
  same `Away()` rule as `FieldHere()`: non-admin employees who haven't started yet or whose
  employment has ended see at most their own record (read-only) and cannot view others' files or
  upload, rename, move, or delete any file. When employment has ended (`status = 'Inactive'`,
  `!v.Active()`), shared files are omitted from listing and direct download returns `404`, preventing
  former employees from pulling company handbooks, offer templates, or HR documents after offboarding
  while still allowing them to check their own contact/address details for tax mailings (decision 65).
- **Moving and changing categories:**
  - Moving a file to another category requires `edit` access to **both** the source category and the
    destination category. Files cannot be moved into or uploaded to an archived category (`400`).
  - Only administrators can create a medical category or change `is_medical`.
  - `is_medical` **cannot** be turned off (`true -> false`) while the category still has any files
    (`409 Conflict`).
  - A category created through BambooHR's API (`POST /api/v1/employees/files/categories`) is always
    an ordinary category (`is_medical = false`).

## Storage, upload limits, and memory bounds

- **Database storage:** Metadata lives in `employee_files`; raw bytes and SHA-256 checksums live in
  `employee_file_blobs` (`ON DELETE CASCADE`). This replaces the F3 known gap that assumed E5 would
  copy Gidora's S3 storage; `docs/known-gaps.md` is updated accordingly.
- **Size limit and 413:** Ordinary API requests remain limited to 1 MiB (`httpapi.maxBody`).
  File uploads allow up to **25 MiB** (`25 << 20` bytes) for the file payload, plus 64 KiB for
  multipart framing. Requests exceeding the limit (checked via `Content-Length`,
  `http.MaxBytesReader`, and `io.LimitReader(part, maxFileSize+1)`) fail closed with `413 Payload
  Too Large`. Empty (0-byte) files return `400 Bad Request`.
- **Memory for uploads (`503 Retry-After`):** An upload is in memory as a whole until it is stored.
  Uploads check that the viewer can edit at least one active category **before** reserving a slot.
  There are 4 slots, at most 2 per account, so at most 100 MiB of file bytes wait at once; copies
  made while reading and storing come on top. A slot is held until the database `INSERT` commits.
  Requests that cannot get one within a short wait receive `503 Service Unavailable` with
  `Retry-After: 5`. An upload that takes longer than 5 minutes to arrive ends with `408`, so that
  slow connections can't keep the slots.
- **Memory for downloads:** Downloads are read and sent in pieces of 1 MiB and need no slot, so a
  slow one keeps nobody waiting. No database connection is held while a piece is on its way. Access
  is checked again in the query that reads the first piece. If the file is deleted meanwhile, the
  connection ends early and the browser reports a failed download. The bytes are stored without
  compression (`STORAGE EXTERNAL`), so that reading a piece doesn't unpack the whole file.

## Filename sanitization and download hardening

- **Clean instead of reject:** Upload filenames (`fileName` or multipart filename) are cleaned rather
  than rejected, because honest Hebrew filenames can contain directional marks such as `U+200F`.
  `CleanFileName` strips directory prefixes (everything up to the last `/` or `\`), removes all
  Unicode control characters (`unicode.IsControl`) and bidirectional/format marks (`U+200E`,
  `U+200F`, `U+061C`, `U+202A`–`U+202E`, `U+2066`–`U+2069`, `U+FEFF`), trims whitespace and leading
  dots, caps length at 200 runes (preserving extension when possible), and falls back to `"file"` if
  empty.
- **Download headers:** Every download serves `Content-Type: application/octet-stream`,
  `Content-Disposition: attachment; filename="<ascii>"; filename*=UTF-8''<encoded>`,
  `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox`, and
  `Cache-Control: private, no-store`, neutralizing HTML/SVG/script execution.

## Audit log privacy

- **Never log file names:** A filename like `"Surgery letter.pdf"` is medical information, and log
  entries are immutable (`log_is_final`). Neither change triggers nor download/view log entries ever
  write a file name into `log.label` or `log.fields`.
- **Category and file ID only, with SQL-level medical filtering:** `employee_files` uses a dedicated
  trigger `log_employee_file_change` that records `subject = 'employee_files'`,
  `employees = ARRAY[employee_id]`, `label = <category name> || ' #' || <file id>`, and includes
  `fileCategory:<id>` in `fields` for every action (`add`, `change`, `remove` — with **both**
  categories on a move). Downloading another employee's file records a `view` entry with the same
  label and `fileCategory:<id>`. `employee_file_categories` similarly records `fileCategory:<id>`.
  A category that was ever medical (`was_medical`) counts as medical for the log, also after its
  protection is turned off, because the entries from that time stay.
  `GET /api/serenehr/1/log` excludes medical file/category entries in SQL for any viewer without
  access to that medical category (respecting scopes) so pagination stays accurate.
- **No `log_change` trigger on `employee_file_blobs`:** Serializing a 25 MiB `bytea` row to `jsonb`
  in `log_change()` would be slow and bloat memory/WAL; `employee_files` alone is audited.

## API operations

### BambooHR-compatible (`/api/v1/...`, from `BambooHR/bhr-api-python` `fc42f13`)
Moved from `planned.E5` to `built.E5` in `api/operations.json`:
- `GET /api/v1/employees/{id}/files/view` (`list-employee-files`)
- `GET /api/v1/employees/{id}/files/{fileId}` (`get-employee-file`)
- `POST /api/v1/employees/{id}/files` (`upload-employee-file`)
- `POST /api/v1/employees/{id}/files/{fileId}` (`update-employee-file`)
- `DELETE /api/v1/employees/{id}/files/{fileId}` (`delete-employee-file`)
- `POST /api/v1/employees/files/categories` (`create-employee-file-category`)

### SereneHR's own API (`/api/serenehr/1/...`, in `api/own.json`)
- `GET /api/serenehr/1/file-categories` — list categories (medical categories visible only to
  administrators or roles with an explicit grant to them)
- `POST /api/serenehr/1/file-categories` — create a category (`is_medical` admin-only)
- `PUT /api/serenehr/1/file-categories/{id}` — rename, archive/unarchive, or toggle `is_medical`
  (admin-only; refuses turning off `is_medical` when category has files)
- `GET /api/serenehr/1/employees/{id}/files` — list files by category with medical separation flag
  and per-category edit capabilities for the web UI
- `POST /api/serenehr/1/employees/{id}/files` — upload a file (multipart, up to 25 MiB)
- `PATCH /api/serenehr/1/employees/{id}/files/{fileId}` — rename, move category (requires edit on
  both source & target), or toggle `shareWithEmployee`
- `DELETE /api/serenehr/1/employees/{id}/files/{fileId}` — delete a file

## Web interface (`web/src/files/`)

- **Files tab in `ProfileDialog.vue`:** Shown when the viewer can see any category or shared files
  for the employee. Lists ordinary categories with upload, download, rename/move/share modal, and
  delete actions.
- **Visually separated Medical & Accommodations section:** Rendered only when the viewer has access
  to at least one medical category (or active self has a shared medical file). Completely absent from
  the DOM for ordinary HR — zero counts, zero badges, zero empty headings.
- **Role access (`RoleDialog.vue`) & category management (`FileCategoriesPage.vue` / `/file-categories`):**
  Administrators can grant per-category `view`/`edit` access in Roles (with a clear note that
  "Everything" excludes medical categories) and manage file categories in a dedicated admin page.
- All text translated across all 5 locales (`en`, `de`, `fr`, `he`, `pt-BR`), keyboard-accessible,
  light & dark themes, RTL (`he`) checked.

## Out of scope

- E-signatures (O2).
- Retention schedules and automatic deletion (A4).
