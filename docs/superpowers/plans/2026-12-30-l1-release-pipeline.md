# L1: Releases, upgrade and backup: plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans, natively in one session, with one fresh reviewer for the whole branch.

**Goal:** Signed releases that wait for the maintainer, encrypted backups, and CI that upgrades from each release and restores a backup.

**Architecture:** `internal/backup` encrypts and decrypts streams with age. Two shell scripts connect it with `pg_dump` and `pg_restore` in the containers of `compose.yaml`. The release workflow and its scripts are Gidora's, at `8df7ac78`.

**Tech Stack:** Go, `filippo.io/age` v1.4.0 (BSD-3-Clause), Bash, GitHub Actions, Docker Compose.

**Spec:** [L1 design](../specs/2026-12-30-l1-release-pipeline-design.md)

## Global constraints

- Nothing is public before the maintainer approves the `production` environment.
- No private key, password or readable copy on the disk, in the log, or in a program's arguments.
- Actions are pinned by commit. Jobs have only the rights that they need, and 15 minutes.
- The whole suite and everything with containers runs in GitHub Actions. Locally only the tests of a change.
- No test measures time.

## Review focus

1. `pg_dump` stops halfway: no file with the final name is left.
2. A backup that is cut short or changed: refused before the database is touched.
3. A database with anything in it: restoring refuses.
4. Private key with spaces or a line break around it, or the public one by mistake: works, or says which is wrong.
5. A tag that isn't on `main`, isn't a version, or has a release already: nothing is built or published.

### Task 1: `internal/backup` and the commands

**Files:** `internal/backup/backup.go`, `backup_test.go`; `cmd/serenehr/main.go`, `main_test.go`; `go.mod`; `NOTICE` if needed

**Interfaces:** `NewKey() (private, public string, err error)`, `Encrypt(dst io.Writer, src io.Reader, keys string) error`, `Decrypt(dst io.Writer, src io.Reader) error`: the first line of src is the private key and the rest is the backup.

- [ ] Tests: a round trip, also with two keys; no key, a wrong key, the public key in place of the private; a changed byte and a cut file; input that isn't from `pg_dump -Fc`, and empty input. See them fail.
- [ ] `serenehr backup-key`, `encrypt`, `decrypt`, and `SERENEHR_BACKUP_KEY` in the help. None needs a database.

### Task 2: Backup and restore scripts

**Files:** `scripts/backup.sh`, `scripts/restore.sh`, `scripts/smoke-backup.sh`, `compose.yaml`, `docs/backup.md`

- [ ] `backup.sh [FOLDER]` prints the file's name; `restore.sh FILE` reads the key from the terminal or one line of input. Both use the `compose.yaml` of the current folder.
- [ ] `smoke-backup.sh` checks each failure in the spec, with `docker` replaced where `pg_dump` has to stop halfway.

### Task 3: Upgrade in CI

**Files:** `scripts/smoke-upgrade.sh`, `scripts/fill.sh`, `scripts/upgrade-from.sh` and its test, `.github/workflows/ci.yml`, `docs/upgrade.md`

- [ ] `upgrade-from.sh` reads versions and prints JSON: every release, and previews of what isn't released yet. Without any, the commit where E7 merged (`5cbc813`).
- [ ] `smoke-upgrade.sh FROM`: start, fill, keep the answers for administrator, HR, manager and employee, upgrade, compare; back up, restore in a new installation, compare; the log refuses a change.
- [ ] `gate` needs the jobs `earlier` and `upgrade`.

### Task 4: Releases

**Files:** `.github/workflows/release.yml`, `ci.yml` and `security.yml` (`workflow_call`), `.github/release-docker.md`, `scripts/build-release.sh`, `scripts/release-text.sh`, `CHANGELOG.md`, `RELEASING.md`, `README.md`, `SECURITY.md`, `NOTICE`, `docs/known-gaps.md`, `docs/compat/decisions.md`

- [ ] Archives for Linux and macOS, `compose.yaml`, `backup.sh`, `restore.sh` and `SHA256SUMS`, each with a proof. The image too.
- [ ] CI builds the release files on each pull request, so that a release doesn't fail for the first time on its day.

### Finish

- [ ] One fresh reviewer, one round of fixes, pull request with `Closes #45`, merge when `gate` is green.
