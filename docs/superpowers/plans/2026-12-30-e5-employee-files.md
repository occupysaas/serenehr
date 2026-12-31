# E5: Employee files — Implementation Plan

Spec: [2026-12-30-e5-employee-files-design.md](../specs/2026-12-30-e5-employee-files-design.md)
Issue: [#9](https://github.com/occupysaas/serenehr/issues/9)
Branch: `e5-employee-files`

## Tasks

- [x] **Task 1: Migration `0016_files.sql`, `internal/access` per-category grants & `Active()`, and `internal/audit` subjects**
  - Create `internal/store/migrations/0016_files.sql` with `employee_file_categories` (7 seeded categories: `onboarding`, `tax`, `work-authorization`, `performance`, `policies`, `general`, `medical`), `employee_files`, `employee_file_blobs` (NO `log_change` trigger!), and dedicated `log_employee_file_change` trigger logging category name + `#file_id` (NEVER file name).
  - Add `ManageFiles = "files.manage"`, `Viewer.Active()`, `Viewer.FileCategory(employee, categoryID, isMedical)` (excluding `isMedical` from `*`), and `fileCategory:<id>` validation + `fileCategories` listing in `internal/access/roles.go`.
  - Update `internal/audit/audit.go` (`subjects` & `other`) and `internal/employees/employees.go` (`canSeeFiles` on profile).

- [x] **Task 2: `internal/files` package (storage, filename sanitization, 25 MiB limit + 4-slot semaphore, access, BambooHR + SereneHR routes)**
  - Implement `CleanFileName`, bounded upload semaphore (`uploading = make(chan struct{}, 4)`), 25 MiB limit returning `413`, download headers (`attachment`, `nosniff`, `CSP: sandbox`, `application/octet-stream`), and view audit logging (category + file id, never filename).
  - Wire all 6 BambooHR operations (`/api/v1/employees/...`) and SereneHR's own `/api/serenehr/1/file-categories` & `/api/serenehr/1/employees/{id}/files` routes into `internal/server/server.go`.
  - Write unit tests (`internal/files/files_test.go`) and integration tests (`internal/server/files_test.go`) covering every access rule, HR zero-disclosure (no medical category or count), terminated employee blocked from shared files, moving across categories requiring edit on both, refusing `is_medical=false` when non-empty, API-created categories ordinary, filename cleaning (Hebrew `U+200F`, path traversal, control chars), `413` over limit, HTML/SVG download hardening, and log containing zero file names.

- [x] **Task 3: API contract (`api/operations.json`, `api/own.json`, codegen) & BambooHR compat clients**
  - Move all 6 E5 operations from `planned.E5` to `built.E5` in `api/operations.json`.
  - Add SereneHR's own file/category operations & schemas to `api/own.json` (plus `fileCategories` on roles and `canSeeFiles` on profile).
  - Run `npm run generate` in `api/` (`api/openapi.json`, `web/src/api/schema.d.ts`, `internal/api/types.gen.go`).
  - Add E5 checks to `compat/clients/python/check.py` and `compat/clients/php/check.php`.

- [x] **Task 4: Web UI (`web/src/files/`, `ProfileDialog.vue`, `RoleDialog.vue`, `router.ts`, all 5 locales)**
  - Create `web/src/files/EmployeeFiles.vue`, `UploadFileDialog.vue`, `EditFileDialog.vue`, `FileCategoriesPage.vue`, `CategoryDialog.vue`, and `web/src/files/files.test.ts`.
  - Add Files tab to `ProfileDialog.vue` with visually separated Medical & Accommodations section hidden when viewer has no medical access.
  - Add per-category file access controls to `RoleDialog.vue` and `/file-categories` admin route in `router.ts`.
  - Update all 5 locale files (`en.json`, `de.json`, `fr.json`, `he.json`, `pt-BR.json`) and verify `check:locales` + `typecheck` + `test` + `build`.

- [x] **Task 5: Docs (`docs/known-gaps.md`, `docs/compat/decisions.md`), Playwright E2E (`web/e2e/files.spec.ts`), and full local verification gate**
  - Update `docs/known-gaps.md` (replace the F3 S3 gap line) and add E5 entries to `docs/compat/decisions.md`.
  - Add `web/e2e/files.spec.ts` testing upload, rename, move, share, download, delete, HR zero-disclosure on the page (no medical section/count), terminated employee blocked, desktop + phone, light + dark, RTL (`he`), and `axe-core` + `target-size`.
  - Run full verification gate (`check-dco.sh`, `gofmt`, `go vet`, `go generate`, `go test -race ./...` on Postgres port `15409`, web checks, Playwright E2E).
